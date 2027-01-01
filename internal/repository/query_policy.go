package repository

import (
	"encoding/json"
	"fmt"
	"strings"

	"windshift/internal/database"
	"windshift/internal/queryauth"
)

func policyCTEDefs(workspacePolicy *queryauth.WorkspacePolicy, assetSets *queryauth.AssetSetPolicy, driver string) (cteDefs string, args []any) {
	defs := make([]string, 0, 2)
	args = make([]any, 0, 3)
	if workspacePolicy != nil {
		def, defArgs := workspacePolicyCTEDef(*workspacePolicy, driver)
		defs = append(defs, def)
		args = append(args, defArgs...)
	}
	if assetSets != nil {
		def, defArgs := assetSetPolicyCTEDef(*assetSets, driver)
		defs = append(defs, def)
		args = append(args, defArgs...)
	}
	return strings.Join(defs, ", "), args
}

func workspacePolicyCTEDef(policy queryauth.WorkspacePolicy, driver string) (definition string, args []any) {
	encoded, _ := json.Marshal(policy.WorkspaceIDs())
	member := "SELECT CAST(value AS INTEGER) FROM json_each(?)"
	if database.IsPostgresDriver(driver) {
		member = "SELECT CAST(value AS INTEGER) FROM jsonb_array_elements_text(CAST(? AS jsonb))"
	}
	def := fmt.Sprintf(
		"%s(id) AS (SELECT w.id FROM workspaces w WHERE w.active = TRUE AND (? OR w.id IN (%s)))",
		queryauth.WorkspacesRelation().Name(), member,
	)
	return def, []any{policy.IsSystemAdmin(), string(encoded)}
}

func assetSetPolicyCTEDef(policy queryauth.AssetSetPolicy, driver string) (definition string, args []any) {
	encoded, _ := json.Marshal(policy.SetIDs())
	member := "SELECT CAST(value AS INTEGER) FROM json_each(?)"
	if database.IsPostgresDriver(driver) {
		member = "SELECT CAST(value AS INTEGER) FROM jsonb_array_elements_text(CAST(? AS jsonb))"
	}
	def := fmt.Sprintf("%s(id) AS (%s)", queryauth.AssetSetsRelation().Name(), member)
	return def, []any{string(encoded)}
}

func withPolicyCTE(defs, query string) string {
	if defs == "" {
		return query
	}
	switch {
	case strings.HasPrefix(query, "WITH RECURSIVE "):
		return "WITH RECURSIVE " + defs + ", " + strings.TrimPrefix(query, "WITH RECURSIVE ")
	case strings.HasPrefix(query, "WITH "):
		return "WITH " + defs + ", " + strings.TrimPrefix(query, "WITH ")
	default:
		return "WITH " + defs + " " + query
	}
}

func prependPolicyCTEArgs(defsArgs, queryArgs []any) []any {
	if len(defsArgs) == 0 {
		return queryArgs
	}
	args := make([]any, 0, len(defsArgs)+len(queryArgs))
	args = append(args, defsArgs...)
	args = append(args, queryArgs...)
	return args
}

// ApplyWorkspacePolicyCTE wraps a complete query with the cached
// workspace-policy relation and prepends its bound arguments.
func ApplyWorkspacePolicyCTE(query string, args []any, policy queryauth.WorkspacePolicy, driver string) (wrappedQuery string, wrappedArgs []any) {
	defs, policyArgs := policyCTEDefs(&policy, nil, driver)
	return withPolicyCTE(defs, query), prependPolicyCTEArgs(policyArgs, args)
}

// ApplyAssetPolicyCTE wraps a complete query with both independent asset
// policy relations and prepends their bound arguments.
func ApplyAssetPolicyCTE(query string, args []any, policy queryauth.AssetPolicy, driver string) (wrappedQuery string, wrappedArgs []any) {
	defs, policyArgs := policyCTEDefs(&policy.Workspaces, &policy.AssetSets, driver)
	return withPolicyCTE(defs, query), prependPolicyCTEArgs(policyArgs, args)
}
