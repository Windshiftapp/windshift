package v2

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"windshift/internal/logger"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
)

type incidentTriggerRequest struct {
	PolicyID *int   `json:"policy_id,omitempty"`
	Urgency  string `json:"urgency,omitempty"`
}

type incidentSnoozeRequest struct {
	Until string `json:"until"`
}

type escalationPolicyRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	RepeatCount int    `json:"repeat_count"`
	IsActive    *bool  `json:"is_active,omitempty"`
}

type escalationRulesRequest struct {
	Rules []models.EscalationRuleInput `json:"rules"`
}

type incidentItemResponse struct {
	*models.Incident
	CanRespond bool `json:"can_respond"`
}

type teamOnCallReader interface {
	GetTeamsForUser(int) ([]models.Team, error)
	IsTeamMember(int, int) (bool, error)
	IsTeamAdmin(int, int) (bool, error)
	GetResolvedMembers(int) ([]models.ResolvedTeamMember, error)
}

func registerIncidentRoutes(builder *routeBuilder, deps Deps) {
	builder.Read("/items/{item_id}/incident", AuthAuthenticated, []string{"items:read"}, getItemIncident(deps))
	builder.Read("/items/{item_id}/incidents", AuthAuthenticated, []string{"items:read"}, listItemIncidentHistory(deps))
	builder.JSON(http.MethodPost, "/items/{item_id}/incident", http.StatusCreated, false, AuthAuthenticated, []string{"items:write"}, triggerItemIncident(deps))
	builder.JSON(http.MethodPost, "/items/{item_id}/incident/acknowledge", http.StatusOK, false, AuthAuthenticated, []string{"items:write"}, incidentLifecycleAction(deps, "acknowledge"))
	builder.JSON(http.MethodPost, "/items/{item_id}/incident/unacknowledge", http.StatusOK, false, AuthAuthenticated, []string{"items:write"}, incidentLifecycleAction(deps, "unacknowledge"))
	builder.JSON(http.MethodPost, "/items/{item_id}/incident/resolve", http.StatusOK, false, AuthAuthenticated, []string{"items:write"}, incidentLifecycleAction(deps, "resolve"))
	builder.JSON(http.MethodPost, "/items/{item_id}/incident/snooze", http.StatusOK, false, AuthAuthenticated, []string{"items:write"}, snoozeItemIncident(deps))
	builder.Read("/incidents", AuthAuthenticated, []string{"items:read"}, listIncidents(deps))
	builder.JSON(http.MethodPost, "/incidents/intake", http.StatusCreated, false, AuthAuthenticated, []string{"items:write"}, intakeIncident(deps))
	builder.Read("/teams/{team_id}/on-call/escalation-policies", AuthAuthenticated, []string{"items:read"}, listEscalationPolicies(deps))
	builder.JSON(http.MethodPost, "/teams/{team_id}/on-call/escalation-policies", http.StatusCreated, false, AuthAuthenticated, []string{"items:write"}, createEscalationPolicy(deps))
	builder.Read("/on-call/escalation-policies/{policy_id}", AuthAuthenticated, []string{"items:read"}, getEscalationPolicy(deps))
	builder.JSON(http.MethodPut, "/on-call/escalation-policies/{policy_id}", http.StatusOK, false, AuthAuthenticated, []string{"items:write"}, updateEscalationPolicy(deps))
	builder.Command(http.MethodDelete, "/on-call/escalation-policies/{policy_id}", AuthAuthenticated, []string{"items:write"}, deleteEscalationPolicy(deps))
	builder.JSON(http.MethodPut, "/on-call/escalation-policies/{policy_id}/rules", http.StatusOK, false, AuthAuthenticated, []string{"items:write"}, setEscalationPolicyRules(deps))
	metadata := map[string]struct{ tag, summary, description string }{
		"GET /items/{item_id}/incident":                      {"Work items", "Get item incident", "Return the work item's current incident and responder access."},
		"GET /items/{item_id}/incidents":                     {"Work items", "List item incident history", "Return all incident rows recorded for a work item."},
		"POST /items/{item_id}/incident":                     {"Work items", "Declare item incident", "Trigger pager state for a work item using its team's policy."},
		"POST /items/{item_id}/incident/acknowledge":         {"Work items", "Acknowledge item incident", "Acknowledge the item's active incident and stop escalation."},
		"POST /items/{item_id}/incident/unacknowledge":       {"Work items", "Unacknowledge item incident", "Return the item's incident to triggered and re-arm escalation."},
		"POST /items/{item_id}/incident/resolve":             {"Work items", "Resolve item incident", "Resolve the item's active incident and release its incident pointer."},
		"POST /items/{item_id}/incident/snooze":              {"Work items", "Snooze item incident", "Pause paging for the item's incident until the supplied timestamp."},
		"GET /incidents":                                     {"Work items", "List incidents", "List active or historical incidents visible to the caller's teams."},
		"POST /incidents/intake":                             {"Work items", "Intake incident", "Trigger an incident from automation or webhook intake with optional deduplication."},
		"GET /teams/{team_id}/on-call/escalation-policies":   {"People", "List team escalation policies", "List on-call escalation policies for a team."},
		"POST /teams/{team_id}/on-call/escalation-policies":  {"People", "Create team escalation policy", "Create an on-call escalation policy for a team."},
		"GET /on-call/escalation-policies/{policy_id}":       {"People", "Get escalation policy", "Return an escalation policy with its rules."},
		"PUT /on-call/escalation-policies/{policy_id}":       {"People", "Update escalation policy", "Update escalation policy metadata and active state."},
		"DELETE /on-call/escalation-policies/{policy_id}":    {"People", "Delete escalation policy", "Delete an escalation policy that has no active incidents."},
		"PUT /on-call/escalation-policies/{policy_id}/rules": {"People", "Set escalation policy rules", "Replace the ordered escalation chain for a policy."},
	}
	for i := range builder.routes {
		r := &builder.routes[i].Route
		if m, ok := metadata[r.Method+" "+r.Path]; ok {
			r.Tag, r.Summary, r.Description = m.tag, m.summary, m.description
		}
	}
}

