package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
)

// IncidentService owns the paged-incident lifecycle attached to work items.
// An incident is pager state on an item, not a separate work entity.
type IncidentService struct {
	db            database.Database
	incidents     *repository.OnCallRepository
	items         *repository.ItemRepository
	onCall        *OnCallService
	teams         *repository.TeamRepository
	teamService   *TeamService
	notifications *NotificationService
	webhooks      WebhookDispatcher
	emailSender   IncidentEmailSender
}

// IncidentEmailSender sends immediate paging email without waiting for the
// notification digest. The SMTP sender in server bootstrap implements it.
type IncidentEmailSender interface {
	SendBatchedNotificationsContext(ctx context.Context, userEmail, userName, locale, timezone string, notifications []models.Notification) error
	IsSMTPConfigured() bool
}

// SetEmailSender wires immediate email delivery for notification_type=email.
func (s *IncidentService) SetEmailSender(sender IncidentEmailSender) {
	s.emailSender = sender
}

// SetWebhookDispatcher wires the workspace webhook dispatcher used by
// escalation steps configured with the webhook notification type.
func (s *IncidentService) SetWebhookDispatcher(dispatcher WebhookDispatcher) {
	s.webhooks = dispatcher
}

var (
	incidentLifecycleMu      sync.RWMutex
	incidentLifecycleDefault WebhookDispatcher
)

// SetIncidentLifecycleDispatcher installs the process-wide fallback used when
// no IncidentService is in hand, such as auto-resolving an incident from a
// workflow transition.
func SetIncidentLifecycleDispatcher(dispatcher WebhookDispatcher) {
	incidentLifecycleMu.Lock()
	incidentLifecycleDefault = dispatcher
	incidentLifecycleMu.Unlock()
}

func incidentLifecycleDispatcher(local WebhookDispatcher) WebhookDispatcher {
	if local != nil {
		return local
	}
	incidentLifecycleMu.RLock()
	defer incidentLifecycleMu.RUnlock()
	return incidentLifecycleDefault
}

// NewIncidentService wires the incident lifecycle to the on-call repository.
// The escalation dependencies (onCall, teams, notifications) may be nil in
// unit tests that only exercise the state machine; escalation is then skipped.
func NewIncidentService(
	db database.Database,
	incidents *repository.OnCallRepository,
	items *repository.ItemRepository,
	onCall *OnCallService,
	teams *repository.TeamRepository,
	notifications *NotificationService,
) *IncidentService {
	svc := &IncidentService{
		db:            db,
		incidents:     incidents,
		items:         items,
		onCall:        onCall,
		teams:         teams,
		notifications: notifications,
	}
	if db != nil && teams != nil {
		svc.teamService = NewTeamService(db, teams, repository.NewLeaveRepository(db))
	}
	return svc
}

var (
	// ErrIncidentItemTeamRequired is returned when an item has no assigned team.
	ErrIncidentItemTeamRequired = errors.New("item must have an assigned team to declare an incident")
	// ErrIncidentPolicyUnknown is returned when no usable escalation policy exists.
	ErrIncidentPolicyUnknown = errors.New("no escalation policy is available for the item's team")
	// ErrIncidentAlreadyOpen is returned when the item already has an open incident.
	ErrIncidentAlreadyOpen = errors.New("item already has an open incident")
	// ErrIncidentResolved is returned when mutating a resolved incident.
	ErrIncidentResolved = errors.New("incident is resolved")
	// ErrIncidentNotAcknowledged is returned when unacknowledging an incident
	// that is not in the acknowledged state.
	ErrIncidentNotAcknowledged = errors.New("incident is not acknowledged")
	// ErrIncidentConflict is returned when a concurrent transition made the
	// requested lifecycle change unsafe to apply.
	ErrIncidentConflict = errors.New("incident changed state concurrently")
	// ErrIncidentPolicyInactive is returned when an explicit policy is inactive.
	ErrIncidentPolicyInactive = errors.New("escalation policy is not active")
	// ErrIncidentSnoozePast is returned when a snooze timestamp is not in the future.
	ErrIncidentSnoozePast = errors.New("snooze time must be in the future")
)

