package repoprep

import (
	"fmt"
	"strings"
)

// WorkspaceLayout is the on-disk shape of a run's checkouts. A single repo is
// checked out at the workspace root; several repos are checked out under one
// named subdirectory each. Every runner uses this layout so the host runner and
// the sandbox runner agree on where the agent's cwd and its repos live.
type WorkspaceLayout struct {
	Multi   bool
	Subdirs []string // parallel to the input repos; only used when Multi
}

// PlanWorkspace returns the layout for the given repo slugs.
func PlanWorkspace(slugs []string) WorkspaceLayout {
	return WorkspaceLayout{
		Multi:   len(slugs) > 1,
		Subdirs: WorkspaceDirNames(slugs),
	}
}

// WorkspaceDirNames maps each slug to a unique on-disk subdir name: the slug's
// last segment ("owner/core-tests" -> "core-tests"). A name already taken by an
// earlier repo, including a name another repo's suffix would produce, gets a
// numeric suffix until it is unique, so no two repos can share a checkout.
func WorkspaceDirNames(slugs []string) []string {
	names := make([]string, len(slugs))
	used := make(map[string]bool, len(slugs))
	for i, slug := range slugs {
		base := slug
		if idx := strings.LastIndex(base, "/"); idx >= 0 && idx < len(base)-1 {
			base = base[idx+1:]
		}
		if base == "" {
			base = fmt.Sprintf("repo%d", i)
		}
		name := base
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		used[name] = true
		names[i] = name
	}
	return names
}

// CheckoutBranch returns the branch a checkout carries and whether the runner
// pushes it. A review checkout carries a local review branch and is never
// pushed; a continuation reuses the existing PR head; otherwise the checkout
// carries the fresh per-run branch.
func CheckoutBranch(runID int, review bool, continueBranch string) (branch string, push bool) {
	switch {
	case review:
		return fmt.Sprintf("agent-review/run-%d", runID), false
	case continueBranch != "":
		return continueBranch, true
	default:
		return fmt.Sprintf("agent-runs/run-%d", runID), true
	}
}
