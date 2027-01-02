package queryauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// IDSetSQL binds a policy as a single array, including for empty or very large
// grants. Both CTEs and inline linking predicates use the same representation.
func IDSetSQL(ids []int, postgres bool) (memberSQL, encoded string) {
	memberSQL = "SELECT CAST(value AS INTEGER) FROM json_each(?)"
	if postgres {
		memberSQL = "SELECT CAST(value AS INTEGER) FROM jsonb_array_elements_text(CAST(? AS jsonb))"
	}
	if len(ids) == 0 {
		return memberSQL, "[]"
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return memberSQL, "[]"
	}
	return memberSQL, string(data)
}

var relationNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// RelationRef names a policy relation supplied by the repository SQL builder.
// The zero value is invalid and makes compiled nested lookups fail closed.
type RelationRef struct {
	name string
}

func NewRelationRef(name string) (RelationRef, error) {
	if !relationNamePattern.MatchString(name) {
		return RelationRef{}, fmt.Errorf("invalid policy relation name %q", name)
	}
	return RelationRef{name: name}, nil
}

func mustRelation(name string) RelationRef {
	ref, err := NewRelationRef(name)
	if err != nil {
		panic(err)
	}
	return ref
}

func WorkspacesRelation() RelationRef {
	return mustRelation("readable_workspaces")
}

func AssetSetsRelation() RelationRef {
	return mustRelation("readable_asset_sets")
}

func (r RelationRef) Name() string {
	return r.name
}

func (r RelationRef) Valid() bool {
	return r.name != ""
}

// WorkspacePolicy is an immutable snapshot of the workspaces a principal may
// read. It is resolved from the effective-permission cache once per request or
// batch and rendered by repositories as the readable_workspaces relation.
type WorkspacePolicy struct {
	workspaceIDs []int
	systemAdmin  bool
	generation   uint64
}

func NewWorkspacePolicy(workspaceIDs []int, systemAdmin bool, generation uint64) WorkspacePolicy {
	return WorkspacePolicy{
		workspaceIDs: cloneIDs(workspaceIDs),
		systemAdmin:  systemAdmin,
		generation:   generation,
	}
}

func (p WorkspacePolicy) WorkspaceIDs() []int {
	return cloneIDs(p.workspaceIDs)
}

func (p WorkspacePolicy) IsSystemAdmin() bool {
	return p.systemAdmin
}

func (p WorkspacePolicy) Generation() uint64 {
	return p.generation
}

func (p WorkspacePolicy) Empty() bool {
	return !p.systemAdmin && len(p.workspaceIDs) == 0
}

// Equal reports whether two resolved workspace policies carry the same
// authorization snapshot. Batch consumers use it to reject conflicting arms.
func (p WorkspacePolicy) Equal(other WorkspacePolicy) bool {
	return p.systemAdmin == other.systemAdmin && slices.Equal(p.workspaceIDs, other.workspaceIDs)
}

// AssetSetPolicy is the independently resolved set boundary for an asset query.
type AssetSetPolicy struct {
	setIDs []int
}

func NewAssetSetPolicy(setIDs []int) AssetSetPolicy {
	return AssetSetPolicy{setIDs: cloneIDs(setIDs)}
}

func (p AssetSetPolicy) SetIDs() []int {
	return cloneIDs(p.setIDs)
}

func (p AssetSetPolicy) Empty() bool {
	return len(p.setIDs) == 0
}

// Equal reports whether two asset-set policies carry the same set snapshot.
func (p AssetSetPolicy) Equal(other AssetSetPolicy) bool {
	return slices.Equal(p.setIDs, other.setIDs)
}

// AssetPolicy combines the independent asset-set boundary with the item
// workspace boundary used by nested linkedOf()/childrenOf() predicates.
type AssetPolicy struct {
	AssetSets  AssetSetPolicy
	Workspaces WorkspacePolicy
}

func NewAssetPolicy(assetSets []int, workspaces WorkspacePolicy) AssetPolicy {
	return AssetPolicy{
		AssetSets:  NewAssetSetPolicy(assetSets),
		Workspaces: workspaces,
	}
}

// cloneIDs always returns a non-nil slice so an explicit empty set encodes as
// a JSON array rather than SQL NULL/scalar null.
func cloneIDs(ids []int) []int {
	if len(ids) == 0 {
		return []int{}
	}
	return slices.Clone(ids)
}

// ErrMissingAuthScope reports a compiled predicate that requires an
// authorization relation the caller did not supply. Callers must fail closed
// instead of executing SQL with an unbound relation.
var ErrMissingAuthScope = errors.New("compiled filter requires an authorization scope relation")

// CompiledFilter carries generated SQL, its ordered bind arguments and every
// policy relation the SQL references. Repository consumers compose all three
// together so a nested predicate cannot silently lose its authorization CTE.
type CompiledFilter struct {
	sql       string
	args      []any
	relations []RelationRef
}

// NewCompiledFilter builds an immutable compiled predicate. Relations are
// deduplicated while retaining their first-seen order.
func NewCompiledFilter(sql string, args []any, relations ...RelationRef) CompiledFilter {
	filter := CompiledFilter{
		sql:  sql,
		args: slices.Clone(args),
	}
	if len(args) == 0 {
		filter.args = []any{}
	}
	for _, relation := range relations {
		filter.addRelation(relation)
	}
	return filter
}

func (f *CompiledFilter) addRelation(relation RelationRef) {
	if !relation.Valid() || slices.Contains(f.relations, relation) {
		return
	}
	f.relations = append(f.relations, relation)
}

func (f CompiledFilter) SQL() string {
	return f.sql
}

func (f CompiledFilter) Args() []any {
	if len(f.args) == 0 {
		return []any{}
	}
	return slices.Clone(f.args)
}

func (f CompiledFilter) Relations() []RelationRef {
	return slices.Clone(f.relations)
}

func (f CompiledFilter) Requires(relation RelationRef) bool {
	return slices.Contains(f.relations, relation)
}

// Empty reports whether the compiled predicate places no condition on rows.
func (f CompiledFilter) Empty() bool {
	return f.sql == ""
}

// WithRelation records an additional required relation.
func (f CompiledFilter) WithRelation(relation RelationRef) CompiledFilter {
	f.addRelation(relation)
	return f
}

// AuthScope holds the resolved authorization policies available to a query.
// A nil Workspace or AssetSets policy is not an empty policy: it means the
// caller did not resolve that boundary, which fails closed when required.
type AuthScope struct {
	Workspaces *WorkspacePolicy
	AssetSets  *AssetSetPolicy
}

// PolicyRef returns the policy backing relation, or nil when the relation is
// not a known policy relation. Unknown relations fail closed in composition.
func (s AuthScope) PolicyRef(relation RelationRef) (any, bool) {
	switch relation {
	case WorkspacesRelation():
		if s.Workspaces == nil {
			return nil, false
		}
		return *s.Workspaces, true
	case AssetSetsRelation():
		if s.AssetSets == nil {
			return nil, false
		}
		return *s.AssetSets, true
	default:
		return nil, false
	}
}

// Missing reports the required relations that have no resolved scope.
func (s AuthScope) Missing(filter CompiledFilter) []RelationRef {
	missing := make([]RelationRef, 0)
	for _, relation := range filter.Relations() {
		if _, ok := s.PolicyRef(relation); !ok {
			missing = append(missing, relation)
		}
	}
	return missing
}
