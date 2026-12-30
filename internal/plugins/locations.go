package plugins

import (
	"cmp"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
)

type location struct {
	kind     string
	sections bool
}

var (
	itemLocation  = location{kind: "item"}
	menuLocation  = location{kind: "item", sections: true}
	panelLocation = location{kind: "panel"}
	extensionID   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
)

// adminTabSections mirrors the stable group IDs in the admin navigation
// registry plus the Plugins fallback group.
var adminTabSections = map[string]struct{}{
	"general":           {},
	"content-structure": {},
	"workflow-process":  {},
	"integration-links": {},
	"users-access":      {},
	"communication":     {},
	"asset-management":  {},
	"system":            {},
	"plugins":           {},
}

var locations = map[string]location{
	"admin.tab":                   itemLocation,
	"admin.sso.tab":               itemLocation,
	ExtensionPointEditorMarkdown:  {kind: "provider"},
	"global.navigation":           itemLocation,
	"global.user.menu":            menuLocation,
	"global.commands":             itemLocation,
	"dashboard.widget":            panelLocation,
	"profile.tab":                 itemLocation,
	"search.results.actions":      menuLocation,
	"workspace.navigation":        itemLocation,
	"workspace.overview.widget":   panelLocation,
	"workspace.settings.tab":      itemLocation,
	"workspace.analytics.panel":   panelLocation,
	"workspace.queue.actions":     menuLocation,
	"collection.view":             itemLocation,
	"collection.actions":          menuLocation,
	"board.actions":               menuLocation,
	"board.card.actions":          itemLocation,
	"backlog.row.actions":         itemLocation,
	"item.create.panel":           panelLocation,
	"item.detail.actions":         menuLocation,
	"item.detail.sidebar":         panelLocation,
	"item.detail.toolbar":         itemLocation,
	"item.detail.content":         panelLocation,
	"item.detail.tab":             itemLocation,
	"item.comment.actions":        itemLocation,
	"item.attachment.actions":     itemLocation,
	"item.row.actions":            itemLocation,
	"item.bulk.actions":           menuLocation,
	"personal.task.actions":       itemLocation,
	"personal.task.content":       panelLocation,
	"page.detail.actions":         menuLocation,
	"page.detail.content":         panelLocation,
	"requirement.detail.actions":  itemLocation,
	"requirement.detail.content":  panelLocation,
	"iteration.detail.actions":    menuLocation,
	"iteration.detail.content":    panelLocation,
	"milestone.detail.actions":    menuLocation,
	"milestone.detail.tab":        itemLocation,
	"time.tab":                    itemLocation,
	"time.report.actions":         itemLocation,
	"team.detail.tab":             itemLocation,
	"organization.detail.content": panelLocation,
	"contact.detail.content":      panelLocation,
	"asset.detail.actions":        menuLocation,
	"asset.detail.content":        panelLocation,
	"testing.navigation":          itemLocation,
	"testing.case.content":        panelLocation,
	"testing.run.content":         panelLocation,
	"testing.reports.tab":         itemLocation,
	"agent.profile.tab":           itemLocation,
	"manage.navigation":           itemLocation,
	"channel.settings.tab":        itemLocation,
	"asset.set.settings.tab":      itemLocation,
	"portal.navigation":           itemLocation,
	"portal.home.content":         panelLocation,
	"portal.request.actions":      itemLocation,
	"portal.request.sidebar":      panelLocation,
}

