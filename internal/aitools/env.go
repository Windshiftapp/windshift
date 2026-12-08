// Package aitools provides canonical agent tools shared by in-app chat and MCP
// adapters through one registry.
package aitools

import (
	"fmt"
	"log/slog"

	"windshift/internal/database"
	"windshift/internal/itemevents"
	"windshift/internal/logger"
	"windshift/internal/models"
	"windshift/internal/services"
)

// Source identifies which adapter is invoking a tool. Used by mutating tools
// to tag audit-log entries so cookie-auth writes (HTTP handlers) can be
// distinguished from agent-driven writes (chat / MCP).
const (
	SourceAIChat        = "ai_chat"
	SourceMCP           = "mcp"
	SourceStandardAgent = "standard_agent"
)

// Env provides tools their caller, services, and readable workspaces. Tools
// must gate workspace data through AccessibleWorkspaceIDs regardless of adapter.
type Env struct {
	DB       database.Database
	UserID   int
	Username string // Cached at Env-construction time for audit logs
	Timezone string // Validated IANA timezone for the acting user
	Source   string // SourceAIChat | SourceMCP — for audit trail
	// RunID is the agent_runs row this invocation belongs to, when the caller
	// has one (the chat, the coding agent). It is what lets a resulting change
	// name the turn that caused it — the model and cost behind the edit. Zero
	// for surfaces with no run to point at, such as MCP.
	RunID                  int
	AccessibleWorkspaceIDs []int
	// AuditDetails contains adapter-supplied correlation identifiers only.
	// Raw tool arguments and results must never be placed here.
	AuditDetails map[string]any
	// Grants contains immutable resources supplied by the Standard run snapshot.
	Grants *models.RunGrants
	// CapabilityGroups are the Standard profile's configured groups. Standard
	// tools that span groups consult them so a profile without the Time or
	// Tests group cannot read that data through a Planning tool. Adapters that
	// admit tools by scope (chat, MCP) leave it empty and the scope checks
	// apply instead.
	CapabilityGroups []string

	PermService     *services.PermissionService
	TimePermService *services.TimePermissionService
	TimerService    *services.TimerService
	CommentService  *services.CommentService
	ApprovalService *services.ApprovalService
	// ItemDeletionService is the fully wired user-facing destructive pipeline.
	// MCP receives the instance shared with cookie and REST v1; chat embeddings
	// may leave it nil and tools construct a side-effect-light fallback.
	ItemDeletionService *services.ItemDeletionApplicationService
	// PageApplicationService is the shared permission-aware page mutation
	// pipeline. MCP receives the production instance used by both HTTP
	// surfaces; chat embeddings may use the nil-safe fallback in pages.go.
	PageApplicationService *services.PageApplicationService
	// PageDiagramService owns immutable Page-diagram attachment mutations.
	PageDiagramService *services.PageDiagramService
	// ItemApplication is the shared, fully wired item mutation pipeline (create
	// and update). Tools must route item writes through it so agent writes get
	// the same mention processing, cache invalidation, and created/updated
	// events as the HTTP surfaces. Nil-safe: a local pipeline without the
	// server's emitters is constructed on demand.
	ItemApplication *services.ItemApplicationService
	// TimeWorklogService is the shared worklog validation and persistence
	// boundary. log_time routes through it so the description policy and
	// warnings match the HTTP surfaces. Nil-safe: a local service is
	// constructed on demand.
	TimeWorklogService *services.TimeWorklogService
	// ActionService is the optional cache-invalidation hook for tools that
	// create or mutate actions. Nil-safe: tools must check before calling
	// InvalidateWorkspaceCache so they degrade to "next periodic refresh"
	// when the adapter (chat handler / MCP server) wasn't wired with one.
	ActionService *services.ActionService
	ReadServices  *ReadServices
	ScopeAllowed  func(string) bool
}

// Audit resource types for entities internal/logger doesn't define a
// Resource* constant for (their HTTP surfaces don't write central audit rows
// yet). Kept here so every aitools call site spells them identically.
const (
	resourceDiagram     = "diagram"
	resourceItemLink    = "item_link"
	resourceTimeWorklog = "time_worklog"
	resourceTimer       = "timer"
	resourceTestResult  = "test_result"
)

// AuditWrite records an agent-driven mutation in the central audit log.
// entityType is the audit resource type (logger.Resource* where one exists,
// e.g. "item", "comment", "page"), entityID the mutated row's ID, toolName
// the aitools tool that performed the write (stored as the action type so
// agent writes are queryable per tool), and summary a human-readable
// resource name. The Env Source (ai_chat | mcp) is written to the event's
// Source field, so the audit trail can distinguish agent writes from
// cookie-auth writes. Best-effort: failures are logged, never propagated, so
// a successful tool call is not broken by an audit miss (same policy as the
// diagram history writes).
func (e *Env) AuditWrite(entityType string, entityID int, toolName, summary string) {
	e.audit(toolName, entityType, entityID, summary, nil)
}

