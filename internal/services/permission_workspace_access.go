package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"windshift/internal/cql"
	"windshift/internal/models"
	"windshift/internal/queryauth"
	"windshift/internal/repository"
)

const activeWorkspaceCacheTTL = 5 * time.Second

// LinkEndpointScopes keeps independent link permissions local to one query.
// A portal customer or a workspace-only engine has no staff endpoint grants.
func (ps *PermissionService) LinkEndpointScopes(ctx context.Context, userID int, items *queryauth.WorkspacePolicy) cql.LinkEndpointScopes {
	if ps == nil || userID <= 0 {
		return cql.LinkEndpointScopes{}
	}
	return cql.LinkEndpointScopes{
		AssetSets: sync.OnceValues(func() (queryauth.AssetSetPolicy, error) {
			admin, err := ps.HasGlobalPermission(userID, models.PermissionSystemAdmin)
			if err != nil {
				return queryauth.AssetSetPolicy{}, err
			}
			ids, err := repository.NewAssetRepository(ps.db).AssetSetIDsForPermission(ctx, userID, admin, AssetPermissionKeyView)
			if err != nil {
				return queryauth.AssetSetPolicy{}, err
			}
			return queryauth.NewAssetSetPolicy(ids), nil
		}),
		TestWorkspaces: sync.OnceValues(func() (queryauth.WorkspacePolicy, error) {
			if items == nil || items.IsSystemAdmin() {
				return ps.WorkspacePolicyForPermission(userID, models.PermissionTestView)
			}
			permissions, err := ps.effectivePermissionSnapshot(userID)
			if err != nil {
				return queryauth.WorkspacePolicy{}, err
			}
			table := ps.everyoneTableFor(permissions)
			ids := slices.DeleteFunc(items.WorkspaceIDs(), func(id int) bool {
				return !workspacePermissionResolved(permissions, table, id, models.PermissionTestView)
			})
			return queryauth.NewWorkspacePolicy(ids, false, items.Generation()), nil
		}),
	}
}

type activeWorkspaceSet struct {
	epoch     uint64
	expiresAt time.Time
	pairs     []repository.IDKey
}

type activeWorkspaceLoad struct {
	epoch uint64
	pairs []repository.IDKey
}

type workspaceAccessCache struct {
	active atomic.Pointer[activeWorkspaceSet]
	loads  singleflight.Group
	epoch  atomic.Uint64
	hits   atomic.Uint64
	misses atomic.Uint64
	// fullResolutions counts calls that enumerate active workspaces.
	fullResolutions atomic.Uint64
	// targetedChecks counts A-path checks against one indexed workspace.
	targetedChecks atomic.Uint64
	// effectiveResolutions counts B-path scope resolutions.
	effectiveResolutions atomic.Uint64
}

// PermissionWorkspaceAccessStats exposes identifier-free counters for the
// active-workspace and effective-permission snapshots used by list hot paths.
type PermissionWorkspaceAccessStats struct {
	ActiveWorkspaceCacheHits      uint64
	ActiveWorkspaceCacheMisses    uint64
	PermissionSnapshotDecodes     uint64
	FullWorkspaceResolutions      uint64
	TargetedWorkspaceChecks       uint64
	EffectiveWorkspaceResolutions uint64
}

func newWorkspaceAccessCache() *workspaceAccessCache {
	return &workspaceAccessCache{}
}

// AccessibleWorkspaceIDs returns the IDs of active workspaces on which the
// user has item.view permission. It performs one active-set cache read and one
// effective-permission cache read/decode, independent of workspace count.
func (ps *PermissionService) AccessibleWorkspaceIDs(userID int) ([]int, error) {
	pairs, err := ps.accessibleWorkspacePairs(userID)
	if err != nil {
		return nil, err
	}
	ids := make([]int, len(pairs))
	for i := range pairs {
		ids[i] = pairs[i].ID
	}
	return ids, nil
}

