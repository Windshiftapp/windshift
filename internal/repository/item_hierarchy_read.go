package repository

import (
	"context"
	"fmt"
	"strings"

	"windshift/internal/models"
	"windshift/internal/queryauth"
)

const defaultHierarchyPerRootLimit = 100

// HierarchyLevelCount is one row of the per-level count read.
type HierarchyLevelCount struct {
	Level int    `json:"level"`
	Name  string `json:"name"`
	Total int    `json:"total"`
}

// HierarchyReadParams describes an ancestor-scoped descendant read. Filters
// carry the already-resolved collection/QL predicate so it is evaluated once.
type HierarchyReadParams struct {
	RootIDs          []int
	WorkspaceIDs     []int
	TargetValidated  bool
	Policy           *queryauth.WorkspacePolicy
	Filters          ItemFilters
	MaxDepth         int // 0 = unlimited
	PerRootLimit     int // <=0 = default 100
	PerRootOffset    int // skip this many matching descendants per root
	OmitDescriptions bool
}

// HierarchyItem is a hydrated item plus its depth relative to the requested
// root (root itself is not returned, so the first level is depth 1).
type HierarchyItem struct {
	models.Item
	Depth int `json:"depth"`
}

// HierarchyRootGroup groups one root's matching descendants.
type HierarchyRootGroup struct {
	RootID  int             `json:"root_id"`
	Total   int             `json:"total"`
	HasMore bool            `json:"has_more"`
	Items   []HierarchyItem `json:"items"`
}

// HasChildrenByItemIDContext returns the subset of itemIDs that have at least
// one child in one of workspaceIDs. Merged duplicates are ignored. The
// workspace scope stops a visible parent from disclosing a child in a workspace
// the caller cannot view.
func (r *ItemRepository) HasChildrenByItemIDContext(ctx context.Context, itemIDs, workspaceIDs []int) (map[int]struct{}, error) {
	return r.HasChildrenByItemIDWithPolicyContext(ctx, itemIDs, workspaceIDs, nil)
}

// HasChildrenByItemIDWithPolicyContext is the effective-scope form: nested
// child visibility uses the supplied policy relation, with workspaceIDs acting
// only as an additional output filter when present.
func (r *ItemRepository) HasChildrenByItemIDWithPolicyContext(ctx context.Context, itemIDs, workspaceIDs []int, policy *queryauth.WorkspacePolicy) (map[int]struct{}, error) {
	result := make(map[int]struct{})
	if len(itemIDs) == 0 {
		return result, nil
	}
	if policy == nil && len(workspaceIDs) == 0 {
		return result, nil
	}
	policyDefs, policyArgs := policyCTEDefs(policy, nil, r.db.GetDriverName())
	const chunkSize = 500
	for start := 0; start < len(itemIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(itemIDs) {
			end = len(itemIDs)
		}
		chunk := itemIDs[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk)+len(workspaceIDs))
		for _, id := range chunk {
			args = append(args, id)
		}
		where := "parent_id IN (" + placeholders + ") AND merged_into_item_id IS NULL"
		if policy != nil {
			where += " AND workspace_id IN (SELECT id FROM " + queryauth.WorkspacesRelation().Name() + ")"
		}
		if len(workspaceIDs) > 0 {
			wsPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(workspaceIDs)), ",")
			where += " AND workspace_id IN (" + wsPlaceholders + ")"
			for _, id := range workspaceIDs {
				args = append(args, id)
			}
		}
		query := withPolicyCTE(policyDefs, "SELECT DISTINCT parent_id FROM items WHERE "+where)
		args = prependPolicyCTEArgs(policyArgs, args)
		rows, err := r.db.QueryReadContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("failed to query has_children: %w", err)
		}
		for rows.Next() {
			var parentID int
			if err := rows.Scan(&parentID); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("failed to scan has_children: %w", err)
			}
			result[parentID] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("failed to iterate has_children: %w", err)
		}
		_ = rows.Close()
	}
	return result, nil
}

// CountByHierarchyLevelContext returns the filtered item count per item-type
// hierarchy level. Levels with no matches are omitted.
func (r *ItemRepository) CountByHierarchyLevelContext(ctx context.Context, params ItemListParams) ([]HierarchyLevelCount, error) {
	whereClause, whereArgs := r.buildWhereClause(params)
	policyDefs, policyArgs := policyCTEDefs(params.Policy, nil, r.db.GetDriverName())
	query := withPolicyCTE(policyDefs, `SELECT COALESCE(it.hierarchy_level, 0) AS level, COALESCE(hl.name, '') AS name, COUNT(*) AS total `+
		ItemListFilterFromClause()+
		` LEFT JOIN hierarchy_levels hl ON hl.level = COALESCE(it.hierarchy_level, 0) `+
		whereClause+
		` GROUP BY COALESCE(it.hierarchy_level, 0), hl.name ORDER BY level`)
	args := prependPolicyCTEArgs(policyArgs, whereArgs)
	rows, err := r.db.QueryReadContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to count hierarchy levels: %w", err)
	}
	defer func() { _ = rows.Close() }()

	counts := make([]HierarchyLevelCount, 0)
	for rows.Next() {
		var count HierarchyLevelCount
		if err := rows.Scan(&count.Level, &count.Name, &count.Total); err != nil {
			return nil, fmt.Errorf("failed to scan hierarchy level count: %w", err)
		}
		counts = append(counts, count)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate hierarchy level counts: %w", err)
	}
	return counts, nil
}

