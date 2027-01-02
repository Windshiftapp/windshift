package cql

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"windshift/internal/queryauth"
)

// Evaluator evaluates QL queries against SQL database
type Evaluator struct {
	sqlGenerator *SQLGenerator
}

// LinkEndpointScopes resolves non-item permissions only when a linking field
// needs them. Nested item queries share the same request-scoped lookups.
type LinkEndpointScopes struct {
	AssetSets      func() (queryauth.AssetSetPolicy, error)
	TestWorkspaces func() (queryauth.WorkspacePolicy, error)
}

func (e *Evaluator) WithLinkEndpointScopes(scopes LinkEndpointScopes) *Evaluator {
	local := *e.sqlGenerator
	local.linkScopes = scopes
	return &Evaluator{sqlGenerator: &local}
}

// NewEvaluator creates a new QL evaluator. customFieldMap may be nil; when nil
// the generator falls back to name-based JSON extraction (legacy behavior).
func NewEvaluator(workspaceMap map[string]int, customFieldMap CustomFieldMap, dbDriver string) *Evaluator {
	gen := NewSQLGenerator(workspaceMap, customFieldMap, dbDriver)
	gen.EnableLegacyCustomFieldNameFallback()
	return &Evaluator{sqlGenerator: gen}
}

// evaluateQL tokenizes and parses a CQL query, then generates SQL using the given generator.
// This is the shared pipeline for both item and asset evaluators.
func evaluateQLAt(cqlQuery string, gen *SQLGenerator, evaluationTime time.Time) (string, []any, error) { //nolint:gocritic // unnamedResult
	if strings.TrimSpace(cqlQuery) == "" {
		return "", nil, nil
	}

	// Tokenize
	tokenizer := NewTokenizer(cqlQuery)
	tokens, err := tokenizer.Tokenize()
	if err != nil {
		return "", nil, fmt.Errorf("tokenization error: %w", err)
	}

	// Parse
	parser := NewParser(tokens)
	ast, err := parser.Parse()
	if err != nil {
		return "", nil, fmt.Errorf("parse error: %w", err)
	}

	// Generate SQL
	sqlStr, args, err := gen.GenerateSQLAt(ast, evaluationTime)
	if err != nil {
		return "", nil, fmt.Errorf("SQL generation error: %w", err)
	}

	return sqlStr, args, nil
}

func evaluateQL(cqlQuery string, gen *SQLGenerator) (string, []any, error) { //nolint:gocritic // unnamedResult
	return evaluateQLAt(cqlQuery, gen, time.Now().UTC())
}

func evaluateCompiledQLAt(cqlQuery string, gen *SQLGenerator, evaluationTime time.Time) (queryauth.CompiledFilter, error) {
	if strings.TrimSpace(cqlQuery) == "" {
		return queryauth.NewCompiledFilter("", nil), nil
	}
	tokenizer := NewTokenizer(cqlQuery)
	tokens, err := tokenizer.Tokenize()
	if err != nil {
		return queryauth.CompiledFilter{}, fmt.Errorf("tokenization error: %w", err)
	}
	parser := NewParser(tokens)
	ast, err := parser.Parse()
	if err != nil {
		return queryauth.CompiledFilter{}, fmt.Errorf("parse error: %w", err)
	}
	sqlStr, args, relations, err := gen.GenerateSQLAtWithRelations(ast, evaluationTime)
	if err != nil {
		return queryauth.CompiledFilter{}, fmt.Errorf("SQL generation error: %w", err)
	}
	return queryauth.NewCompiledFilter(sqlStr, args, relations...), nil
}

// EvaluateToSQL converts a QL query string to SQL WHERE clause
func (e *Evaluator) EvaluateToSQL(cqlQuery string) (string, []any, error) { //nolint:gocritic // unnamedResult
	return evaluateQL(cqlQuery, e.sqlGenerator)
}

// EvaluateCompiled converts a QL query into SQL, bound arguments and the
// authorization relations the SQL references.
func (e *Evaluator) EvaluateCompiled(cqlQuery string) (queryauth.CompiledFilter, error) {
	return evaluateCompiledQLAt(cqlQuery, e.sqlGenerator, time.Now().UTC())
}

// WithVisibleWorkspaces limits parent lookups and nested childrenOf() and
// linkedOf() queries to the caller's visible workspaces. Callers still restrict
// the outer query themselves. Without a scope, parent lookups only search the
// item's own workspace.
func (e *Evaluator) WithVisibleWorkspaces(workspaceIDs []int) *Evaluator {
	local := *e.sqlGenerator
	local.itemWorkspaceScope = append([]int{}, workspaceIDs...)
	local.itemWorkspaceRelation = queryauth.RelationRef{}
	return &Evaluator{sqlGenerator: &local}
}

// WithWorkspaceRelation limits outer, nested, recursive and parent item reads
// to a repository-supplied workspace-policy relation.
func (e *Evaluator) WithWorkspaceRelation(relation queryauth.RelationRef) *Evaluator {
	local := *e.sqlGenerator
	local.itemWorkspaceRelation = relation
	local.itemWorkspaceScoped = true
	local.itemWorkspaceScope = nil
	return &Evaluator{sqlGenerator: &local}
}