// AccessibleWorkspaceIDKeys returns active accessible workspace IDs and keys
// from the same permission snapshot, avoiding a second permission pass for
// consumers that need both forms.
func (ps *PermissionService) AccessibleWorkspaceIDKeys(userID int) ([]repository.IDKey, error) {
	pairs, err := ps.accessibleWorkspacePairs(userID)
	if err != nil {
		return nil, err
	}
	return append([]repository.IDKey(nil), pairs...), nil
}

// WorkspacePolicy returns an immutable workspace-policy snapshot derived from
// the same effective-permission cache as AccessibleWorkspaceIDs. The
// generation is captured with the snapshot so a prepared query can reject a
// plan after a permission invalidation.
func (ps *PermissionService) WorkspacePolicy(userID int) (queryauth.WorkspacePolicy, error) {
	if ps.workspaceAccess != nil {
		ps.workspaceAccess.fullResolutions.Add(1)
	}
	for attempt := 0; attempt < 3; attempt++ {
		generation := ps.cacheGeneration.Load()
		permissions, err := ps.effectivePermissionSnapshot(userID)
		if err != nil {
			return queryauth.WorkspacePolicy{}, fmt.Errorf("load workspace policy for user %d: %w", userID, err)
		}
		activePairs, err := ps.activeWorkspacePairs()
		if err != nil {
			return queryauth.WorkspacePolicy{}, fmt.Errorf("load active workspaces for policy: %w", err)
		}
		table := ps.everyoneTableFor(permissions)
		if ps.cacheGeneration.Load() != generation {
			continue
		}
		ids := make([]int, 0, len(activePairs))
		if !permissions.IsSystemAdmin {
			for _, pair := range activePairs {
				if workspacePermissionResolved(permissions, table, pair.ID, models.PermissionItemView) {
					ids = append(ids, pair.ID)
				}
			}
		}
		return queryauth.NewWorkspacePolicy(ids, permissions.IsSystemAdmin, generation), nil
	}
	return queryauth.WorkspacePolicy{}, fmt.Errorf("workspace policy changed while resolving user %d", userID)
}

// WorkspacePolicyCurrent reports whether the cache generation still matches a
// previously resolved workspace-policy snapshot.
func (ps *PermissionService) WorkspacePolicyCurrent(policy queryauth.WorkspacePolicy) bool {
	return policy.Generation() == ps.cacheGeneration.Load()
}

func (ps *PermissionService) itemPolicyAllowsWorkspace(policy queryauth.WorkspacePolicy, userID, workspaceID int) (bool, error) {
	if policy.IsSystemAdmin() {
		return ps.TargetedWorkspaceAllowed(userID, workspaceID, models.PermissionItemView, false)
	}
	return slices.Contains(policy.WorkspaceIDs(), workspaceID), nil
}

// FirstReadableWorkspaceID chooses a run context without building a workspace grant.
func (ps *PermissionService) FirstReadableWorkspaceID(userID int) (int, error) {
	pairs, err := ps.activeWorkspacePairs()
	if err != nil {
		return 0, err
	}
	permissions, err := ps.effectivePermissionSnapshot(userID)
	if err != nil {
		return 0, err
	}
	table := ps.everyoneTableFor(permissions)
	for _, pair := range pairs {
		if workspacePermissionResolved(permissions, table, pair.ID, models.PermissionItemView) {
			return pair.ID, nil
		}
	}
	return 0, nil
}

func (ps *PermissionService) accessibleWorkspacePairs(userID int) ([]repository.IDKey, error) {
	if ps.workspaceAccess != nil {
		ps.workspaceAccess.fullResolutions.Add(1)
	}
	activePairs, err := ps.activeWorkspacePairs()
	if err != nil {
		return nil, err
	}

	permissions, err := ps.effectivePermissionSnapshot(userID)
	if err != nil {
		// Preserve the previous fail-closed behavior: a permission-cache build
		// failure skipped every workspace rather than widening access.
		slog.Error("error loading effective permissions for workspace access",
			slog.String("component", "permissions"),
			slog.Int("user_id", userID),
			slog.Any("error", err))
		return []repository.IDKey{}, nil
	}

	out := make([]repository.IDKey, 0, len(activePairs))
	table := ps.everyoneTableFor(permissions)
	for _, pair := range activePairs {
		if workspacePermissionResolved(permissions, table, pair.ID, models.PermissionItemView) {
			out = append(out, pair)
		}
	}
	return out, nil
}

