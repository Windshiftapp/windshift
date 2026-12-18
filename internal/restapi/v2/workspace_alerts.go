package v2

import (
	"errors"
	"net/http"

	"windshift/internal/logger"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
)

// registerWorkspaceAlertRoutes publishes alert rules that notify teams bound to
// a workspace on the v2 session surface. Managing them requires workspace
// administration and is done from the workspace settings. Every user can mute
// the alerting of workspaces that reach them from their profile.
func registerWorkspaceAlertRoutes(builder *routeBuilder, deps Deps) {
	builder.SessionRead("/workspaces/{workspace_id}/alert-rules", listWorkspaceAlertRules(deps))
	builder.SessionJSON(http.MethodPost, "/workspaces/{workspace_id}/alert-rules", http.StatusCreated, false, createWorkspaceAlertRule(deps))
	builder.SessionJSON(http.MethodPut, "/workspaces/{workspace_id}/alert-rules/{rule_id}", http.StatusOK, false, updateWorkspaceAlertRule(deps))
	builder.SessionCommand(http.MethodDelete, "/workspaces/{workspace_id}/alert-rules/{rule_id}", deleteWorkspaceAlertRule(deps))
	builder.SessionRead("/users/me/workspace-alerts", listMyWorkspaceAlerts(deps))
	builder.SessionJSON(http.MethodPut, "/users/me/workspace-alerts/{workspace_id}", http.StatusOK, false, setMyWorkspaceAlertMuted(deps))
}

type workspaceAlertMuteRequest struct {
	Muted bool `json:"muted"`
}

type workspaceAlertRuleRequest struct {
	TeamID    int    `json:"team_id"`
	EventType string `json:"event_type"`
	Scope     string `json:"scope,omitempty"`
}

func listWorkspaceAlertRules(deps Deps) readOperation[[]models.WorkspaceAlertRule] {
	return func(r *http.Request) ([]models.WorkspaceAlertRule, error) {
		service, workspaceID, err := requireWorkspaceAlertAdmin(r, deps)
		if err != nil {
			return nil, err
		}
		rules, err := service.List(r.Context(), workspaceID)
		if err != nil {
			return nil, internalError(err)
		}
		return rules, nil
	}
}

func createWorkspaceAlertRule(deps Deps) jsonOperation[workspaceAlertRuleRequest, *models.WorkspaceAlertRule] {
	return func(r *http.Request, request workspaceAlertRuleRequest) (*models.WorkspaceAlertRule, error) {
		service, workspaceID, err := requireWorkspaceAlertAdmin(r, deps)
		if err != nil {
			return nil, err
		}
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		rule, err := service.Create(r.Context(), user.ID, request.rule(workspaceID, 0))
		if err != nil {
			return nil, workspaceAlertError(err)
		}
		logger.Record(r, logger.ActionWorkspaceAlertRuleCreate, logger.ResourceWorkspaceAlertRule, &rule.ID, "", map[string]any{"workspace_id": workspaceID, "team_id": rule.TeamID, "event_type": rule.EventType, "scope": rule.Scope})
		return rule, nil
	}
}

func updateWorkspaceAlertRule(deps Deps) jsonOperation[workspaceAlertRuleRequest, *models.WorkspaceAlertRule] {
	return func(r *http.Request, request workspaceAlertRuleRequest) (*models.WorkspaceAlertRule, error) {
		service, workspaceID, err := requireWorkspaceAlertAdmin(r, deps)
		if err != nil {
			return nil, err
		}
		ruleID, err := pathID(r, "rule_id")
		if err != nil {
			return nil, err
		}
		rule, err := service.Update(r.Context(), request.rule(workspaceID, ruleID))
		if err != nil {
			return nil, workspaceAlertError(err)
		}
		logger.Record(r, logger.ActionWorkspaceAlertRuleUpdate, logger.ResourceWorkspaceAlertRule, &rule.ID, "", map[string]any{"workspace_id": workspaceID, "team_id": rule.TeamID, "event_type": rule.EventType, "scope": rule.Scope})
		return rule, nil
	}
}