func normalizeFragments(extensions []Extension, assets []Asset) error {
	byKey := make(map[string]*Extension, len(extensions))
	for i := range extensions {
		e := &extensions[i]
		key := e.PluginName + ":" + e.ID
		spec, ok := locations[e.Point]
		if !ok && e.Kind == "" {
			slog.Warn("ignoring unknown legacy extension point", "extension", key, "point", e.Point)
			continue
		}
		if !ok || !extensionID.MatchString(e.ID) || byKey[key] != nil {
			return fmt.Errorf("%s at %s: unknown point or invalid/duplicate id", key, e.Point)
		}
		byKey[key] = e
		if err := spec.normalize(e, assets); err != nil {
			return fmt.Errorf("%s at %s: %w", key, e.Point, err)
		}
	}
	for _, e := range extensions {
		if _, ok := locations[e.Point]; !ok {
			continue
		}
		if e.Section != "" {
			if e.Point == "admin.tab" {
				if _, ok := adminTabSections[e.Section]; !ok {
					return fmt.Errorf("%s:%s at %s: invalid section %q", e.PluginName, e.ID, e.Point, e.Section)
				}
			} else {
				s := byKey[e.Section]
				if s == nil || s.Kind != "section" || s.Point != e.Point {
					return fmt.Errorf("%s:%s at %s: invalid section %q", e.PluginName, e.ID, e.Point, e.Section)
				}
			}
		}
		if e.Target != nil {
			panel := byKey[e.Target.Reveal]
			if panel == nil || panel.Point != "item.detail.sidebar" {
				return fmt.Errorf("%s:%s at %s: invalid reveal target %q", e.PluginName, e.ID, e.Point, e.Target.Reveal)
			}
		}
	}
	return nil
}

func (spec location) normalize(e *Extension, assets []Asset) error {
	if e.Kind == "" {
		e.Kind = spec.kind
	}
	if strings.TrimSpace(e.Label) == "" && e.Kind != "provider" {
		return fmt.Errorf("label is required")
	}
	if e.Capability != "" && e.Point != "manage.navigation" {
		return fmt.Errorf("capability is only supported for delegated management")
	}
	if e.When != nil {
		if strings.HasPrefix(e.Point, "admin.") || e.Point == ExtensionPointEditorMarkdown {
			return fmt.Errorf("when is not supported at this point")
		}
		if slices.ContainsFunc(e.When.WorkspaceIDs, func(id int) bool { return id <= 0 }) ||
			slices.ContainsFunc(e.When.ItemTypeIDs, func(id int) bool { return id <= 0 }) {
			return fmt.Errorf("condition IDs must be positive")
		}
	}
	if e.Kind == "section" && spec.sections && e.Component == "" && e.Section == "" && e.Target == nil {
		return nil
	}
	if e.Kind != spec.kind || (e.Section != "" && !spec.sections && e.Point != "admin.tab") {
		return fmt.Errorf("unsupported kind %q or section", e.Kind)
	}
	if e.Point == "admin.sso.tab" && e.ID == "oidc" {
		return fmt.Errorf("reserved subtab")
	}
	if e.Point == "manage.navigation" && e.Capability != "canManageAssets" && e.Capability != "canManageChannels" {
		return fmt.Errorf("management capability is required")
	}
	if e.Target != nil {
		if e.Point != "item.detail.actions" || e.Component != "" {
			return fmt.Errorf("only an item detail action without a component can reveal a panel")
		}
		return nil
	}
	if e.Component == "" && strings.HasPrefix(e.Point, "admin.") {
		e.Component = "index.html"
	}
	if err := validateAssetFilePath(e.Component); err != nil {
		return err
	}
	if e.Styles != "" {
		if err := validateAssetFilePath(e.Styles); err != nil {
			return err
		}
	}
	if strings.HasPrefix(e.Point, "portal.") && assetAuth(assets, e.Component) != RouteAuthNone {
		return fmt.Errorf("portal components require an explicitly public asset")
	}
	return nil
}

func sortFragments(list []Extension) {
	slices.SortFunc(list, func(a, b Extension) int {
		if a.Order != b.Order {
			return cmp.Compare(a.Order, b.Order)
		}
		return strings.Compare(a.PluginName+":"+a.ID, b.PluginName+":"+b.ID)
	})
}

// VisibleExtensions separates customer discovery from staff and system settings.
func (m *Manager) VisibleExtensions(portal, admin bool) map[string][]Extension {
	points := m.GetExtensions()
	for point := range points {
		_, known := locations[point]
		if !known || strings.HasPrefix(point, "portal.") != portal || (strings.HasPrefix(point, "admin.") && !admin) || (point == "manage.navigation" && admin) {
			delete(points, point)
		}
	}
	return points
}
