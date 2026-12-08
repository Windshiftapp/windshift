package services

// TimeReaderScope is the trusted caller context for time reads. WorkspaceIDs is
// the effective workspace grant established by the calling surface: nil means
// the acting identity's full project access, while a non-nil slice (for example
// a workspace-bound agent) limits worklog rows to bookings linked to items in
// those workspaces. The owning time services decide how the grant maps to
// permitted rows; callers only pass it through.
type TimeReaderScope struct {
	UserID       int
	WorkspaceIDs []int
}

// WorkspaceBound reports whether the scope is limited to a workspace grant.
func (s TimeReaderScope) WorkspaceBound() bool {
	return s.WorkspaceIDs != nil
}
