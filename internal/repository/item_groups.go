package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/queryauth"
)

type ItemReportField struct {
	Identifier string
	CustomID   int
	Type       string
	Currency   string
}

type ItemReportParams struct {
	GroupBy    ItemReportField
	Sum        []ItemReportField
	GroupKey   string
	ItemOffset int
}

const (
	groupItemLimit    = 100
	groupPreviewLimit = 500
)

type ItemSum struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency,omitempty"`
}

type ItemGroup struct {
	Key   string               `json:"key"`
	Label string               `json:"label,omitempty"`
	Count int                  `json:"count"`
	Sums  map[string][]ItemSum `json:"sums"`
	Items []models.Item        `json:"items"`
}

type ItemGroupPage struct {
	Total      int                  `json:"total"`
	GroupCount int                  `json:"group_count"`
	Sums       map[string][]ItemSum `json:"sums"`
	Groups     []ItemGroup          `json:"groups"`
}

var reportColumns = map[string]string{
	"status": "i.status_id", "priority": "i.priority_id", "assignee": "i.assignee_id",
	"iteration": "i.iteration_id", "project": "i.project_id", "item_type": "i.item_type_id",
	"story_points": "i.story_points", "estimate": "i.estimate_minutes",
}

func (field ItemReportField) projection(postgres bool) string {
	if field.CustomID == 0 {
		return reportColumns[field.Identifier]
	}
	if postgres {
		return fmt.Sprintf(`(i.custom_field_values -> '%d')::text`, field.CustomID)
	}
	return fmt.Sprintf(`CASE WHEN json_valid(i.custom_field_values) THEN i.custom_field_values -> '$."%d"' END`, field.CustomID)
}

func (field ItemReportField) groupKey(raw string) string {
	if raw == "" || raw == "null" {
		return "none"
	}
	if field.CustomID == 0 {
		return raw
	}
	var value any
	if json.Unmarshal([]byte(raw), &value) != nil {
		return "none"
	}
	if entries, ok := value.([]any); ok && len(entries) > 0 {
		value = entries[0]
	}
	if reference, ok := value.(map[string]any); ok {
		value = reference["id"]
	}
	var key string
	switch v := value.(type) {
	case float64:
		key = strconv.FormatFloat(v, 'f', -1, 64)
	case string:
		key = strings.TrimSpace(v)
	case bool:
		key = strconv.FormatBool(v)
	default:
		return "none"
	}
	if key == "" {
		return "none"
	}
	switch field.Type {
	case "boolean", "checkbox":
		switch strings.ToLower(key) {
		case "false", "0", "no", "off":
			return "false"
		default:
			return "true"
		}
	case "date":
		return key[:min(len(key), 10)]
	}
	return key
}

type sumKey struct {
	field, currency string
}

type reportTotals map[sumKey]*big.Rat

func (totals reportTotals) add(key sumKey, value *big.Rat) {
	if totals[key] == nil {
		totals[key] = new(big.Rat)
	}
	totals[key].Add(totals[key], value)
}

func (totals reportTotals) result() map[string][]ItemSum {
	result := make(map[string][]ItemSum)
	for key, sum := range totals {
		precision, _ := sum.FloatPrec()
		result[key.field] = append(result[key.field], ItemSum{Amount: sum.FloatString(precision), Currency: key.currency})
	}
	for _, sums := range result {
		slices.SortFunc(sums, func(a, b ItemSum) int { return strings.Compare(a.Currency, b.Currency) })
	}
	return result
}

func (field ItemReportField) amount(raw string) (sumKey, *big.Rat) {
	key := sumKey{field: field.Identifier, currency: field.Currency}
	if raw == "" || raw == "null" {
		return key, nil
	}
	if field.Type == "money" {
		var value struct {
			Amount   json.RawMessage `json:"amount"`
			Currency string          `json:"currency"`
		}
		if json.Unmarshal([]byte(raw), &value) != nil {
			return key, nil
		}
		raw = string(value.Amount)
		if code := strings.ToUpper(strings.TrimSpace(value.Currency)); len(code) == 3 {
			key.currency = code
		}
	}
	text := strings.TrimSpace(strings.Trim(raw, `"`))
	if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
		return key, new(big.Rat).SetInt64(integer)
	}
	if len(text) > 512 || strings.ContainsAny(text, "_xXpP") {
		return key, nil
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
		return key, nil
	}
	decimal, _ := new(big.Rat).SetString(text)
	return key, decimal
}