// Trigger creates a triggered incident for the item and points the item at it.
// policyID overrides the item team's active escalation policy when supplied.
func (s *IncidentService) Trigger(itemID int, policyID *int, urgency, source string) (*models.Incident, error) {
	return s.TriggerWithDedup(itemID, policyID, urgency, source, nil)
}

// TriggerWithDedup creates an incident once per dedupKey. Repeat deliveries
// return the original incident so webhook retries and automation replays are
// idempotent.
func (s *IncidentService) TriggerWithDedup(itemID int, policyID *int, urgency, source string, dedupKey *string, actorIDs ...int) (*models.Incident, error) {
	actorID := 0
	if len(actorIDs) > 0 {
		actorID = actorIDs[0]
	}
	item, err := s.items.FindByIDWithDetails(itemID)
	if err != nil {
		return nil, err
	}
	if dedupKey != nil && *dedupKey != "" {
		existing, err := s.incidents.GetIncidentByDedupKey(itemID, *dedupKey)
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, repository.ErrNotFound) {
			return nil, err
		}
	}

	policy, err := s.resolvePolicy(item, policyID)
	if err != nil {
		return nil, err
	}

	existing, err := s.incidents.GetIncidentForItem(itemID)
	switch {
	case err == nil && existing.Status != "resolved":
		return nil, ErrIncidentAlreadyOpen
	case err != nil && !errors.Is(err, repository.ErrNotFound):
		return nil, err
	}

	if urgency == "" {
		urgency = "high"
	}
	if source == "" {
		source = "manual"
	}

	incidentID, err := s.incidents.CreateIncident(itemID, item.TeamID, &policy.ID, urgency, source, dedupKey)
	if err != nil {
		if errors.Is(err, repository.ErrDuplicateEntry) {
			if dedupKey != nil && *dedupKey != "" {
				if prior, lookupErr := s.incidents.GetIncidentByDedupKey(itemID, *dedupKey); lookupErr == nil {
					return prior, nil
				}
			}
			if open, lookupErr := s.incidents.GetIncidentForItem(itemID); lookupErr == nil && open.Status != "resolved" {
				return nil, ErrIncidentAlreadyOpen
			}
		}
		return nil, err
	}

	// Step 0 pages inline; the first notification must not wait for a tick.
	if err := s.processTriggered(incidentID); err != nil {
		slog.Warn("incident escalation: initial step failed",
			slog.String("component", "oncall"), slog.Int("incident_id", incidentID), slog.Any("error", err))
	}
	s.recordIncidentHistory(itemID, actorID, "", "triggered")
	PublishItemChange(itemID)
	return s.incidents.GetIncidentByID(incidentID)
}

func (s *IncidentService) recordIncidentHistory(itemID, userID int, oldStatus, newStatus string) {
	if s.db == nil || itemID <= 0 || userID <= 0 {
		return
	}
	_ = database.WithTx(s.db, func(tx database.Tx) error {
		return s.items.RecordHistory(tx, repository.HistoryEntry{
			ItemID: itemID, UserID: userID, FieldName: "incident_status",
			OldValue: oldStatus, NewValue: newStatus, ChangedAt: time.Now(),
		})
	})
}

// processTriggered notifies the first escalation step and arms the deadline for
// the next one. A policy with no rules leaves the incident without a deadline.
func (s *IncidentService) processTriggered(incidentID int) error {
	incident, err := s.incidents.GetIncidentByID(incidentID)
	if err != nil {
		return err
	}
	if incident.EscalationPolicyID == nil {
		return nil
	}
	rules, err := s.incidents.GetEscalationRules(*incident.EscalationPolicyID)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		return nil
	}
	if err := s.enterStep(incident, rules[0]); err != nil {
		slog.Warn("incident escalation: notify step 0 failed",
			slog.String("component", "oncall"), slog.Int("incident_id", incidentID), slog.Any("error", err))
	}
	next := time.Now().Add(time.Duration(rules[0].EscalationDelayMinutes) * time.Minute)
	_, err = s.incidents.SetIncidentEscalation(incidentID, 0, 0, &next)
	return err
}