func getItemIncident(deps Deps) readOperation[incidentItemResponse] {
	return func(r *http.Request) (incidentItemResponse, error) {
		user, err := principal(r)
		if err != nil {
			return incidentItemResponse{}, err
		}
		inc, err := requireItemIncident(r, deps)
		if err != nil {
			return incidentItemResponse{}, err
		}
		canRespond := incidentCanRespond(deps, user.ID, inc)
		if !canRespond {
			if err := requireWorkspace(deps.Access.CanViewWorkspace, user.ID, inc.WorkspaceID); err != nil {
				return incidentItemResponse{}, newError(http.StatusForbidden, "insufficient_permission", "Item incident is not visible")
			}
		}
		inc.CanRespond = canRespond
		return incidentItemResponse{Incident: inc, CanRespond: canRespond}, nil
	}
}

func listItemIncidentHistory(deps Deps) readOperation[[]models.Incident] {
	return func(r *http.Request) ([]models.Incident, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		itemID, err := pathID(r, "item_id")
		if err != nil {
			return nil, err
		}
		item, err := deps.Items.FindByID(itemID)
		if err != nil {
			return nil, readError(err, "Item was not found")
		}
		visible, err := deps.Access.CanViewWorkspace(user.ID, item.WorkspaceID)
		if err != nil {
			return nil, internalError(err)
		}
		incidents, err := deps.OnCall.ListItemIncidentHistory(itemID)
		if err != nil {
			return nil, internalError(err)
		}
		if !visible {
			visibleIncidents := make([]models.Incident, 0, len(incidents))
			for _, incident := range incidents {
				if incident.TeamID != nil && userCanAccessTeam(deps, user.ID, *incident.TeamID) {
					visibleIncidents = append(visibleIncidents, incident)
				}
			}
			if len(visibleIncidents) == 0 {
				emptyItemTeamVisible := len(incidents) == 0 && item.TeamID != nil && userCanAccessTeam(deps, user.ID, *item.TeamID)
				if !emptyItemTeamVisible {
					return nil, newError(http.StatusForbidden, "insufficient_permission", "Incident history is not visible")
				}
			}
			incidents = visibleIncidents
		}
		for i := range incidents {
			incidents[i].CanRespond = incidentCanRespond(deps, user.ID, &incidents[i])
		}
		return incidents, nil
	}
}