type groupAccumulator struct {
	count int
	ids   []int
	sums  reportTotals
}

type reportAccumulator struct {
	params ItemReportParams
	page   PaginationParams
	total  int
	sums   reportTotals
	seen   map[string]*groupAccumulator
	keys   []string
}

func (a *reportAccumulator) group(key string) *groupAccumulator {
	if group, exists := a.seen[key]; exists {
		return group
	}
	var group *groupAccumulator
	if key == "none" || len(a.keys) >= a.page.Offset && len(a.keys)-a.page.Offset < a.page.Limit {
		group = &groupAccumulator{sums: make(reportTotals)}
	}
	if key != "none" {
		a.keys = append(a.keys, key)
	}
	a.seen[key] = group
	return group
}

func (a *reportAccumulator) collect(id int, values []sql.NullString) {
	var group *groupAccumulator
	if a.params.GroupBy.Identifier != "" {
		key := a.params.GroupBy.groupKey(values[0].String)
		if a.params.GroupKey != "" && key != a.params.GroupKey {
			return
		}
		group = a.group(key)
		if group != nil {
			group.count++
			if group.count > a.params.ItemOffset && len(group.ids) < groupItemLimit {
				group.ids = append(group.ids, id)
			}
		}
		values = values[1:]
	}
	a.total++
	for i, field := range a.params.Sum {
		key, amount := field.amount(values[i].String)
		if amount == nil {
			continue
		}
		a.sums.add(key, amount)
		if group != nil {
			group.sums.add(key, amount)
		}
	}
}

func (a *reportAccumulator) pageKeys() []string {
	keys := a.keys
	if a.seen["none"] != nil {
		keys = append(keys, "none")
	}
	keys = keys[min(len(keys), a.page.Offset):]
	return keys[:min(len(keys), a.page.Limit)]
}

// ItemGroups streams the authorized projection once. Only the requested group
// page retains subtotals and preview IDs. Both reads share one snapshot.
func (r *ItemRepository) ItemGroups(ctx context.Context, params ItemListParams, report ItemReportParams) (ItemGroupPage, error) {
	empty := ItemGroupPage{Groups: []ItemGroup{}, Sums: map[string][]ItemSum{}}
	if len(params.WorkspaceIDs) == 0 && (params.Policy == nil || params.Policy.Empty()) {
		return empty, nil
	}
	where, args := r.buildWhereClause(params)
	plan := r.buildItemListPagePlan(params, ItemListFilterFromClause(), where, args)
	columns := []string{"i.id"}
	order := ""
	if report.GroupBy.Identifier != "" {
		column := report.GroupBy.projection(plan.groupPageContext)
		columns = append(columns, column)
		if report.GroupKey != "" && report.GroupBy.CustomID == 0 {
			if report.GroupKey == "none" {
				plan.pageWhereClause += " AND " + column + " IS NULL"
			} else {
				key, err := strconv.Atoi(report.GroupKey)
				if err != nil || key <= 0 || strconv.Itoa(key) != report.GroupKey {
					return empty, nil
				}
				plan.pageWhereClause += " AND " + column + " = ?"
				plan.pageArgs = append(plan.pageArgs, key)
			}
		}
		order = r.buildOrderByClause(params)
	}
	for _, field := range report.Sum {
		columns = append(columns, field.projection(plan.groupPageContext))
	}
	query := withPolicyCTE(plan.policyCTEDefs, "SELECT "+strings.Join(columns, ", ")+" "+plan.pageFromClause+plan.pageWhereClause+order)
	var tx database.Tx
	var err error
	if plan.groupPageContext {
		tx, err = r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	} else {
		tx, err = beginItemListCursorTransaction(ctx, r.db)
	}
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback() }()
	if report.GroupKey != "" && report.GroupBy.CustomID == 0 && len(report.Sum) == 0 {
		return r.systemGroupItems(ctx, tx, plan, order, report, params.Pagination.Offset)
	}
	rows, err := tx.QueryContext(ctx, query, plan.pageArgs...)
	if err != nil {
		return empty, fmt.Errorf("query item groups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	acc := reportAccumulator{params: report, page: params.Pagination, sums: make(reportTotals), seen: make(map[string]*groupAccumulator)}
	var id int
	values := make([]sql.NullString, len(columns)-1)
	dest := []any{&id}
	for i := range values {
		dest = append(dest, &values[i])
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return empty, err
		}
		acc.collect(id, values)
	}
	if err := rows.Err(); err != nil {
		return empty, err
	}
	return r.hydrateGroupPage(ctx, tx, &acc)
}