// AdvanceDue moves an incident to its next escalation step when its deadline
// has passed. It is a no-op when the incident was acked/resolved in the
// meantime, or when the chain is exhausted (the deadline is then cleared).
// The cursor write is conditional on status='triggered', so an acknowledge
// that commits after this read keeps its cleared deadline and no page goes
// out for the losing advance.
func (s *IncidentService) AdvanceDue(incidentID int) error {
	incident, err := s.incidents.GetIncidentByID(incidentID)
	if err != nil {
		return err
	}
	if incident.Status != "triggered" || incident.NextEscalationAt == nil || incident.NextEscalationAt.After(time.Now()) {
		return nil
	}
	if incident.SnoozedUntil != nil && incident.SnoozedUntil.After(time.Now()) {
		return nil
	}

	step, repeat := incident.EscalationStep, incident.EscalationRepeatCount
	var next *time.Time
	var rule *models.OnCallEscalationRule
	if incident.EscalationPolicyID != nil {
		rules, err := s.incidents.GetEscalationRules(*incident.EscalationPolicyID)
		if err != nil {
			return err
		}
		policy, err := s.incidents.GetPolicyByID(*incident.EscalationPolicyID)
		if err != nil {
			return err
		}
		if len(rules) > 0 {
			nextIndex := step + 1
			if nextIndex >= len(rules) {
				// RepeatCount is the maximum number of full passes over the chain.
				if repeat+1 >= policy.RepeatCount {
					nextIndex = -1
				} else {
					repeat++
					nextIndex = 0
				}
			}
			if nextIndex >= 0 {
				r := rules[nextIndex]
				rule = &r
				t := time.Now().Add(time.Duration(r.EscalationDelayMinutes) * time.Minute)
				next = &t
				step = nextIndex
			}
		}
	}

	// Arm the new deadline before dispatching so a concurrent
	// acknowledge/resolve cancels this advance: the conditional write affects
	// zero rows and the page is skipped.
	affected, err := s.incidents.SetIncidentEscalation(incidentID, step, repeat, next)
	if err != nil {
		return err
	}
	if affected == 0 {
		return nil
	}
	if rule != nil {
		if err := s.enterStep(incident, *rule); err != nil {
			slog.Warn("incident escalation: notify step failed",
				slog.String("component", "oncall"), slog.Int("incident_id", incidentID), slog.Any("error", err))
		}
	}
	return nil
}

// enterStep clears the previous step's pending notifications, then delivers or
// schedules the current step's notification rules. Recipients are chosen by the
// policy, so they are intentionally not filtered by item workspace permission:
// the responder may have no rights in the item's workspace.
func (s *IncidentService) enterStep(incident *models.Incident, rule models.OnCallEscalationRule) error {
	// Notifications scheduled for a lower step are stale once we escalate.
	if err := s.incidents.DeleteIncidentNotificationStates(incident.ID); err != nil {
		return err
	}

	userIDs, err := s.resolveTargets(incident, rule)
	if err != nil {
		return err
	}

	if len(rule.NotificationRules) == 0 {
		// No explicit rules: page in-app once so the step is never silent.
		return s.dispatchNotification(incident, rule, models.OnCallNotificationRule{NotificationType: "in_app", RepeatCount: 1}, userIDs)
	}

	now := time.Now()
	for _, nr := range rule.NotificationRules {
		if err := s.scheduleNotification(incident, rule, nr, userIDs, now); err != nil {
			slog.Warn("incident escalation: schedule notification failed",
				slog.String("component", "oncall"), slog.Int("incident_id", incident.ID), slog.Any("error", err))
		}
	}
	return nil
}