func (ps *PermissionService) activeWorkspacePairs() ([]repository.IDKey, error) {
	cache := ps.workspaceAccess
	if cache == nil {
		return repository.NewWorkspaceRepository(ps.db).ListActiveIDKeys()
	}

	for {
		currentEpoch := cache.epoch.Load()
		if current := cache.active.Load(); current != nil && current.epoch == currentEpoch && time.Now().Before(current.expiresAt) {
			cache.hits.Add(1)
			return current.pairs, nil
		}
		cache.misses.Add(1)

		loadEpoch := cache.epoch.Load()
		result, err, _ := cache.loads.Do("active-workspaces", func() (any, error) {
			if current := cache.active.Load(); current != nil && current.epoch == loadEpoch && time.Now().Before(current.expiresAt) {
				return &activeWorkspaceLoad{epoch: loadEpoch, pairs: current.pairs}, nil
			}
			pairs, err := repository.NewWorkspaceRepository(ps.db).ListActiveIDKeys()
			if err != nil {
				return nil, err
			}
			immutablePairs := append([]repository.IDKey(nil), pairs...)
			if loadEpoch == cache.epoch.Load() {
				cache.active.Store(&activeWorkspaceSet{
					epoch:     loadEpoch,
					expiresAt: time.Now().Add(activeWorkspaceCacheTTL),
					pairs:     immutablePairs,
				})
			}
			return &activeWorkspaceLoad{epoch: loadEpoch, pairs: immutablePairs}, nil
		})
		if err != nil {
			return nil, err
		}
		load, ok := result.(*activeWorkspaceLoad)
		if !ok {
			return nil, fmt.Errorf("unexpected active-workspace cache result type %T", result)
		}
		if load.epoch != cache.epoch.Load() {
			continue
		}
		return load.pairs, nil
	}
}

// WorkspaceVisibility evaluates many per-workspace view/admin decisions for
// one user against a single decoded permission snapshot, so paged directory
// and search requests pay one snapshot decode instead of one per candidate.
type WorkspaceVisibility interface {
	// CanView reports whether the user holds item.view on the workspace.
	CanView(workspaceID int) (bool, error)
	// CanAdmin reports whether the user holds workspace.admin on the workspace.
	CanAdmin(workspaceID int) (bool, error)
}

// snapshotWorkspaceVisibility answers from an already-decoded snapshot and an
// already-resolved Everyone fallback; evaluation is fail-closed map lookups and
// cannot error.
type snapshotWorkspaceVisibility struct {
	permissions *models.UserPermissionCache
	everyone    *everyoneTable
}

func (v snapshotWorkspaceVisibility) CanView(workspaceID int) (bool, error) {
	return workspacePermissionResolved(v.permissions, v.everyone, workspaceID, models.PermissionItemView), nil
}

func (v snapshotWorkspaceVisibility) CanAdmin(workspaceID int) (bool, error) {
	return workspacePermissionResolved(v.permissions, v.everyone, workspaceID, models.PermissionWorkspaceAdmin), nil
}

// WorkspaceVisibility acquires the request-scoped evaluator. A snapshot build
// failure is returned so callers keep failing closed; revocation stays
// governed by the snapshot's own TTL and invalidation, exactly as for
// per-check HasWorkspacePermission calls.
func (ps *PermissionService) WorkspaceVisibility(userID int) (WorkspaceVisibility, error) {
	permissions, err := ps.effectivePermissionSnapshot(userID)
	if err != nil {
		return nil, err
	}
	return snapshotWorkspaceVisibility{
		permissions: permissions,
		everyone:    ps.everyoneTableFor(permissions),
	}, nil
}

