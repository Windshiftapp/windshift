package services

// ReaderScope is the trusted caller context for workspace-scoped reads. WorkspaceIDs
// is the effective workspace grant established by the calling surface: nil means
// the acting identity's full accessible set, while a non-nil slice (for example
// a workspace-bound agent) limits rows and containers to those workspaces. The
// owning services decide how the grant maps to permitted rows and report
// scopes; callers only pass it through.
type ReaderScope struct {
	UserID       int
	WorkspaceIDs []int
}

// WorkspaceBound reports whether the scope is limited to a workspace grant.
func (s ReaderScope) WorkspaceBound() bool {
	return s.WorkspaceIDs != nil
}