// scheduleNotification dispatches a zero-delay first send inline and records a
// state row for every delayed or repeated send. Repeats without an interval are
// collapsed to a single send so a step can never loop on itself.
func (s *IncidentService) scheduleNotification(incident *models.Incident, rule models.OnCallEscalationRule, nr models.OnCallNotificationRule, userIDs []int, now time.Time) error {
	sends := nr.RepeatCount
	if sends < 1 {
		sends = 1
	}
	interval := 0
	if nr.RepeatIntervalMinutes != nil {
		interval = *nr.RepeatIntervalMinutes
	}
	if sends > 1 && interval <= 0 {
		sends = 1
	}

	// A zero-delay first send goes out inline; any repeats are armed as one
	// state row that advances in place. A delayed first send is armed and left
	// for the sweeper.
	if nr.DelayMinutes == 0 {
		if err := s.dispatchNotification(incident, rule, nr, userIDs); err != nil {
			slog.Warn("incident escalation: notify failed",
				slog.String("component", "oncall"), slog.Int("incident_id", incident.ID), slog.Any("error", err))
		}
		if sends > 1 {
			nextAt := now.Add(time.Duration(interval) * time.Minute)
			return s.incidents.CreateIncidentNotificationState(incident.ID, rule.ID, nr.ID, 1, nextAt)
		}
		return nil
	}
	sendAt := now.Add(time.Duration(nr.DelayMinutes) * time.Minute)
	return s.incidents.CreateIncidentNotificationState(incident.ID, rule.ID, nr.ID, 0, sendAt)
}

// dispatchNotification delivers one notification-rule send.
func (s *IncidentService) dispatchNotification(incident *models.Incident, rule models.OnCallEscalationRule, nr models.OnCallNotificationRule, userIDs []int) error {
	switch nr.NotificationType {
	case "webhook":
		return s.dispatchIncidentWebhook(incident)
	case "email":
		return s.dispatchIncidentNotification(incident, rule, userIDs, true)
	case "in_app", "":
		return s.dispatchIncidentNotification(incident, rule, userIDs, false)
	default:
		slog.Warn("incident escalation: unknown notification type",
			slog.String("component", "oncall"), slog.Int("incident_id", incident.ID), slog.String("type", nr.NotificationType))
		return nil
	}
}

func (s *IncidentService) dispatchIncidentNotification(incident *models.Incident, rule models.OnCallEscalationRule, userIDs []int, immediateEmail bool) error {
	if s.notifications == nil {
		return nil
	}
	if len(userIDs) == 0 {
		slog.Warn("incident escalation: step resolved to no users",
			slog.String("component", "oncall"), slog.Int("incident_id", incident.ID),
			slog.String("target_type", rule.TargetType), slog.Int("target_id", rule.TargetID))
		return nil
	}
	title := fmt.Sprintf("Incident: %s", incident.ItemTitle)
	message := fmt.Sprintf("%s is triggered and needs an acknowledgement", incident.ItemKey)
	itemID := incident.ItemID
	actionURL := itemActionURL(incident.WorkspaceID, incident.ItemID)
	stored, _, err := s.notifications.notifyUsersAtURL(
		userIDs, 0, directNotificationSpec{
			Type:               "incident",
			Title:              title,
			Message:            message,
			ActionURL:          actionURL,
			AuthorizationScope: models.NotificationScopeSystem,
			SourceType:         "incident",
			SourceID:           &itemID,
			I18nTitleKey:       "notification.incident.title",
			I18nMessageKey:     "notification.incident.message",
			I18nParams: map[string]any{
				"itemTitle": incident.ItemTitle,
				"itemKey":   incident.ItemKey,
			},
		}, nil,
	)
	if err != nil || !immediateEmail || s.emailSender == nil || !s.emailSender.IsSMTPConfigured() || len(stored) == 0 {
		return err
	}
	byUser := make(map[int][]models.Notification)
	for _, notification := range stored {
		byUser[notification.UserID] = append(byUser[notification.UserID], notification)
	}
	for userID, notifications := range byUser {
		var email, first, last, lang, tz string
		if queryErr := s.db.QueryRow(`
			SELECT COALESCE(email, ''), COALESCE(first_name, ''), COALESCE(last_name, ''),
			       COALESCE(language, ''), COALESCE(timezone, '')
			FROM users WHERE id = ?
		`, userID).Scan(&email, &first, &last, &lang, &tz); queryErr != nil || email == "" {
			continue
		}
		if sendErr := s.emailSender.SendBatchedNotificationsContext(context.Background(), email, first+" "+last, lang, tz, notifications); sendErr != nil {
			slog.Warn("incident escalation: immediate email failed", slog.String("component", "oncall"), slog.Int("incident_id", incident.ID), slog.Int("user_id", userID), slog.Any("error", sendErr))
			continue
		}
		ids := make([]int, 0, len(notifications))
		for _, notification := range notifications {
			ids = append(ids, notification.ID)
		}
		_ = s.notifications.MarkNotificationsSent(ids)
	}
	return nil
}

