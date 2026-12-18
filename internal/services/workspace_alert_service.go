package services

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
)

var (
	ErrWorkspaceAlertTeamNotBound = errors.New("team is not bound to this workspace")
	ErrWorkspaceAlertInvalidEvent = errors.New("event type does not support workspace alerts")
	ErrWorkspaceAlertInvalidScope = errors.New("scope must be all or unassigned")
)

var workspaceAlertEvents = []string{
	models.EventItemCreated, models.EventItemUpdated, models.EventCommentCreated,
	models.EventStatusChanged, models.EventSLAWarning, models.EventSLABreached,
}

// WorkspaceAlertService manages alert rules that notify teams bound to a
// workspace and resolves their recipients for notification events.
type WorkspaceAlertService struct {
	repo  *repository.WorkspaceAlertRepository
	sla   *repository.SLARepository
	teams *TeamService
}

// NewWorkspaceAlertService constructs the alert service.
func NewWorkspaceAlertService(db database.Database) *WorkspaceAlertService {
	return &WorkspaceAlertService{
		repo:  repository.NewWorkspaceAlertRepository(db),
		sla:   repository.NewSLARepository(db),
		teams: NewTeamService(db, repository.NewTeamRepository(db), repository.NewLeaveRepository(db)),
	}
}

// List returns every alert rule of a workspace.
func (s *WorkspaceAlertService) List(ctx context.Context, workspaceID int) ([]models.WorkspaceAlertRule, error) {
	return s.repo.List(ctx, workspaceID)
}

// Create validates and stores a new alert rule.
func (s *WorkspaceAlertService) Create(ctx context.Context, actorID int, rule models.WorkspaceAlertRule) (*models.WorkspaceAlertRule, error) {
	if err := s.validate(ctx, &rule); err != nil {
		return nil, err
	}
	rule.CreatedBy = &actorID
	id, err := s.repo.Create(ctx, &rule)
	if err != nil {
		return nil, err
	}
	return s.repo.Get(ctx, rule.WorkspaceID, id)
}

// Update validates and replaces the team, event type and scope of a rule.
func (s *WorkspaceAlertService) Update(ctx context.Context, rule models.WorkspaceAlertRule) (*models.WorkspaceAlertRule, error) {
	if err := s.validate(ctx, &rule); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, &rule); err != nil {
		return nil, err
	}
	return s.repo.Get(ctx, rule.WorkspaceID, rule.ID)
}

// Delete removes an alert rule scoped to its workspace.
func (s *WorkspaceAlertService) Delete(ctx context.Context, workspaceID, ruleID int) error {
	return s.repo.Delete(ctx, workspaceID, ruleID)
}

func (s *WorkspaceAlertService) validate(ctx context.Context, rule *models.WorkspaceAlertRule) error {
	if !slices.Contains(workspaceAlertEvents, rule.EventType) {
		return ErrWorkspaceAlertInvalidEvent
	}
	if rule.Scope == "" {
		rule.Scope = models.WorkspaceAlertScopeAll
	}
	if rule.Scope != models.WorkspaceAlertScopeAll && rule.Scope != models.WorkspaceAlertScopeUnassigned {
		return ErrWorkspaceAlertInvalidScope
	}
	bindings, err := s.sla.ListTeamWorkspaceBindings(ctx, rule.WorkspaceID)
	if err != nil {
		return err
	}
	for _, binding := range bindings {
		if binding.TeamID == rule.TeamID {
			return nil
		}
	}
	return ErrWorkspaceAlertTeamNotBound
}

// recipients returns the members of every bound team whose rule matches the
// event, except users who muted the workspace. Permissions are checked by the
// caller. Teams without eligible members contribute nobody.
func (s *WorkspaceAlertService) recipients(ctx context.Context, event *NotificationEvent) ([]int, error) {
	if s == nil {
		return nil, nil
	}
	rules, err := s.repo.ListBoundForEvent(ctx, event.WorkspaceID, event.EventType)
	if err != nil {
		return nil, err
	}
	assigned := event.AssigneeID != nil && *event.AssigneeID > 0
	var userIDs []int
	for _, rule := range rules {
		if assigned && rule.Scope == models.WorkspaceAlertScopeUnassigned {
			continue
		}
		members, err := s.teams.GetResolvedMembersForAssignment(rule.TeamID, true, false)
		if err != nil {
			slog.Warn("skipping workspace alert team", slog.String("component", "notifications"), slog.Int("rule_id", rule.ID), slog.Int("team_id", rule.TeamID), slog.Any("error", err))
			continue
		}
		userIDs = append(userIDs, members...)
	}
	if len(userIDs) == 0 {
		return nil, nil
	}
	muted, err := s.repo.MutedUsers(ctx, event.WorkspaceID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(userIDs, func(userID int) bool { return muted[userID] }), nil
}

// ListSubscriptions returns the workspaces whose alert rules reach the user.
func (s *WorkspaceAlertService) ListSubscriptions(ctx context.Context, userID int) ([]models.WorkspaceAlertSubscription, error) {
	return s.repo.ListSubscriptions(ctx, userID)
}

// SetMuted mutes or unmutes workspace alerting for the user. Only workspaces
// whose alert rules reach the user can be changed.
func (s *WorkspaceAlertService) SetMuted(ctx context.Context, userID, workspaceID int, muted bool) (*models.WorkspaceAlertSubscription, error) {
	subscriptions, err := s.repo.ListSubscriptions(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range subscriptions {
		if subscriptions[i].WorkspaceID != workspaceID {
			continue
		}
		if err := s.repo.SetMuted(ctx, userID, workspaceID, muted); err != nil {
			return nil, err
		}
		subscriptions[i].Muted = muted
		return &subscriptions[i], nil
	}
	return nil, repository.ErrNotFound
}