// WithAssetSetRelation records the asset-set policy relation used when a
// linking custom-field predicate references asset endpoints.
func (e *Evaluator) WithAssetSetRelation(relation queryauth.RelationRef) *Evaluator {
	local := *e.sqlGenerator
	local.assetSetRelation = relation
	local.assetSetScoped = relation.Valid()
	return &Evaluator{sqlGenerator: &local}
}

// AssetEvaluator evaluates QL queries for assets
type AssetEvaluator struct {
	sqlGenerator *SQLGenerator
	workspaceMap map[string]int // For linkedOf() inner queries against items
}

func (e *AssetEvaluator) WithLinkEndpointScopes(scopes LinkEndpointScopes) *AssetEvaluator {
	local := *e.sqlGenerator
	local.linkScopes = scopes
	return &AssetEvaluator{sqlGenerator: &local, workspaceMap: e.workspaceMap}
}

// WithItemWorkspaceScope restricts all inner item queries, including nested
// functions. An empty scope permits no items. The original evaluator is unchanged.
func (e *AssetEvaluator) WithItemWorkspaceScope(workspaceIDs []int) *AssetEvaluator {
	local := *e.sqlGenerator
	local.itemWorkspaceScoped = true
	local.itemWorkspaceScope = slices.Clone(workspaceIDs)
	local.itemWorkspaceRelation = queryauth.RelationRef{}
	return &AssetEvaluator{sqlGenerator: &local, workspaceMap: e.workspaceMap}
}

// WithRelationPolicy limits nested item reads to workspaceRelation and outer
// asset reads to assetSetRelation.
func (e *AssetEvaluator) WithRelationPolicy(workspaceRelation, assetSetRelation queryauth.RelationRef) *AssetEvaluator {
	local := *e.sqlGenerator
	local.itemWorkspaceRelation = workspaceRelation
	local.itemWorkspaceScoped = true
	local.itemWorkspaceScope = nil
	local.assetSetRelation = assetSetRelation
	local.assetSetScoped = true
	return &AssetEvaluator{sqlGenerator: &local, workspaceMap: e.workspaceMap}
}

// NewAssetEvaluator creates a new QL evaluator for assets. Supported call
// shapes are:
//
//	NewAssetEvaluator(setMap, workspaceMap)
//	NewAssetEvaluator(setMap, workspaceMap, assetCustomFieldMap, dbDriver)
//	NewAssetEvaluator(setMap, workspaceMap, assetCustomFieldMap, itemCustomFieldMap, dbDriver)
//
// assetCustomFieldMap covers asset-side custom fields; itemCustomFieldMap is
// passed through to inner item queries spawned by linkedOf() and may be nil if
// those are not expected to filter on item custom fields.
func NewAssetEvaluator(setMap, workspaceMap map[string]int, args ...any) *AssetEvaluator {
	assetCustomFieldMap, itemCustomFieldMap, dbDriver := parseAssetEvaluatorArgs(args...)
	gen := NewAssetSQLGenerator(setMap, assetCustomFieldMap, itemCustomFieldMap, dbDriver)
	gen.EnableLegacyCustomFieldNameFallback()
	return &AssetEvaluator{
		sqlGenerator: gen,
		workspaceMap: workspaceMap,
	}
}

func parseAssetEvaluatorArgs(args ...any) (assetCustomFieldMap, itemCustomFieldMap CustomFieldMap, dbDriver string) {
	switch len(args) {
	case 0:
		return nil, nil, ""
	case 1:
		if s, ok := args[0].(string); ok {
			return nil, nil, s
		}
		return toCustomFieldMap(args[0]), nil, ""
	case 2:
		return toCustomFieldMap(args[0]), nil, stringArg(args[1])
	default:
		return toCustomFieldMap(args[0]), toCustomFieldMap(args[1]), stringArg(args[2])
	}
}

func toCustomFieldMap(v any) CustomFieldMap {
	switch m := v.(type) {
	case nil:
		return nil
	case CustomFieldMap:
		return m
	case map[string]CustomFieldInfo:
		return CustomFieldMap(m)
	case map[string]int:
		out := make(CustomFieldMap, len(m))
		for name, id := range m {
			out[strings.ToLower(name)] = CustomFieldInfo{ID: id, Kind: CFKindScalar}
		}
		return out
	default:
		return nil
	}
}

func stringArg(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// EvaluateToSQL converts a QL query string to SQL WHERE clause for assets
func (e *AssetEvaluator) EvaluateToSQL(cqlQuery string) (string, []any, error) { //nolint:gocritic // unnamedResult
	local := *e.sqlGenerator
	local.workspaceMap = e.workspaceMap
	return evaluateQL(cqlQuery, &local)
}

// EvaluateCompiled converts an asset QL query into SQL, bound arguments and
// the authorization relations the SQL references.
func (e *AssetEvaluator) EvaluateCompiled(cqlQuery string) (queryauth.CompiledFilter, error) {
	local := *e.sqlGenerator
	local.workspaceMap = e.workspaceMap
	return evaluateCompiledQLAt(cqlQuery, &local, time.Now().UTC())
}