// dispatchIncidentWebhook emits an incident event through the workspace's
// configured outbound webhooks.
func (s *IncidentService) dispatchIncidentWebhook(incident *models.Incident) error {
	return s.dispatchIncidentLifecycleWebhook("incident.triggered", incident)
}

func (s *IncidentService) dispatchIncidentLifecycleWebhook(event string, incident *models.Incident) error {
	dispatcher := incidentLifecycleDispatcher(s.webhooks)
	if dispatcher == nil {
		return nil
	}
	item, err := s.items.FindByIDWithDetails(incident.ItemID)
	if err != nil {
		return err
	}
	dispatchIncidentLifecycleWebhookTo(dispatcher, event, item, incident)
	return nil
}

func dispatchIncidentLifecycleWebhookTo(dispatcher WebhookDispatcher, event string, item *models.Item, incident *models.Incident) {
	if dispatcher == nil || item == nil || incident == nil {
		return
	}
	if typed, ok := dispatcher.(interface {
		DispatchIncidentEvent(string, *models.Item, *models.Incident)
	}); ok {
		typed.DispatchIncidentEvent(event, item, incident)
		return
	}
	dispatcher.DispatchEvent(event, item)
}

// DispatchDueNotification delivers a scheduled notification whose deadline has
// passed, then arms the next repeat or clears the state row.
func (s *IncidentService) DispatchDueNotification(stateID int) error {
	state, err := s.incidents.GetNotificationState(stateID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil
		}
		return err
	}
	incident, err := s.incidents.GetIncidentByID(state.IncidentID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return s.incidents.DeleteNotificationState(stateID)
		}
		return err
	}
	if incident.Status != "triggered" {
		return s.incidents.DeleteNotificationState(stateID)
	}

	nr, err := s.incidents.GetNotificationRuleByID(state.NotificationRuleID)
	if err != nil {
		return s.incidents.DeleteNotificationState(stateID)
	}
	rule, err := s.incidents.GetEscalationRuleByID(state.EscalationRuleID)
	if err != nil {
		return s.incidents.DeleteNotificationState(stateID)
	}

	userIDs, err := s.resolveTargets(incident, *rule)
	if err != nil {
		return err
	}
	if err := s.dispatchNotification(incident, *rule, *nr, userIDs); err != nil {
		slog.Warn("incident escalation: scheduled notify failed",
			slog.String("component", "oncall"), slog.Int("incident_id", incident.ID), slog.Any("error", err))
	}

	sends := nr.RepeatCount
	if sends < 1 {
		sends = 1
	}
	interval := 0
	if nr.RepeatIntervalMinutes != nil {
		interval = *nr.RepeatIntervalMinutes
	}
	nextIndex := state.RepeatIndex + 1
	if nextIndex < sends && interval > 0 {
		nextAt := time.Now().Add(time.Duration(interval) * time.Minute)
		return s.incidents.AdvanceNotificationState(stateID, nextIndex, &nextAt)
	}
	return s.incidents.DeleteNotificationState(stateID)
}