// A continuation for a built-in field can page directly in SQL without
// sorting or transferring the other groups again.
func (r *ItemRepository) systemGroupItems(ctx context.Context, tx database.Tx, plan itemListPagePlan, order string, report ItemReportParams, groupOffset int) (ItemGroupPage, error) {
	page := ItemGroupPage{Groups: []ItemGroup{}, Sums: map[string][]ItemSum{}}
	count := withPolicyCTE(plan.policyCTEDefs, "SELECT COUNT(*) "+plan.pageFromClause+plan.pageWhereClause)
	if err := tx.QueryRowContext(ctx, count, plan.pageArgs...).Scan(&page.Total); err != nil || page.Total == 0 {
		return page, err
	}
	page.GroupCount = 1
	if groupOffset != 0 {
		return page, nil
	}
	query := itemListHydratedPageQuery(plan, order, groupItemLimit, report.ItemOffset, true)
	rows, err := tx.QueryContext(ctx, query, plan.pageArgs...)
	if err != nil {
		return page, err
	}
	defer func() { _ = rows.Close() }()
	items, err := r.scanItemList(rows)
	if err != nil {
		return page, err
	}
	page.Groups = append(page.Groups, ItemGroup{Key: report.GroupKey, Count: page.Total, Items: items, Sums: map[string][]ItemSum{}})
	return page, rows.Err()
}

func (r *ItemRepository) hydrateGroupPage(ctx context.Context, tx database.Tx, acc *reportAccumulator) (ItemGroupPage, error) {
	keys := acc.pageKeys()
	page := ItemGroupPage{Total: acc.total, GroupCount: len(acc.seen), Sums: acc.sums.result(), Groups: make([]ItemGroup, 0, len(keys))}
	if len(keys) == 0 {
		return page, nil
	}
	limit := min(groupItemLimit, groupPreviewLimit/len(keys))
	var ids []int
	for _, key := range keys {
		group := acc.seen[key]
		group.ids = group.ids[:min(limit, len(group.ids))]
		ids = append(ids, group.ids...)
	}
	byID := make(map[int]models.Item, len(ids))
	if len(ids) > 0 {
		query := "WITH page_items AS (SELECT id FROM items WHERE id IN (" + placeholders(len(ids)) + "))" +
			hydrateItemPage(r.groupPageContext(), true, "")
		rows, err := tx.QueryContext(ctx, query, intArgs(ids)...)
		if err != nil {
			return page, err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			item, err := scanItemRow(rows)
			if err != nil {
				return page, err
			}
			byID[item.ID] = item
		}
		if err := rows.Err(); err != nil {
			return page, err
		}
	}
	for _, key := range keys {
		group := acc.seen[key]
		items := make([]models.Item, 0, len(group.ids))
		for _, id := range group.ids {
			items = append(items, byID[id])
		}
		page.Groups = append(page.Groups, ItemGroup{Key: key, Count: group.count, Sums: group.sums.result(), Items: items})
	}
	return page, nil
}

// PlanningGroupNames resolves scalar custom references within the same planning
// scope as the milestone and iteration lists, including global entries.
func (r *ItemRepository) PlanningGroupNames(ctx context.Context, fieldType string, ids, workspaceIDs []int, policy *queryauth.WorkspacePolicy) (map[int]string, error) {
	names := make(map[int]string)
	if len(ids) == 0 || (policy == nil && len(workspaceIDs) == 0) {
		return names, nil
	}
	table := "milestones"
	if fieldType == "iteration" {
		table = "iterations"
	}
	defs, args := policyCTEDefs(policy, nil, r.db.GetDriverName())
	args = append(args, intArgs(ids)...)
	visible := "SELECT id FROM " + queryauth.WorkspacesRelation().Name()
	if policy == nil {
		visible = placeholders(len(workspaceIDs))
		args = append(args, intArgs(workspaceIDs)...)
	}
	query := "SELECT id, name FROM " + table + " WHERE id IN (" + placeholders(len(ids)) + ") AND (is_global = TRUE OR workspace_id IN (" + visible + "))"
	rows, err := r.db.QueryReadContext(ctx, withPolicyCTE(defs, query), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		names[id] = name
	}
	return names, rows.Err()
}
