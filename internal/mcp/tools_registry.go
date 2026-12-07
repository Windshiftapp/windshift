package mcp

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"windshift/internal/aitools"
	"windshift/internal/models"
	"windshift/internal/services"
)

// registerAITools uses raw AddTool so MCP and aitools share registry-generated
// JSON Schema bytes; handlers unmarshal registry-validated arguments directly.
func (ms *MCPServer) registerAITools() {
	for _, e := range aitools.Default.All() {
		if !e.AvailableFor(aitools.SourceMCP) {
			continue
		}
		entry := e // capture per iteration
		ms.toolScopes[entry.Name] = append([]string(nil), entry.Scopes...)
		ms.server.AddTool(&mcp.Tool{
			Name:        entry.Name,
			Description: entry.Description,
			InputSchema: entry.Schema,
			Annotations: toolAnnotations(entry),
			Meta: mcp.Meta{
				"required_scopes": append([]string(nil), entry.Scopes...),
			},
		}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			user := userFromContext(ctx)
			if user == nil {
				return errNoAuth(), nil
			}
			// mcp:access opens MCP only; declared scopes still gate each tool.
			// In-product cookie-session chat does not use this token path.
			if res, ok := ms.checkToolScopes(ctx, entry); !ok {
				return res, nil
			}
			env, err := ms.buildEnv(user)
			if err != nil {
				return errInternal("build env", err), nil
			}
			token := apiTokenFromContext(ctx)
			env.ScopeAllowed = func(scope string) bool {
				return ms.deps.TokenManager.CheckTokenPermissions(token, []string{scope})
			}
			parsed := entry.NewArgs()
			if len(req.Params.Arguments) > 0 {
				if err := json.Unmarshal(req.Params.Arguments, parsed); err != nil {
					return toolErrorf("invalid arguments: %v", err), nil
				}
			}
			out, err := entry.Run(ctx, env, parsed)
			if err != nil {
				return errInternal(entry.Name, err), nil
			}
			b, err := json.Marshal(out)
			if err != nil {
				return toolErrorf("marshal result: %v", err), nil
			}
			result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}
			var structured map[string]any
			if json.Unmarshal(b, &structured) == nil && structured != nil {
				result.StructuredContent = json.RawMessage(b)
				if message, ok := structured["error"].(string); ok && message != "" {
					result.IsError = true
				}
			}
			return result, nil
		})
	}
}

// filterToolListing narrows the tools/list result to the tools the calling
// bearer token can actually invoke. Listings and dispatch therefore agree:
// a narrow token never sees a tool that would reject its call, and
// write-implies-read comes from the same CheckTokenPermissions rule the
// call-time gate uses. Per-resource authorization still happens inside each
// tool.
func (ms *MCPServer) filterToolListing(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		result, err := next(ctx, method, req)
		if err != nil || method != methodListTools {
			return result, err
		}
		list, ok := result.(*mcp.ListToolsResult)
		if !ok {
			return result, err
		}
		list.Tools = ms.toolsVisibleToToken(ctx, list.Tools)
		return list, nil
	}
}

// toolsVisibleToToken keeps the registered tools every one of whose required
// scopes the token holds. Everything in the listing came from the registry at
// construction, so an unknown tool is a bug and fails closed.
func (ms *MCPServer) toolsVisibleToToken(ctx context.Context, tools []*mcp.Tool) []*mcp.Tool {
	token := apiTokenFromContext(ctx)
	if token == nil {
		return nil
	}
	visible := make([]*mcp.Tool, 0, len(tools))
	for _, tool := range tools {
		scopes, ok := ms.toolScopes[tool.Name]
		if !ok {
			continue
		}
		if ms.deps.TokenManager.CheckTokenPermissions(token, scopes) {
			visible = append(visible, tool)
		}
	}
	return visible
}

func toolAnnotations(entry aitools.Entry) *mcp.ToolAnnotations {
	destructive := entry.Access == aitools.AccessDestructive || entry.Access == aitools.AccessAdmin
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    entry.Access == aitools.AccessRead,
		DestructiveHint: &destructive,
	}
}

// checkToolScopes verifies the request's validated API token carries every
// scope the tool declared (aitools registrations mirror the v1 router's
// per-route gating; write scopes imply the matching read scope). Returns a
// tool-error result naming the missing scopes when the check fails. Fails
// closed when no token is in context — only bearerAuthMiddleware puts one
// there, so a missing token means the request bypassed token auth somehow.
func (ms *MCPServer) checkToolScopes(ctx context.Context, entry aitools.Entry) (*mcp.CallToolResult, bool) {
	token := apiTokenFromContext(ctx)
	if token == nil {
		return errNoAuth(), false
	}
	var missing []string
	for _, scope := range entry.Scopes {
		if !ms.deps.TokenManager.CheckTokenPermissions(token, []string{scope}) {
			missing = append(missing, scope)
		}
	}
	if len(missing) > 0 {
		return toolErrorf("token missing required scope: %s", strings.Join(missing, ", ")), false
	}
	return nil, true
}

// buildEnv constructs an aitools.Env scoped to the calling user. Permissions
// are resolved fresh on each call (no per-session caching) — fine because
// MCP requests are usually one-shot.
func (ms *MCPServer) buildEnv(user *models.User) (*aitools.Env, error) {
	wsIDs, err := ms.accessibleWorkspaceIDs(user.ID)
	if err != nil {
		return nil, err
	}
	timezone, err := services.LookupUserTimezone(ms.deps.DB, user.ID)
	if err != nil {
		return nil, err
	}
	return &aitools.Env{
		DB:                     ms.deps.DB,
		UserID:                 user.ID,
		Username:               user.FullName,
		Timezone:               timezone,
		Source:                 aitools.SourceMCP,
		AccessibleWorkspaceIDs: wsIDs,
		PermService:            ms.deps.PermissionService,
		TimePermService:        ms.deps.TimePermissionService,
		TimerService:           ms.deps.TimerService,
		CommentService:         ms.deps.CommentService,
		ItemDeletionService:    ms.deps.ItemDeletionService,
		ItemApplication:        ms.deps.ItemApplicationService,
		ApprovalService:        ms.deps.ApprovalService,
		TimeWorklogService:     ms.deps.TimeWorklogService,
		ReadServices:           ms.deps.ReadServices,
		PageApplicationService: ms.deps.PageApplicationService,
		PageDiagramService:     ms.deps.PageDiagramService,
		ActionService:          ms.deps.ActionService,
	}, nil
}
