package services

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"windshift/internal/models"
	"windshift/internal/money"
	"windshift/internal/repository"
	"windshift/internal/validation"
)

type ItemGroupRequest struct {
	GroupBy    string
	Sum        string
	GroupKey   string
	ItemOffset int
}

func (s *ItemApplicationService) ItemGroups(ctx context.Context, request ItemListRequest, options ItemGroupRequest) (repository.ItemGroupPage, error) {
	empty := repository.ItemGroupPage{Groups: []repository.ItemGroup{}, Sums: map[string][]repository.ItemSum{}}
	reader := request.Reader
	if reader.UserID == 0 {
		reader.UserID = request.UserID
	}
	selection, err := s.ResolveItemSelection(ctx, ItemSelectionRequestFromList(request, reader))
	if err != nil {
		return empty, err
	}
	if selection.Empty {
		return empty, nil
	}
	report, err := s.reportFields(ctx, options)
	if err != nil {
		return empty, err
	}
	params := ListWithQLParamsForSelection(request, selection)
	resolved, err := s.crud.resolveListParams(ctx, params)
	if err != nil {
		return empty, err
	}
	page, err := s.items.ItemGroups(ctx, resolved, report)
	if err != nil {
		return empty, err
	}
	var flat []models.Item
	for _, group := range page.Groups {
		flat = append(flat, group.Items...)
	}
	if len(flat) > 0 {
		if err := s.enrich(ctx, request.UserID, flat); err != nil {
			return empty, err
		}
		for i := range page.Groups {
			n := len(page.Groups[i].Items)
			page.Groups[i].Items = flat[:n:n]
			flat = flat[n:]
		}
	}
	if report.GroupBy.CustomID != 0 && (report.GroupBy.Type == "milestone" || report.GroupBy.Type == "iteration") {
		if err := s.labelPlanningGroups(ctx, page.Groups, report.GroupBy.Type, selection); err != nil {
			return empty, err
		}
	}
	return page, nil
}

func (s *ItemApplicationService) labelPlanningGroups(ctx context.Context, groups []repository.ItemGroup, fieldType string, selection ResolvedItemSelection) error {
	ids := make([]int, 0, len(groups))
	for _, group := range groups {
		if id, err := strconv.Atoi(group.Key); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	names, err := s.items.PlanningGroupNames(ctx, fieldType, ids, selection.WorkspaceIDs, selection.Policy)
	if err != nil {
		return err
	}
	for i := range groups {
		id, _ := strconv.Atoi(groups[i].Key)
		groups[i].Label = names[id]
	}
	return nil
}

func (s *ItemApplicationService) reportFields(ctx context.Context, options ItemGroupRequest) (repository.ItemReportParams, error) {
	report := repository.ItemReportParams{GroupKey: options.GroupKey, ItemOffset: options.ItemOffset}
	if options.GroupBy == "" && (options.Sum == "" || options.GroupKey != "") {
		return report, &validation.ValidationError{Field: "group_by", Message: "specify a grouping field or sum columns"}
	}
	if options.ItemOffset != 0 && options.GroupKey == "" {
		return report, &validation.ValidationError{Field: "item_offset", Message: "item_offset requires group_key"}
	}
	kind, key, _ := strings.Cut(options.GroupBy, ":")
	var sums []string
	if options.Sum != "" {
		sums = strings.SplitN(options.Sum, ",", 65)
	}
	if len(sums) > 64 {
		return report, &validation.ValidationError{Field: "sum", Message: "specify at most 64 distinct sum columns"}
	}
	var ids []int
	for _, identifier := range append(sums, key) {
		if id, err := strconv.Atoi(identifier); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	defs, err := repository.NewCustomFieldRepository(s.db).ListByIDs(ctx, ids)
	if err != nil {
		return report, err
	}
	fields := make(map[string]models.CustomFieldDefinition, len(defs))
	for _, def := range defs {
		fields[strconv.Itoa(def.ID)] = def
	}
	if options.GroupBy != "" {
		switch kind {
		case "custom":
			def := fields[key]
			if groupableCustomField(def) {
				report.GroupBy = repository.ItemReportField{Identifier: key, CustomID: def.ID, Type: def.FieldType}
			}
		case "system":
			switch key {
			case "status", "priority", "assignee", "iteration", "project", "item_type":
				report.GroupBy = repository.ItemReportField{Identifier: key}
			}
		}
		if report.GroupBy.Identifier == "" {
			return report, &validation.ValidationError{Field: "group_by", Message: "unsupported grouping field"}
		}
	}
	seen := make(map[string]bool)
	instanceCurrency := ""
	for _, key := range sums {
		if seen[key] {
			return report, &validation.ValidationError{Field: "sum", Message: "duplicate sum column"}
		}
		seen[key] = true
		field := repository.ItemReportField{Identifier: key}
		if key != "story_points" && key != "estimate" {
			def := fields[key]
			if def.FieldType != "number" && def.FieldType != "money" {
				return report, &validation.ValidationError{Field: "sum", Message: "unsupported sum column"}
			}
			field.CustomID, field.Type = def.ID, def.FieldType
			if def.FieldType == "money" {
				if instanceCurrency == "" {
					raw, _, err := repository.NewSystemSettingRepository(s.db).GetValue("currency")
					if err != nil {
						return report, err
					}
					instanceCurrency = money.Default
					if code, err := money.Normalize(raw); err == nil {
						instanceCurrency = code
					}
				}
				var config struct{ Currency string }
				_ = json.Unmarshal([]byte(def.Options), &config)
				field.Currency = instanceCurrency
				if code, err := money.Normalize(config.Currency); err == nil {
					field.Currency = code
				}
			}
		}
		report.Sum = append(report.Sum, field)
	}
	return report, nil
}

func groupableCustomField(def models.CustomFieldDefinition) bool {
	switch def.FieldType {
	case "select", models.CustomFieldTypeCascadingSelect, "user", "iteration", "milestone", "portalcustomer", "customerorganisation", "boolean", "checkbox", "date": //nolint:misspell // stored field type
		return true
	case "asset":
		var config struct{ Multi bool }
		_ = json.Unmarshal([]byte(def.Options), &config)
		return !config.Multi
	}
	return false
}