func triggerItemIncident(deps Deps) jsonOperation[incidentTriggerRequest, incidentItemResponse] {
	return func(r *http.Request, input incidentTriggerRequest) (incidentItemResponse, error) {
		user, err := principal(r)
		if err != nil {
			return incidentItemResponse{}, err
		}
		item, err := requireItem(r, deps, deps.Access.CanEditWorkspace)
		if err != nil {
			return incidentItemResponse{}, err
		}
		inc, err := deps.Incidents.TriggerWithDedup(item.ID, input.PolicyID, input.Urgency, "manual", nil, user.ID)
		if err != nil {
			return incidentItemResponse{}, incidentError(err)
		}
		logger.Record(r, logger.ActionIncidentTrigger, logger.ResourceIncident, &inc.ID, inc.ItemKey, map[string]any{"item_id": item.ID, "team_id": inc.TeamID, "policy_id": inc.EscalationPolicyID})
		canRespond := incidentCanRespond(deps, user.ID, inc)
		inc.CanRespond = canRespond
		return incidentItemResponse{Incident: inc, CanRespond: canRespond}, nil
	}
}

func incidentLifecycleAction(deps Deps, action string) jsonOperation[struct{}, incidentItemResponse] {
	return func(r *http.Request, _ struct{}) (incidentItemResponse, error) {
		user, err := principal(r)
		if err != nil {
			return incidentItemResponse{}, err
		}
		inc, err := requireItemIncident(r, deps)
		if err != nil {
			return incidentItemResponse{}, err
		}
		if !incidentCanRespond(deps, user.ID, inc) {
			return incidentItemResponse{}, newError(http.StatusForbidden, "insufficient_permission", "You are not on call for this incident")
		}
		switch action {
		case "acknowledge":
			err = deps.Incidents.Acknowledge(inc.ID, user.ID)
		case "unacknowledge":
			err = deps.Incidents.Unacknowledge(inc.ID, user.ID)
		case "resolve":
			err = deps.Incidents.Resolve(inc.ID, user.ID)
		}
		if err != nil {
			return incidentItemResponse{}, incidentError(err)
		}
		updated, err := deps.OnCall.GetIncidentByID(inc.ID)
		if err != nil {
			return incidentItemResponse{}, internalError(err)
		}
		canRespond := incidentCanRespond(deps, user.ID, updated)
		updated.CanRespond = canRespond
		auditAction := map[string]string{
			"acknowledge":   logger.ActionIncidentAcknowledge,
			"unacknowledge": logger.ActionIncidentUnacknowledge,
			"resolve":       logger.ActionIncidentResolve,
		}[action]
		logger.Record(r, auditAction, logger.ResourceIncident, &inc.ID, updated.ItemKey, map[string]any{"item_id": inc.ItemID, "status": updated.Status})
		return incidentItemResponse{Incident: updated, CanRespond: canRespond}, nil
	}
}

func snoozeItemIncident(deps Deps) jsonOperation[incidentSnoozeRequest, incidentItemResponse] {
	return func(r *http.Request, input incidentSnoozeRequest) (incidentItemResponse, error) {
		user, err := principal(r)
		if err != nil {
			return incidentItemResponse{}, err
		}
		inc, err := requireItemIncident(r, deps)
		if err != nil {
			return incidentItemResponse{}, err
		}
		if !incidentCanRespond(deps, user.ID, inc) {
			return incidentItemResponse{}, newError(http.StatusForbidden, "insufficient_permission", "You are not on call for this incident")
		}
		until, err := time.Parse(time.RFC3339, input.Until)
		if err != nil {
			return incidentItemResponse{}, newError(http.StatusBadRequest, "invalid_request", "until must be a valid RFC3339 timestamp")
		}
		if err := deps.Incidents.Snooze(inc.ID, until); err != nil {
			return incidentItemResponse{}, incidentError(err)
		}
		updated, err := deps.OnCall.GetIncidentByID(inc.ID)
		if err != nil {
			return incidentItemResponse{}, internalError(err)
		}
		canRespond := incidentCanRespond(deps, user.ID, updated)
		updated.CanRespond = canRespond
		logger.Record(r, logger.ActionIncidentSnooze, logger.ResourceIncident, &inc.ID, updated.ItemKey, map[string]any{"item_id": inc.ItemID, "until": until})
		return incidentItemResponse{Incident: updated, CanRespond: canRespond}, nil
	}
}

