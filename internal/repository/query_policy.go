package repository

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"windshift/internal/database"
	"windshift/internal/queryauth"
)

func encodePolicyIDs(ids []int) string {
	if len(ids) == 0 {
		return "[]"
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func relationCTEDef(relation queryauth.RelationRef, scope queryauth.AuthScope, driver string) (definition string, args []any, err error) {
	policy, ok := scope.PolicyRef(relation)
	if !ok {
		return "", nil, fmt.Errorf("%w: %s", queryauth.ErrMissingAuthScope, relation.Name())
	}
	switch value := policy.(type) {
	case queryauth.WorkspacePolicy:
		def, defArgs := workspacePolicyCTEDef(value, driver)
		return def, defArgs, nil
	case queryauth.AssetSetPolicy:
		def, defArgs := assetSetPolicyCTEDef(value, driver)
		return def, defArgs, nil
	default:
		return "", nil, fmt.Errorf("%w: unknown relation %s", queryauth.ErrMissingAuthScope, relation.Name())
	}
}

func policyCTEDefsForRelations(relations []queryauth.RelationRef, scope queryauth.AuthScope, driver string) (definitions string, args []any, err error) {
	defs := make([]string, 0, len(relations))
	args = make([]any, 0, len(relations)*2)
	seen := make(map[string]struct{}, len(relations))
	for _, relation := range relations {
		if !relation.Valid() {
			return "", nil, fmt.Errorf("%w: invalid relation reference", queryauth.ErrMissingAuthScope)
		}
		if _, duplicate := seen[relation.Name()]; duplicate {
			continue
		}
		seen[relation.Name()] = struct{}{}
		def, defArgs, err := relationCTEDef(relation, scope, driver)
		if err != nil {
			return "", nil, err
		}
		defs = append(defs, def)
		args = append(args, defArgs...)
	}
	return strings.Join(defs, ", "), args, nil
}

func policyCTEDefs(workspacePolicy *queryauth.WorkspacePolicy, assetSets *queryauth.AssetSetPolicy, driver string) (cteDefs string, args []any) {
	defs := make([]string, 0, 2)
	args = make([]any, 0, 3)
	if workspacePolicy != nil {
		def, defArgs := workspacePolicyCTEDef(*workspacePolicy, driver)
		defs = append(defs, def)
		args = append(args, defArgs...)
	}
	if assetSets != nil {
		def, defArgs := assetSetPolicyCTEDef(*assetSets, driver)
		defs = append(defs, def)
		args = append(args, defArgs...)
	}
	return strings.Join(defs, ", "), args
}

func workspacePolicyCTEDef(policy queryauth.WorkspacePolicy, driver string) (definition string, args []any) {
	encoded := encodePolicyIDs(policy.WorkspaceIDs())
	member := "SELECT CAST(value AS INTEGER) FROM json_each(?)"
	if database.IsPostgresDriver(driver) {
		member = "SELECT CAST(value AS INTEGER) FROM jsonb_array_elements_text(CAST(? AS jsonb))"
	}
	definition = fmt.Sprintf(
		"%s(id) AS (SELECT w.id FROM workspaces w WHERE w.active = TRUE AND (? OR w.id IN (%s)))",
		queryauth.WorkspacesRelation().Name(), member,
	)
	return definition, []any{policy.IsSystemAdmin(), encoded}
}

func assetSetPolicyCTEDef(policy queryauth.AssetSetPolicy, driver string) (definition string, args []any) {
	encoded := encodePolicyIDs(policy.SetIDs())
	member := "SELECT CAST(value AS INTEGER) FROM json_each(?)"
	if database.IsPostgresDriver(driver) {
		member = "SELECT CAST(value AS INTEGER) FROM jsonb_array_elements_text(CAST(? AS jsonb))"
	}
	def := fmt.Sprintf("%s(id) AS (%s)", queryauth.AssetSetsRelation().Name(), member)
	return def, []any{encoded}
}

func withPolicyCTE(defs, query string) string {
	if defs == "" {
		return query
	}
	switch {
	case strings.HasPrefix(query, "WITH RECURSIVE "):
		return "WITH RECURSIVE " + defs + ", " + strings.TrimPrefix(query, "WITH RECURSIVE ")
	case strings.HasPrefix(query, "WITH "):
		return "WITH " + defs + ", " + strings.TrimPrefix(query, "WITH ")
	default:
		return "WITH " + defs + " " + query
	}
}

func prependPolicyCTEArgs(defsArgs, queryArgs []any) []any {
	if len(defsArgs) == 0 {
		return queryArgs
	}
	args := make([]any, 0, len(defsArgs)+len(queryArgs))
	args = append(args, defsArgs...)
	args = append(args, queryArgs...)
	return args
}

// ComposeCompiledFilter wraps a complete statement with the policy relations
// required by filter and prepends their bind arguments in matching order.
// Missing scope or an unknown required relation fails closed.
func ComposeCompiledFilter(query string, args []any, filter queryauth.CompiledFilter, scope queryauth.AuthScope, driver string) (statement string, boundArgs []any, err error) {
	relations := filter.Relations()
	if len(relations) == 0 {
		return query, args, nil
	}
	if missing := scope.Missing(filter); len(missing) > 0 {
		return "", nil, fmt.Errorf("%w: %s", queryauth.ErrMissingAuthScope, missing[0].Name())
	}
	for _, relation := range relations {
		pattern := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(relation.Name()) + `\s*(?:\([^)]*\))?\s+AS\s*\(`)
		if pattern.MatchString(query) {
			return "", nil, fmt.Errorf("compose compiled filter: conflicting existing binding for %s", relation.Name())
		}
	}
	defs, policyArgs, err := policyCTEDefsForRelations(relations, scope, driver)
	if err != nil {
		return "", nil, err
	}
	return withPolicyCTE(defs, query), prependPolicyCTEArgs(policyArgs, args), nil
}

// CompiledQuery couples a complete statement with the compiled filter whose
// relations it references, so batch consumers share one authorization scope
// and cannot drop a required CTE from one arm.
type CompiledQuery struct {
	SQL    string
	Args   []any
	Filter queryauth.CompiledFilter
}

// ComposeCompiledQueries validates every query against one shared scope and
// returns statements in input order. Conflicting relation bindings or missing
// scope are rejected instead of executing a widened arm.
func ComposeCompiledQueries(queries []CompiledQuery, scope queryauth.AuthScope, driver string) ([]CompiledQuery, error) {
	out := make([]CompiledQuery, len(queries))
	for i, query := range queries {
		sql, args, err := ComposeCompiledFilter(query.SQL, query.Args, query.Filter, scope, driver)
		if err != nil {
			return nil, err
		}
		out[i] = CompiledQuery{SQL: sql, Args: args, Filter: query.Filter}
	}
	return out, nil
}

// ApplyWorkspacePolicyCTE wraps a complete query with the cached
// workspace-policy relation and prepends its bound arguments.
func ApplyWorkspacePolicyCTE(query string, args []any, policy queryauth.WorkspacePolicy, driver string) (wrappedQuery string, wrappedArgs []any) {
	defs, policyArgs := policyCTEDefs(&policy, nil, driver)
	return withPolicyCTE(defs, query), prependPolicyCTEArgs(policyArgs, args)
}

// ApplyAssetPolicyCTE wraps a complete query with both independent asset
// policy relations and prepends their bound arguments.
func ApplyAssetPolicyCTE(query string, args []any, policy queryauth.AssetPolicy, driver string) (wrappedQuery string, wrappedArgs []any) {
	defs, policyArgs := policyCTEDefs(&policy.Workspaces, &policy.AssetSets, driver)
	return withPolicyCTE(defs, query), prependPolicyCTEArgs(policyArgs, args)
}

// WorkspacePolicyCTEDefs returns the policy relation CTE definition and its
// bound arguments for callers building multi-part statements manually.
func WorkspacePolicyCTEDefs(policy *queryauth.WorkspacePolicy, driver string) (definitions string, args []any) {
	if policy == nil {
		return "", nil
	}
	return policyCTEDefs(policy, nil, driver)
}