// resolveTargets maps an escalation step target to current eligible users.
func (s *IncidentService) resolveTargets(incident *models.Incident, rule models.OnCallEscalationRule) ([]int, error) {
	if incident.TeamID == nil {
		return nil, nil
	}
	switch rule.TargetType {
	case "user":
		if s.teamService != nil {
			return s.teamService.ResolvePagingTarget(*incident.TeamID, rule.TargetID)
		}
		return []int{rule.TargetID}, nil
	case "on_call_schedule":
		if s.onCall == nil {
			return nil, nil
		}
		schedule, err := s.incidents.GetScheduleByID(rule.TargetID)
		if errors.Is(err, repository.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if !schedule.IsActive || schedule.TeamID != *incident.TeamID {
			return nil, nil
		}
		current, err := s.onCall.GetCurrentOnCall(rule.TargetID)
		if err != nil {
			return nil, err
		}
		ids := make([]int, 0, len(current.OnCall))
		for _, entry := range current.OnCall {
			ids = append(ids, entry.UserID)
		}
		return ids, nil
	case "team":
		if rule.TargetID != *incident.TeamID {
			return nil, nil
		}
		if s.teamService == nil {
			return nil, nil
		}
		return s.teamService.ResolveTeamPagingTarget(rule.TargetID)
	default:
		return nil, nil
	}
}

// resolvePolicy enforces that the policy belongs to the item's team, and
// falls back to the team's active policy when none is named.
func (s *IncidentService) resolvePolicy(item *models.Item, policyID *int) (*models.OnCallEscalationPolicy, error) {
	if item.TeamID == nil {
		return nil, ErrIncidentItemTeamRequired
	}
	if policyID != nil {
		policy, err := s.incidents.GetPolicyByID(*policyID)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return nil, ErrIncidentPolicyUnknown
			}
			return nil, err
		}
		if policy.TeamID != *item.TeamID {
			return nil, fmt.Errorf("%w: policy belongs to another team", ErrIncidentPolicyUnknown)
		}
		if !policy.IsActive {
			return nil, ErrIncidentPolicyInactive
		}
		return policy, nil
	}

	policy, err := s.incidents.GetActivePolicyForTeam(*item.TeamID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrIncidentPolicyUnknown
		}
		return nil, err
	}
	return policy, nil
}

// Acknowledge records the ack handshake and stops escalation. The write is
// conditional, so a resolve that commits first wins and the ack reports a
// conflict instead of resurrecting terminal state.
func (s *IncidentService) Acknowledge(incidentID, userID int) error {
	before, _ := s.incidents.GetIncidentByID(incidentID)
	affected, err := s.incidents.AcknowledgeIncident(incidentID, userID, time.Now())
	if err != nil {
		return err
	}
	if affected == 0 {
		incident, err := s.incidents.GetIncidentByID(incidentID)
		if err != nil {
			return err
		}
		if incident.Status == "resolved" {
			return ErrIncidentResolved
		}
		return ErrIncidentConflict
	}
	// Ack stops the page: drop any scheduled repeats.
	if err := s.incidents.DeleteIncidentNotificationStates(incidentID); err != nil {
		return err
	}
	if incident, err := s.incidents.GetIncidentByID(incidentID); err == nil {
		oldStatus := "triggered"
		if before != nil {
			oldStatus = before.Status
		}
		s.recordIncidentHistory(incident.ItemID, userID, oldStatus, "acknowledged")
		_ = s.dispatchIncidentLifecycleWebhook("incident.acknowledged", incident)
		PublishItemChange(incident.ItemID)
	}
	return nil
}

// Unacknowledge returns an acknowledged incident to the triggered state and
// re-arms escalation from the incident's current step, so paging and
// scheduled notifications resume after an accidental ack.
func (s *IncidentService) Unacknowledge(incidentID int, actorIDs ...int) error {
	actorID := 0
	if len(actorIDs) > 0 {
		actorID = actorIDs[0]
	}
	affected, err := s.incidents.UnacknowledgeIncident(incidentID, time.Now())
	if err != nil {
		return err
	}
	if affected == 0 {
		incident, err := s.incidents.GetIncidentByID(incidentID)
		if err != nil {
			return err
		}
		switch incident.Status {
		case "resolved":
			return ErrIncidentResolved
		case "acknowledged":
			return ErrIncidentConflict
		default:
			return ErrIncidentNotAcknowledged
		}
	}
	incident, err := s.incidents.GetIncidentByID(incidentID)
	if err != nil {
		return err
	}
	err = s.resumeEscalation(incident)
	if err == nil {
		s.recordIncidentHistory(incident.ItemID, actorID, "acknowledged", "triggered")
		_ = s.dispatchIncidentLifecycleWebhook("incident.triggered", incident)
		PublishItemChange(incident.ItemID)
	}
	return err
}