func listIncidents(deps Deps) readOperation[[]models.Incident] {
	return func(r *http.Request) ([]models.Incident, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		var policyID *int
		if raw := strings.TrimSpace(r.URL.Query().Get("policy_id")); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 {
				return nil, newError(http.StatusBadRequest, "invalid_request", "policy_id must be a positive integer")
			}
			policyID = &parsed
		}
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		filterStatus := status
		activeOnly := true
		switch status {
		case "", "active", "open":
			filterStatus = ""
		case "all":
			filterStatus = ""
			activeOnly = false
		case "resolved", "triggered", "acknowledged":
			activeOnly = false
		default:
			return nil, newError(http.StatusBadRequest, "invalid_request", "status must be active, all, triggered, acknowledged, or resolved")
		}
		allTeams := false
		if deps.GlobalPermission != nil {
			if has, err := deps.GlobalPermission.HasGlobalPermission(user.ID, models.PermissionTeamsManage); err == nil {
				allTeams = has
			}
		}
		var teamIDs []int
		if !allTeams {
			reader, ok := deps.Teams.(teamOnCallReader)
			if !ok {
				return []models.Incident{}, nil
			}
			teams, err := reader.GetTeamsForUser(user.ID)
			if err != nil {
				return nil, internalError(err)
			}
			for _, team := range teams {
				teamIDs = append(teamIDs, team.ID)
			}
		}
		incidents, err := deps.OnCall.ListIncidents(repository.IncidentFilter{
			PolicyID: policyID, Status: filterStatus, ActiveOnly: activeOnly, TeamIDs: teamIDs, AllTeams: allTeams,
		})
		if err != nil {
			return nil, internalError(err)
		}
		for i := range incidents {
			incidents[i].CanRespond = incidentCanRespond(deps, user.ID, &incidents[i])
		}
		return incidents, nil
	}
}

func intakeIncident(deps Deps) jsonOperation[models.IncidentIntakeRequest, incidentItemResponse] {
	return func(r *http.Request, input models.IncidentIntakeRequest) (incidentItemResponse, error) {
		user, err := principal(r)
		if err != nil {
			return incidentItemResponse{}, err
		}
		if input.ItemID < 1 {
			return incidentItemResponse{}, newError(http.StatusBadRequest, "invalid_request", "item_id is required")
		}
		item, err := requireItemID(r, deps, input.ItemID, deps.Access.CanEditWorkspace)
		if err != nil {
			return incidentItemResponse{}, err
		}
		source := strings.TrimSpace(input.Source)
		if source == "" {
			source = "automation"
		}
		if source != "automation" && source != "webhook" && source != "item" {
			return incidentItemResponse{}, newError(http.StatusBadRequest, "invalid_request", "source must be automation, webhook, or item")
		}
		var dedupKey *string
		if key := strings.TrimSpace(input.DedupKey); key != "" {
			if len(key) > 255 {
				return incidentItemResponse{}, newError(http.StatusBadRequest, "invalid_request", "dedup_key must be at most 255 characters")
			}
			dedupKey = &key
		}
		inc, err := deps.Incidents.TriggerWithDedup(item.ID, input.PolicyID, input.Urgency, source, dedupKey, user.ID)
		if err != nil {
			return incidentItemResponse{}, incidentError(err)
		}
		logger.Record(r, logger.ActionIncidentTrigger, logger.ResourceIncident, &inc.ID, inc.ItemKey, map[string]any{"item_id": item.ID, "source": source, "dedup_key": input.DedupKey})
		canRespond := incidentCanRespond(deps, user.ID, inc)
		inc.CanRespond = canRespond
		return incidentItemResponse{Incident: inc, CanRespond: canRespond}, nil
	}
}