// InvalidateActiveWorkspaceCache makes local workspace create/update/delete
// mutations visible immediately. The TTL bounds changes made by other replicas.
func (ps *PermissionService) InvalidateActiveWorkspaceCache() {
	if ps == nil {
		return
	}
	ps.everyoneGeneration.Add(1)
	if ps.workspaceAccess != nil {
		ps.workspaceAccess.epoch.Add(1)
		ps.workspaceAccess.active.Store(nil)
	}
}

// GetWorkspaceAccessStats returns aggregate hot-path counters.
func (ps *PermissionService) GetWorkspaceAccessStats() PermissionWorkspaceAccessStats {
	if ps == nil {
		return PermissionWorkspaceAccessStats{}
	}
	stats := PermissionWorkspaceAccessStats{
		PermissionSnapshotDecodes: ps.permissionSnapshotDecodes.Load(),
	}
	if ps.workspaceAccess != nil {
		stats.ActiveWorkspaceCacheHits = ps.workspaceAccess.hits.Load()
		stats.ActiveWorkspaceCacheMisses = ps.workspaceAccess.misses.Load()
		stats.FullWorkspaceResolutions = ps.workspaceAccess.fullResolutions.Load()
		stats.TargetedWorkspaceChecks = ps.workspaceAccess.targetedChecks.Load()
		stats.EffectiveWorkspaceResolutions = ps.workspaceAccess.effectiveResolutions.Load()
	}
	return stats
}

// TargetedWorkspaceAllowed validates a single known workspace before any
// full-set lookup: active state, personal exclusion, effective item.view (or
// the requested permission) and workspace support. A missing workspace is a
// denial, not an error; permission lookup failures propagate fail-closed.
func (ps *PermissionService) TargetedWorkspaceAllowed(userID, workspaceID int, permission string, excludePersonal bool) (bool, error) {
	if ps == nil || ps.db == nil || userID <= 0 || workspaceID <= 0 {
		return false, nil
	}
	if ps.workspaceAccess != nil {
		ps.workspaceAccess.targetedChecks.Add(1)
	}
	status, err := repository.GetAccessStatus(ps.db, workspaceID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load target workspace %d status: %w", workspaceID, err)
	}
	if !status.Active || (excludePersonal && status.Personal) {
		return false, nil
	}
	permissions, err := ps.effectivePermissionSnapshot(userID)
	if err != nil {
		return false, fmt.Errorf("load effective permissions for targeted workspace check: %w", err)
	}
	table := ps.everyoneTableFor(permissions)
	if !workspacePermissionResolved(permissions, table, workspaceID, permission) {
		return false, nil
	}
	if models.IsActionPermission(permission) {
		supported, err := workspaceSupportsActions(ps.db, workspaceID)
		if err != nil {
			return false, err
		}
		return supported, nil
	}
	return true, nil
}

// ResolveEffectiveWorkspacePolicy resolves the actor/execution-grant
// intersection once for a request or same-scope batch. reader.WorkspaceIDs nil
// means the identity's full accessible set; a non-nil slice (including an
// explicit empty grant) restricts candidates. A restricted grant never keeps
// an administrator bypass. Snapshot lifetime is the request; cache
// invalidation advances the generation so a later request re-resolves.
func (ps *PermissionService) ResolveEffectiveWorkspacePolicy(reader ReaderScope, permission string, excludePersonal bool) (*queryauth.WorkspacePolicy, error) {
	if ps == nil || ps.db == nil || reader.UserID <= 0 {
		empty := queryauth.NewWorkspacePolicy([]int{}, false, 0)
		return &empty, nil
	}
	if ps.workspaceAccess != nil {
		ps.workspaceAccess.effectiveResolutions.Add(1)
	}
	if reader.WorkspaceIDs != nil && len(reader.WorkspaceIDs) == 0 {
		empty := queryauth.NewWorkspacePolicy([]int{}, false, ps.cacheGeneration.Load())
		return &empty, nil
	}
	if reader.WorkspaceIDs != nil {
		return ps.resolveFiniteWorkspacePolicy(reader.UserID, reader.WorkspaceIDs, permission, excludePersonal)
	}
	policy, err := ps.WorkspacePolicyForPermission(reader.UserID, permission)
	if err != nil {
		return nil, err
	}
	if !excludePersonal {
		return &policy, nil
	}
	generation := ps.cacheGeneration.Load()
	var ids []int
	if policy.IsSystemAdmin() {
		ids, err = repository.ListActiveNonPersonalWorkspaceIDs(ps.db)
	} else {
		ids, err = repository.FilterOutPersonalWorkspaceIDs(ps.db, policy.WorkspaceIDs())
	}
	if err != nil {
		return nil, fmt.Errorf("filter personal workspaces from effective policy: %w", err)
	}
	filtered := queryauth.NewWorkspacePolicy(ids, false, generation)
	return &filtered, nil
}