// resumeEscalation re-delivers the incident's current step and re-arms the
// next escalation deadline after an unacknowledge tore both down. A step
// index beyond the current rule list is clamped to the last rule.
func (s *IncidentService) resumeEscalation(incident *models.Incident) error {
	step, repeat := incident.EscalationStep, incident.EscalationRepeatCount
	var next *time.Time
	if incident.EscalationPolicyID != nil {
		rules, err := s.incidents.GetEscalationRules(*incident.EscalationPolicyID)
		if err != nil {
			return err
		}
		if len(rules) > 0 {
			if step >= len(rules) {
				step = len(rules) - 1
			}
			if step < 0 {
				step = 0
			}
			if err := s.enterStep(incident, rules[step]); err != nil {
				slog.Warn("incident escalation: resume notify failed",
					slog.String("component", "oncall"), slog.Int("incident_id", incident.ID), slog.Any("error", err))
			}
			t := time.Now().Add(time.Duration(rules[step].EscalationDelayMinutes) * time.Minute)
			next = &t
		}
	}
	affected, err := s.incidents.SetIncidentEscalation(incident.ID, step, repeat, next)
	if err != nil {
		return err
	}
	if affected == 0 {
		// Resolved between the unacknowledge and the re-arm: drop the
		// notifications this resume scheduled and report the conflict.
		if err := s.incidents.DeleteIncidentNotificationStates(incident.ID); err != nil {
			return err
		}
		return ErrIncidentConflict
	}
	return nil
}

// Resolve ends the incident and releases the item's incident pointer.
// Resolving an already-resolved incident is a no-op.
func (s *IncidentService) Resolve(incidentID, userID int) error {
	before, _ := s.incidents.GetIncidentByID(incidentID)
	affected, err := s.incidents.ResolveIncident(incidentID, userID, time.Now())
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := s.incidents.GetIncidentByID(incidentID); err != nil {
			return err
		}
		return nil
	}
	if err := s.incidents.DeleteIncidentNotificationStates(incidentID); err != nil {
		return err
	}
	if incident, err := s.incidents.GetIncidentByID(incidentID); err == nil {
		oldStatus := "triggered"
		if before != nil {
			oldStatus = before.Status
		}
		s.recordIncidentHistory(incident.ItemID, userID, oldStatus, "resolved")
		_ = s.dispatchIncidentLifecycleWebhook("incident.resolved", incident)
		PublishItemChange(incident.ItemID)
	}
	return nil
}

// Snooze pauses paging for an incident until the supplied time.
func (s *IncidentService) Snooze(incidentID int, until time.Time) error {
	if !until.After(time.Now()) {
		return ErrIncidentSnoozePast
	}
	affected, err := s.incidents.SnoozeIncident(incidentID, until, time.Now())
	if err != nil {
		return err
	}
	if affected == 0 {
		incident, err := s.incidents.GetIncidentByID(incidentID)
		if err != nil {
			return err
		}
		if incident.Status == "resolved" {
			return ErrIncidentResolved
		}
		return ErrIncidentConflict
	}
	if incident, err := s.incidents.GetIncidentByID(incidentID); err == nil {
		PublishItemChange(incident.ItemID)
	}
	return nil
}

// AutoResolveIncidentForCompletedItem resolves an item's open incident when
// the item enters a completed status category. It returns the incident ID when
// one was resolved.
func AutoResolveIncidentForCompletedItem(db database.Database, itemID, actorID int) (int, error) {
	repo := repository.NewOnCallRepository(db)
	incident, err := repo.GetIncidentForItem(itemID)
	if errors.Is(err, repository.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if incident.Status == "resolved" {
		return 0, nil
	}
	affected, err := repo.ResolveIncident(incident.ID, actorID, time.Now())
	if err != nil {
		return 0, err
	}
	if affected == 0 {
		return 0, nil
	}
	if err := repo.DeleteIncidentNotificationStates(incident.ID); err != nil {
		return incident.ID, err
	}
	_ = database.WithTx(db, func(tx database.Tx) error {
		return repository.NewItemRepository(db).RecordHistory(tx, repository.HistoryEntry{
			ItemID: itemID, UserID: actorID, FieldName: "incident_status",
			OldValue: incident.Status, NewValue: "resolved", ChangedAt: time.Now(),
		})
	})
	if resolved, err := repo.GetIncidentByID(incident.ID); err == nil {
		if item, itemErr := repository.NewItemRepository(db).FindByIDWithDetails(itemID); itemErr == nil {
			dispatchIncidentLifecycleWebhookTo(incidentLifecycleDispatcher(nil), "incident.resolved", item, resolved)
		}
	}
	PublishItemChange(itemID)
	return incident.ID, nil
}