// audit is the single audit choke point for aitools writes — AuditWrite and
// actions.go's emitActionAudit both funnel through it. IP/UserAgent are
// empty by design: the call originates from the chat/MCP adapter, not a
// direct HTTP request.
func (e *Env) audit(actionType, resourceType string, resourceID int, resourceName string, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	for key, value := range e.AuditDetails {
		details[key] = value
	}
	source := e.Source
	if source == "" {
		source = "unknown"
	}
	id := resourceID
	err := logger.LogAudit(e.DB, logger.AuditEvent{
		UserID:       e.UserID,
		Username:     e.Username,
		Source:       source,
		ActionType:   actionType,
		ResourceType: resourceType,
		ResourceID:   &id,
		ResourceName: resourceName,
		Details:      details,
		Success:      true,
	})
	if err != nil {
		slog.Warn("aitool audit log failed",
			slog.String("component", "aitools"),
			slog.String("action_type", actionType),
			slog.String("resource_type", resourceType),
			slog.Int("resource_id", resourceID),
			slog.Any("error", err),
		)
	}
}

// itemApplication returns the configured item mutation pipeline, or a local
// one when the embedder did not supply the server's shared instance. The
// fallback keeps tools working without the process-wide emitters, matching the
// pre-injection behavior.
func (e *Env) itemApplication() *services.ItemApplicationService {
	if e.ItemApplication != nil {
		return e.ItemApplication
	}
	return services.NewItemApplicationService(
		e.DB,
		e.PermService,
		services.NewItemCreationService(e.DB, e.PermService),
		services.NewItemUpdateApplicationService(e.DB, e.PermService),
		services.NewItemDeletionApplicationService(e.DB, e.PermService),
	)
}

// timeWorklogService returns the configured worklog service, or a local one.
func (e *Env) timeWorklogService() *services.TimeWorklogService {
	if e.TimeWorklogService != nil {
		return e.TimeWorklogService
	}
	return services.NewTimeWorklogService(e.DB)
}

// HasWorkspaceAccess reports whether the caller can touch the given workspace.
func (e *Env) HasWorkspaceAccess(workspaceID int) bool {
	for _, id := range e.AccessibleWorkspaceIDs {
		if id == workspaceID {
			return true
		}
	}
	return false
}

// planningContainerVisible reports whether a planning container (iteration or
// milestone) is inside this caller's surface. General chat and MCP act with the
// user's full accessible workspace set, so they only need the container to be
// readable by that user; Standard runs are bound to their profile workspace, so
// containers from another workspace — and global containers that aggregate
// across workspaces — stay out of reach.
func (e *Env) planningContainerVisible(isGlobal bool, workspaceID *int) bool {
	if e.Source != SourceStandardAgent {
		return true
	}
	if isGlobal || workspaceID == nil {
		return false
	}
	return e.HasWorkspaceAccess(*workspaceID)
}

// workspaceGrant is the effective workspace grant for data reads: nil for
// surfaces that act with the identity's full workspace set (chat, MCP), or the
// bound workspaces for a workspace-bound Standard run. It is caller context;
// the owning services decide how the grant maps to rows.
func (e *Env) workspaceGrant() []int {
	if e.Source != SourceStandardAgent {
		return nil
	}
	return append([]int{}, e.AccessibleWorkspaceIDs...)
}

// timeScope is the trusted caller context for time reads.
func (e *Env) timeScope() services.TimeReaderScope {
	return services.TimeReaderScope{UserID: e.UserID, WorkspaceIDs: e.workspaceGrant()}
}

// hasCapability reports whether a Standard run configured the capability
// group. Reads and comment always apply, matching the mandatory preset. Other
// surfaces admit tools by scope, so their catalog already answers this.
func (e *Env) hasCapability(group CapabilityGroup) bool {
	if e.Source != SourceStandardAgent {
		return true
	}
	if group == CapabilityReadComment {
		return true
	}
	for _, configured := range e.CapabilityGroups {
		if configured == string(group) {
			return true
		}
	}
	return false
}

// allowsData reports whether the caller may read data owned by a capability
// group. Standard runs answer from their configured groups; other surfaces
// answer from the token scope set.
func (e *Env) allowsData(group CapabilityGroup, scope string) bool {
	if e.Source == SourceStandardAgent {
		return e.hasCapability(group)
	}
	return e.allowScope(scope)
}

// allowScope reports whether an MCP token carries the optional capability's
// scope. Cookie-authenticated chat is authorized by its catalog and the acting
// identity's permissions; Standard runs are answered by allowsData instead.
func (e *Env) allowScope(scope string) bool {
	return e.Source == SourceAIChat || (e.ScopeAllowed != nil && e.ScopeAllowed(scope))
}

// eventMetadata describes this adapter's writes as agent-actor provenance, so
// the durable event store and the item-history feed can both answer "an agent
// did this on the user's behalf, through which surface?". ActorRef carries the
// human the agent acts as — the identity every tool's permission check already
// used, so the audit trail attributes the change to the same principal.
//
// Source falls back to "agent" when an embedder left it unset: writing
// "application" would be a lie (this is not a direct UI click) and would make
// the history feed's source column non-empty but unmatchable.
func (e *Env) eventMetadata() itemevents.Metadata {
	source := e.Source
	if source == "" {
		source = "agent"
	}
	metadata := itemevents.Agent(fmt.Sprintf("user:%d", e.UserID), source)
	metadata.AgentRunID = e.RunID
	return metadata
}

// historyRunID is the agent run to attribute a history row to, or nil when this
// surface has no run to point at (MCP) — a row must not claim a turn that does
// not exist.
func (e *Env) historyRunID() *int {
	if e.RunID <= 0 {
		return nil
	}
	runID := e.RunID
	return &runID
}