func (ps *PermissionService) resolveFiniteWorkspacePolicy(userID int, grant []int, permission string, excludePersonal bool) (*queryauth.WorkspacePolicy, error) {
	candidates := make([]int, 0, len(grant))
	seen := make(map[int]struct{}, len(grant))
	for _, id := range grant {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		candidates = append(candidates, id)
	}
	slices.Sort(candidates)
	for attempt := 0; attempt < 3; attempt++ {
		generation := ps.cacheGeneration.Load()
		permissions, err := ps.effectivePermissionSnapshot(userID)
		if err != nil {
			return nil, fmt.Errorf("load effective permissions for workspace grant: %w", err)
		}
		table := ps.everyoneTableFor(permissions)
		statuses, err := repository.GetAccessStatuses(ps.db, candidates)
		if err != nil {
			return nil, fmt.Errorf("load candidate workspace statuses: %w", err)
		}
		ids := make([]int, 0, len(candidates))
		for _, id := range candidates {
			status, ok := statuses[id]
			if !ok || !status.Active || (excludePersonal && status.Personal) {
				continue
			}
			if !workspacePermissionResolved(permissions, table, id, permission) {
				continue
			}
			if models.IsActionPermission(permission) {
				supported, err := workspaceSupportsActions(ps.db, id)
				if err != nil {
					return nil, err
				}
				if !supported {
					continue
				}
			}
			ids = append(ids, id)
		}
		if ps.cacheGeneration.Load() != generation {
			continue
		}
		policy := queryauth.NewWorkspacePolicy(ids, false, generation)
		return &policy, nil
	}
	return nil, fmt.Errorf("workspace policy changed while resolving finite grant for user %d", userID)
}

// WorkspacePolicyForPermission resolves an identity's full workspace policy for
// one workspace permission. It is equivalent to WorkspacePolicy for item.view
// and shares the same active-set snapshot and generation contract.
func (ps *PermissionService) WorkspacePolicyForPermission(userID int, permission string) (queryauth.WorkspacePolicy, error) {
	if permission == "" || permission == models.PermissionItemView {
		return ps.WorkspacePolicy(userID)
	}
	if ps.workspaceAccess != nil {
		ps.workspaceAccess.fullResolutions.Add(1)
	}
	for attempt := 0; attempt < 3; attempt++ {
		generation := ps.cacheGeneration.Load()
		permissions, err := ps.effectivePermissionSnapshot(userID)
		if err != nil {
			return queryauth.WorkspacePolicy{}, fmt.Errorf("load workspace policy for user %d: %w", userID, err)
		}
		activePairs, err := ps.activeWorkspacePairs()
		if err != nil {
			return queryauth.WorkspacePolicy{}, fmt.Errorf("load active workspaces for policy: %w", err)
		}
		table := ps.everyoneTableFor(permissions)
		if ps.cacheGeneration.Load() != generation {
			continue
		}
		ids := make([]int, 0, len(activePairs))
		if !permissions.IsSystemAdmin {
			for _, pair := range activePairs {
				if workspacePermissionResolved(permissions, table, pair.ID, permission) {
					ids = append(ids, pair.ID)
				}
			}
		}
		return queryauth.NewWorkspacePolicy(ids, permissions.IsSystemAdmin, generation), nil
	}
	return queryauth.WorkspacePolicy{}, fmt.Errorf("workspace policy changed while resolving user %d", userID)
}