func deleteWorkspaceAlertRule(deps Deps) commandOperation {
	return func(r *http.Request) error {
		service, workspaceID, err := requireWorkspaceAlertAdmin(r, deps)
		if err != nil {
			return err
		}
		ruleID, err := pathID(r, "rule_id")
		if err != nil {
			return err
		}
		if err := service.Delete(r.Context(), workspaceID, ruleID); err != nil {
			return workspaceAlertError(err)
		}
		logger.Record(r, logger.ActionWorkspaceAlertRuleDelete, logger.ResourceWorkspaceAlertRule, &ruleID, "", map[string]any{"workspace_id": workspaceID})
		return nil
	}
}

func listMyWorkspaceAlerts(deps Deps) readOperation[[]models.WorkspaceAlertSubscription] {
	return func(r *http.Request) ([]models.WorkspaceAlertSubscription, error) {
		if deps.WorkspaceAlerts == nil {
			return nil, newError(http.StatusNotFound, "not_found", "Workspace alerts are not available")
		}
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		subscriptions, err := deps.WorkspaceAlerts.ListSubscriptions(r.Context(), user.ID)
		if err != nil {
			return nil, internalError(err)
		}
		visible := []models.WorkspaceAlertSubscription{}
		for _, subscription := range subscriptions {
			ok, err := deps.Access.CanViewWorkspace(user.ID, subscription.WorkspaceID)
			if err != nil {
				return nil, internalError(err)
			}
			if ok {
				visible = append(visible, subscription)
			}
		}
		return visible, nil
	}
}

func setMyWorkspaceAlertMuted(deps Deps) jsonOperation[workspaceAlertMuteRequest, *models.WorkspaceAlertSubscription] {
	return func(r *http.Request, request workspaceAlertMuteRequest) (*models.WorkspaceAlertSubscription, error) {
		if deps.WorkspaceAlerts == nil {
			return nil, newError(http.StatusNotFound, "not_found", "Workspace alerts are not available")
		}
		user, workspaceID, err := principalAndWorkspace(r)
		if err != nil {
			return nil, err
		}
		if err := requireWorkspace(deps.Access.CanViewWorkspace, user.ID, workspaceID); err != nil {
			return nil, err
		}
		subscription, err := deps.WorkspaceAlerts.SetMuted(r.Context(), user.ID, workspaceID, request.Muted)
		if errors.Is(err, repository.ErrNotFound) {
			return nil, newError(http.StatusNotFound, "not_found", "Workspace has no alerting for this user")
		}
		if err != nil {
			return nil, internalError(err)
		}
		logger.Record(r, logger.ActionWorkspaceAlertMuteUpdate, logger.ResourceWorkspaceAlertMute, &workspaceID, "", map[string]any{"workspace_id": workspaceID, "muted": request.Muted})
		return subscription, nil
	}
}

func (request workspaceAlertRuleRequest) rule(workspaceID, ruleID int) models.WorkspaceAlertRule {
	return models.WorkspaceAlertRule{ID: ruleID, WorkspaceID: workspaceID, TeamID: request.TeamID, EventType: request.EventType, Scope: request.Scope}
}

func requireWorkspaceAlertAdmin(r *http.Request, deps Deps) (*services.WorkspaceAlertService, int, error) {
	if deps.WorkspaceAlerts == nil {
		return nil, 0, newError(http.StatusNotFound, "not_found", "Workspace alerts are not available")
	}
	user, workspaceID, err := principalAndWorkspace(r)
	if err != nil {
		return nil, 0, err
	}
	if err := requireWorkspace(deps.Access.CanAdminWorkspace, user.ID, workspaceID); err != nil {
		return nil, 0, err
	}
	return deps.WorkspaceAlerts, workspaceID, nil
}

func workspaceAlertError(err error) error {
	switch {
	case errors.Is(err, services.ErrWorkspaceAlertTeamNotBound),
		errors.Is(err, services.ErrWorkspaceAlertInvalidEvent),
		errors.Is(err, services.ErrWorkspaceAlertInvalidScope):
		return newError(http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, repository.ErrDuplicateEntry):
		return newError(http.StatusConflict, "conflict", "team already has an alert rule for this event")
	case errors.Is(err, repository.ErrNotFound):
		return newError(http.StatusNotFound, "not_found", "Alert rule was not found")
	default:
		return internalError(err)
	}
}