func listEscalationPolicies(deps Deps) readOperation[[]models.OnCallEscalationPolicy] {
	return func(r *http.Request) ([]models.OnCallEscalationPolicy, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		teamID, err := pathID(r, "team_id")
		if err != nil {
			return nil, err
		}
		if !userCanAccessTeam(deps, user.ID, teamID) {
			return nil, newError(http.StatusForbidden, "insufficient_permission", "Team on-call access is required")
		}
		policies, err := deps.OnCall.ListPoliciesForTeam(teamID)
		if err != nil {
			return nil, internalError(err)
		}
		if policies == nil {
			policies = []models.OnCallEscalationPolicy{}
		}
		return policies, nil
	}
}

func requirePolicy(r *http.Request, deps Deps) (*models.OnCallEscalationPolicy, error) {
	id, err := pathID(r, "policy_id")
	if err != nil {
		return nil, err
	}
	policy, err := deps.OnCall.GetPolicyByID(id)
	if err != nil {
		return nil, readError(err, "Policy was not found")
	}
	user, err := principal(r)
	if err != nil {
		return nil, err
	}
	if !userCanManageTeam(deps, user.ID, policy.TeamID) {
		return nil, newError(http.StatusForbidden, "insufficient_permission", "Team administration permission is required")
	}
	return policy, nil
}

func getEscalationPolicy(deps Deps) readOperation[*models.OnCallEscalationPolicy] {
	return func(r *http.Request) (*models.OnCallEscalationPolicy, error) {
		id, err := pathID(r, "policy_id")
		if err != nil {
			return nil, err
		}
		policy, err := deps.OnCall.GetPolicyByID(id)
		if err != nil {
			return nil, readError(err, "Policy was not found")
		}
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		if !userCanAccessTeam(deps, user.ID, policy.TeamID) {
			return nil, newError(http.StatusForbidden, "insufficient_permission", "Team on-call access is required")
		}
		return policy, nil
	}
}

func createEscalationPolicy(deps Deps) jsonOperation[escalationPolicyRequest, *models.OnCallEscalationPolicy] {
	return func(r *http.Request, input escalationPolicyRequest) (*models.OnCallEscalationPolicy, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		teamID, err := pathID(r, "team_id")
		if err != nil {
			return nil, err
		}
		if !userCanManageTeam(deps, user.ID, teamID) {
			return nil, newError(http.StatusForbidden, "insufficient_permission", "Team administration permission is required")
		}
		if strings.TrimSpace(input.Name) == "" {
			return nil, newError(http.StatusBadRequest, "invalid_request", "name is required")
		}
		if input.RepeatCount == 0 {
			input.RepeatCount = 1
		}
		if input.RepeatCount < 1 || input.RepeatCount > 100 {
			return nil, newError(http.StatusBadRequest, "invalid_request", "repeat_count must be between 1 and 100")
		}
		isActive := true
		if input.IsActive != nil {
			isActive = *input.IsActive
		}
		id, err := deps.OnCall.CreatePolicy(teamID, input.Name, input.Description, input.RepeatCount, isActive, user.ID)
		if err != nil {
			return nil, policyWriteError(err)
		}
		logger.Record(r, logger.ActionOnCallPolicyCreate, logger.ResourceOnCallPolicy, &id, input.Name, map[string]any{"team_id": teamID})
		policy, err := deps.OnCall.GetPolicyByID(id)
		if err != nil {
			return nil, internalError(err)
		}
		return policy, nil
	}
}

func updateEscalationPolicy(deps Deps) jsonOperation[escalationPolicyRequest, *models.OnCallEscalationPolicy] {
	return func(r *http.Request, input escalationPolicyRequest) (*models.OnCallEscalationPolicy, error) {
		policy, err := requirePolicy(r, deps)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(input.Name) == "" {
			return nil, newError(http.StatusBadRequest, "invalid_request", "name is required")
		}
		if input.RepeatCount == 0 {
			input.RepeatCount = policy.RepeatCount
		}
		if input.RepeatCount < 1 || input.RepeatCount > 100 {
			return nil, newError(http.StatusBadRequest, "invalid_request", "repeat_count must be between 1 and 100")
		}
		isActive := policy.IsActive
		if input.IsActive != nil {
			isActive = *input.IsActive
		}
		if policy.IsActive && !isActive {
			if open, err := deps.OnCall.CountOpenIncidentsForPolicy(policy.ID); err != nil {
				return nil, internalError(err)
			} else if open > 0 {
				return nil, newError(http.StatusConflict, "conflict", "policy has active incidents; resolve them before deactivating")
			}
		}
		if err := deps.OnCall.UpdatePolicy(policy.ID, input.Name, input.Description, input.RepeatCount, isActive); err != nil {
			return nil, policyWriteError(err)
		}
		logger.Record(r, logger.ActionOnCallPolicyUpdate, logger.ResourceOnCallPolicy, &policy.ID, input.Name, map[string]any{"team_id": policy.TeamID})
		updated, err := deps.OnCall.GetPolicyByID(policy.ID)
		if err != nil {
			return nil, internalError(err)
		}
		return updated, nil
	}
}

