package queryauth

import (
	"fmt"
	"regexp"
	"slices"
)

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
		workspaceIDs: slices.Clone(workspaceIDs),
		systemAdmin:  systemAdmin,
		generation:   generation,
	}
}

func (p WorkspacePolicy) WorkspaceIDs() []int {
	return slices.Clone(p.workspaceIDs)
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

// AssetSetPolicy is the independently resolved set boundary for an asset query.
type AssetSetPolicy struct {
	setIDs []int
}

func NewAssetSetPolicy(setIDs []int) AssetSetPolicy {
	return AssetSetPolicy{setIDs: slices.Clone(setIDs)}
}

func (p AssetSetPolicy) SetIDs() []int {
	return slices.Clone(p.setIDs)
}

func (p AssetSetPolicy) Empty() bool {
	return len(p.setIDs) == 0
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