// HierarchyDescendantsContext returns the matching descendants of each root,
// grouped by root and capped per root. Authorization is enforced on the root
// and every recursive hop, so an inaccessible intermediate breaks the path;
// the QL output filter is applied only after traversal so a readable
// intermediate filtered out of the results remains traversable.
func (r *ItemRepository) HierarchyDescendantsContext(ctx context.Context, params HierarchyReadParams) ([]HierarchyRootGroup, error) {
	if len(params.RootIDs) == 0 || (len(params.WorkspaceIDs) == 0 && (params.Policy == nil || params.Policy.Empty())) {
		return []HierarchyRootGroup{}, nil
	}
	perRoot := params.PerRootLimit
	if perRoot <= 0 {
		perRoot = defaultHierarchyPerRootLimit
	}
	if perRoot > 1000 {
		perRoot = 1000
	}
	perRootOffset := params.PerRootOffset
	if perRootOffset < 0 {
		perRootOffset = 0
	}

	authClause := func(alias string) (string, []any) {
		if params.Policy != nil {
			return alias + ".workspace_id IN (SELECT id FROM " + queryauth.WorkspacesRelation().Name() + ")", nil
		}
		if len(params.WorkspaceIDs) == 0 {
			return "1 = 0", nil
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(params.WorkspaceIDs)), ",")
		args := make([]any, 0, len(params.WorkspaceIDs))
		for _, id := range params.WorkspaceIDs {
			args = append(args, id)
		}
		return alias + ".workspace_id IN (" + placeholders + ")", args
	}
	outputClause := func(alias string) (string, []any) {
		if params.Policy == nil || len(params.WorkspaceIDs) == 0 {
			return "", nil
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(params.WorkspaceIDs)), ",")
		args := make([]any, 0, len(params.WorkspaceIDs))
		for _, id := range params.WorkspaceIDs {
			args = append(args, id)
		}
		return " AND " + alias + ".workspace_id IN (" + placeholders + ")", args
	}

	rootPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(params.RootIDs)), ",")
	rootAuth, rootAuthArgs := authClause("i")
	recAuth, recAuthArgs := authClause("c")

	args := make([]any, 0, len(params.RootIDs)+2*len(params.WorkspaceIDs)+len(params.Filters.QLArgs)+8)
	for _, id := range params.RootIDs {
		args = append(args, id)
	}
	args = append(args, rootAuthArgs...)

	recursiveWhere := "c.merged_into_item_id IS NULL AND " + recAuth
	args = append(args, recAuthArgs...)
	if params.MaxDepth > 0 {
		recursiveWhere += " AND t.depth < ?"
		args = append(args, params.MaxDepth)
	}

	ql := strings.TrimSpace(params.Filters.QLQuery)
	output, outputArgs := outputClause("i")
	args = append(args, outputArgs...)
	if params.Filters.WorkspaceID != nil {
		output += " AND i.workspace_id = ?"
		args = append(args, *params.Filters.WorkspaceID)
	}
	if ql != "" {
		output += " AND (" + ql + ")"
		args = append(args, params.Filters.QLArgs...)
	}
	args = append(args, perRootOffset, perRootOffset+perRoot)

	query := "WITH RECURSIVE tree(root_id, id, depth) AS (" +
		" SELECT i.id, i.id, 0 FROM items i WHERE i.id IN (" + rootPlaceholders +
		") AND i.merged_into_item_id IS NULL AND " + rootAuth +
		" UNION ALL" +
		" SELECT t.root_id, c.id, t.depth + 1 FROM items c JOIN tree t ON c.parent_id = t.id" +
		" WHERE " + recursiveWhere +
		"), ranked AS (" +
		" SELECT t.root_id, t.id, t.depth," +
		" ROW_NUMBER() OVER (PARTITION BY t.root_id ORDER BY t.depth, i.frac_index) AS rn," +
		" COUNT(*) OVER (PARTITION BY t.root_id) AS root_total" +
		" FROM tree t JOIN items i ON i.id = t.id" + ItemListFilterJoins() +
		" WHERE t.depth > 0" + output +
		"), page_items AS (" +
		" SELECT id, root_id AS hierarchy_root_id, depth AS hierarchy_depth, root_total AS hierarchy_root_total" +
		" FROM ranked WHERE rn > ? AND rn <= ?)" +
		hydrateItemPage(r.groupPageContext(), params.OmitDescriptions, ", hierarchy_root_id, hierarchy_depth, hierarchy_root_total") +
		" ORDER BY hierarchy_root_id, hierarchy_depth, i.frac_index"
	policyDefs, policyArgs := policyCTEDefs(params.Policy, nil, r.db.GetDriverName())
	query = withPolicyCTE(policyDefs, query)
	args = prependPolicyCTEArgs(policyArgs, args)

	rows, err := r.db.QueryReadContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query hierarchy descendants: %w", err)
	}
	defer func() { _ = rows.Close() }()

	groups := make([]HierarchyRootGroup, 0, len(params.RootIDs))
	index := make(map[int]int, len(params.RootIDs))
	for _, id := range params.RootIDs {
		index[id] = len(groups)
		groups = append(groups, HierarchyRootGroup{RootID: id, Items: []HierarchyItem{}})
	}
	for rows.Next() {
		var rootID, depth, rootTotal int
		item, err := scanItemRow(rows, &rootID, &depth, &rootTotal)
		if err != nil {
			return nil, err
		}
		idx, ok := index[rootID]
		if !ok {
			continue
		}
		groups[idx].Total = rootTotal
		groups[idx].Items = append(groups[idx].Items, HierarchyItem{Item: item, Depth: depth})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate hierarchy descendants: %w", err)
	}
	for i := range groups {
		groups[i].HasMore = groups[i].Total > perRootOffset+len(groups[i].Items)
	}
	return groups, nil
}