func deleteEscalationPolicy(deps Deps) commandOperation {
	return func(r *http.Request) error {
		policy, err := requirePolicy(r, deps)
		if err != nil {
			return err
		}
		if open, err := deps.OnCall.CountOpenIncidentsForPolicy(policy.ID); err != nil {
			return internalError(err)
		} else if open > 0 {
			return newError(http.StatusConflict, "conflict", "policy has active incidents; resolve them before deleting")
		}
		if err := deps.OnCall.DeletePolicy(policy.ID); err != nil {
			return internalError(err)
		}
		logger.Record(r, logger.ActionOnCallPolicyDelete, logger.ResourceOnCallPolicy, &policy.ID, policy.Name, map[string]any{"team_id": policy.TeamID})
		return nil
	}
}

func setEscalationPolicyRules(deps Deps) jsonOperation[escalationRulesRequest, map[string]string] {
	return func(r *http.Request, input escalationRulesRequest) (map[string]string, error) {
		policy, err := requirePolicy(r, deps)
		if err != nil {
			return nil, err
		}
		if err := validateEscalationRuleInputs(input.Rules); err != nil {
			return nil, newError(http.StatusBadRequest, "invalid_request", err.Error())
		}
		if err := validateEscalationRuleTargets(deps, policy, input.Rules); err != nil {
			return nil, newError(http.StatusBadRequest, "invalid_request", err.Error())
		}
		if open, err := deps.OnCall.CountOpenIncidentsForPolicy(policy.ID); err != nil {
			return nil, internalError(err)
		} else if open > 0 {
			return nil, newError(http.StatusConflict, "conflict", "policy has active incidents; resolve them before changing its rules")
		}
		if err := deps.OnCall.SetEscalationRules(policy.ID, input.Rules); err != nil {
			return nil, internalError(err)
		}
		logger.Record(r, logger.ActionOnCallPolicySetRules, logger.ResourceOnCallPolicy, &policy.ID, policy.Name, map[string]any{"team_id": policy.TeamID, "rule_count": len(input.Rules)})
		return map[string]string{"status": "ok"}, nil
	}
}

func requireItemIncident(r *http.Request, deps Deps) (*models.Incident, error) {
	itemID, err := pathID(r, "item_id")
	if err != nil {
		return nil, err
	}
	inc, err := deps.OnCall.GetIncidentForItem(itemID)
	if err != nil {
		return nil, readError(err, "Incident was not found")
	}
	return inc, nil
}

func incidentCanRespond(deps Deps, userID int, inc *models.Incident) bool {
	if inc == nil || inc.TeamID == nil || inc.Status == "resolved" {
		return false
	}
	return userCanAccessTeam(deps, userID, *inc.TeamID)
}

func userCanAccessTeam(deps Deps, userID, teamID int) bool {
	if deps.GlobalPermission != nil {
		if has, err := deps.GlobalPermission.HasGlobalPermission(userID, models.PermissionTeamsManage); err == nil && has {
			return true
		}
	}
	reader, ok := deps.Teams.(teamOnCallReader)
	if !ok {
		return false
	}
	if admin, err := reader.IsTeamAdmin(teamID, userID); err == nil && admin {
		return true
	}
	member, err := reader.IsTeamMember(teamID, userID)
	return err == nil && member
}

func userCanManageTeam(deps Deps, userID, teamID int) bool {
	if deps.GlobalPermission != nil {
		if has, err := deps.GlobalPermission.HasGlobalPermission(userID, models.PermissionTeamsManage); err == nil && has {
			return true
		}
	}
	reader, ok := deps.Teams.(teamOnCallReader)
	if !ok {
		return false
	}
	admin, err := reader.IsTeamAdmin(teamID, userID)
	return err == nil && admin
}

func incidentError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repository.ErrNotFound):
		return newError(http.StatusNotFound, "not_found", "Incident was not found")
	case errors.Is(err, repository.ErrDuplicateEntry):
		return newError(http.StatusConflict, "conflict", "item already has an open incident")
	case errors.Is(err, services.ErrIncidentItemTeamRequired),
		errors.Is(err, services.ErrIncidentPolicyUnknown),
		errors.Is(err, services.ErrIncidentPolicyInactive),
		errors.Is(err, services.ErrIncidentSnoozePast):
		return newError(http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, services.ErrIncidentAlreadyOpen),
		errors.Is(err, services.ErrIncidentResolved),
		errors.Is(err, services.ErrIncidentNotAcknowledged),
		errors.Is(err, services.ErrIncidentConflict):
		return newError(http.StatusConflict, "conflict", err.Error())
	default:
		return internalError(err)
	}
}

func policyWriteError(err error) error {
	if errors.Is(err, repository.ErrDuplicateEntry) {
		return newError(http.StatusConflict, "conflict", "team already has an active escalation policy")
	}
	return internalError(err)
}

func validateEscalationRuleInputs(rules []models.EscalationRuleInput) error {
	if len(rules) > 50 {
		return errors.New("a policy may have at most 50 escalation rules")
	}
	seen := make(map[int]bool, len(rules))
	for i, rule := range rules {
		if rule.StepOrder < 0 || seen[rule.StepOrder] {
			return errors.New("step_order must be a unique non-negative integer")
		}
		seen[rule.StepOrder] = true
		if rule.EscalationDelayMinutes < 0 || rule.EscalationDelayMinutes > 525600 {
			return errors.New("escalation_delay_minutes is out of range")
		}
		if len(rule.NotificationRules) > 20 {
			return errors.New("at most 20 notification rules are allowed per step")
		}
		for _, nr := range rule.NotificationRules {
			switch nr.NotificationType {
			case "in_app", "email", "webhook":
			default:
				return errors.New("notification_type must be in_app, email, or webhook")
			}
			if nr.DelayMinutes < 0 || nr.DelayMinutes > 525600 {
				return errors.New("notification delay_minutes is out of range")
			}
			if nr.RepeatCount < 0 || nr.RepeatCount > 100 {
				return errors.New("notification repeat_count must be between 0 and 100")
			}
			if nr.RepeatIntervalMinutes != nil && (*nr.RepeatIntervalMinutes < 0 || *nr.RepeatIntervalMinutes > 525600) {
				return errors.New("notification repeat_interval_minutes is out of range")
			}
			if nr.RepeatCount > 1 && (nr.RepeatIntervalMinutes == nil || *nr.RepeatIntervalMinutes == 0) {
				return errors.New("repeat_interval_minutes is required when repeat_count > 1")
			}
		}
		_ = i
	}
	return nil
}

func validateEscalationRuleTargets(deps Deps, policy *models.OnCallEscalationPolicy, rules []models.EscalationRuleInput) error {
	reader, ok := deps.Teams.(teamOnCallReader)
	for i, rule := range rules {
		switch rule.TargetType {
		case "team":
			if rule.TargetID != policy.TeamID {
				return errors.New("target team must be the policy's team")
			}
		case "on_call_schedule":
			schedule, err := deps.OnCall.GetScheduleByID(rule.TargetID)
			if err != nil {
				return errors.New("on-call schedule was not found")
			}
			if schedule.TeamID != policy.TeamID {
				return errors.New("on-call schedule belongs to another team")
			}
		case "user":
			if !ok {
				return errors.New("team membership is unavailable")
			}
			member, err := reader.IsTeamMember(policy.TeamID, rule.TargetID)
			if err != nil {
				return err
			}
			if !member {
				admin, err := reader.IsTeamAdmin(policy.TeamID, rule.TargetID)
				if err != nil {
					return err
				}
				if !admin {
					return errors.New("target user is not a member of the policy's team")
				}
			}
		default:
			return errors.New("target_type must be user, team, or on_call_schedule")
		}
		_ = i
	}
	return nil
}
