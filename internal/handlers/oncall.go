package handlers

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"windshift/internal/logger"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/sanitize"
	"windshift/internal/services"
	"windshift/internal/utils"
)

type OnCallHandler struct {
	onCallRepo        *repository.OnCallRepository
	teamRepo          *repository.TeamRepository
	itemRepo          *repository.ItemRepository
	onCallService     *services.OnCallService
	incidentService   *services.IncidentService
	permissionService *services.PermissionService
	auditor           *logger.Auditor
}

// sanitizeScheduleRequest sanitizes schedule fields.
func sanitizeScheduleRequest(req *models.OnCallScheduleRequest) {
	sanitize.ApplyAll(
		sanitize.Pair{Target: &req.Name, Policy: sanitize.PlainTextField},
		sanitize.Pair{Target: &req.Description, Policy: sanitize.RichText},
		sanitize.Pair{Target: &req.Timezone, Policy: sanitize.ShortIdentifier},
	)
}

func (h *OnCallHandler) auditMutation(r *http.Request, action, resource string, resourceID *int, resourceName string, details map[string]any) {
	if user := utils.GetCurrentUser(r); user != nil {
		h.auditor.LogWithDetails(r, user, action, resource, resourceID, resourceName, details)
	}
}

// sanitizeLayerRequest sanitizes rotation-layer fields.
func sanitizeLayerRequest(req *models.OnCallScheduleLayerRequest) {
	sanitize.ApplyAll(
		sanitize.Pair{Target: &req.Name, Policy: sanitize.PlainTextField},
		sanitize.Pair{Target: &req.RotationType, Policy: sanitize.ShortIdentifier},
		sanitize.Pair{Target: &req.HandoffTime, Policy: sanitize.ShortIdentifier},
		sanitize.Pair{Target: &req.StartDate, Policy: sanitize.ShortIdentifier},
	)
	if req.EndDate != nil {
		sanitize.Apply(req.EndDate, sanitize.ShortIdentifier)
	}
}

// sanitizeEscalationPolicy sanitizes escalation-policy fields.
func sanitizeEscalationPolicy(req *models.OnCallEscalationPolicyRequest) {
	sanitize.ApplyAll(
		sanitize.Pair{Target: &req.Name, Policy: sanitize.PlainTextField},
		sanitize.Pair{Target: &req.Description, Policy: sanitize.RichText},
	)
}

func NewOnCallHandler(onCallRepo *repository.OnCallRepository, teamRepo *repository.TeamRepository, itemRepo *repository.ItemRepository, onCallService *services.OnCallService, incidentService *services.IncidentService, permissionService *services.PermissionService, auditor *logger.Auditor) *OnCallHandler {
	return &OnCallHandler{
		onCallRepo:        onCallRepo,
		teamRepo:          teamRepo,
		itemRepo:          itemRepo,
		onCallService:     onCallService,
		incidentService:   incidentService,
		permissionService: permissionService,
		auditor:           auditor,
	}
}

// canManageTeamOnCall permits global team managers and team admins.
func (h *OnCallHandler) canManageTeamOnCall(w http.ResponseWriter, r *http.Request, teamID int) bool {
	user, ok := RequireAuth(w, r)
	if !ok {
		return false
	}
	hasGlobal, err := h.permissionService.HasGlobalPermission(user.ID, models.PermissionTeamsManage)
	if err == nil && hasGlobal {
		return true
	}
	isAdmin, err := h.teamRepo.IsTeamAdmin(teamID, user.ID)
	if err != nil {
		respondInternalError(w, r, err)
		return false
	}
	if isAdmin {
		return true
	}
	respondForbidden(w, r)
	return false
}

// canViewTeamOnCall permits managers and team members to view roster data.
func (h *OnCallHandler) canViewTeamOnCall(w http.ResponseWriter, r *http.Request, teamID int) bool {
	user, ok := RequireAuth(w, r)
	if !ok {
		return false
	}
	allowed, err := h.hasTeamOnCallViewAccess(user.ID, teamID)
	if err != nil {
		respondInternalError(w, r, err)
		return false
	}
	if allowed {
		return true
	}
	respondForbidden(w, r)
	return false
}

// hasTeamOnCallViewAccess checks roster access without writing a response.
func (h *OnCallHandler) hasTeamOnCallViewAccess(userID, teamID int) (bool, error) {
	hasGlobal, err := h.permissionService.HasGlobalPermission(userID, models.PermissionTeamsManage)
	if err == nil && hasGlobal {
		return true, nil
	}
	isAdmin, err := h.teamRepo.IsTeamAdmin(teamID, userID)
	if err != nil {
		return false, err
	}
	if isAdmin {
		return true, nil
	}
	isMember, err := h.teamRepo.IsTeamMember(teamID, userID)
	if err != nil {
		return false, err
	}
	return isMember, nil
}

// resolveSchedule loads and authorizes management of a schedule.
func (h *OnCallHandler) resolveSchedule(w http.ResponseWriter, r *http.Request, paramName string) (*models.OnCallSchedule, bool) {
	id, ok := requireIDParam(w, r, paramName)
	if !ok {
		return nil, false
	}

	schedule, err := h.onCallRepo.GetScheduleByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Schedule")
			return nil, false
		}
		respondInternalError(w, r, err)
		return nil, false
	}

	if !h.canManageTeamOnCall(w, r, schedule.TeamID) {
		return nil, false
	}

	return schedule, true
}

// resolveLayerForSchedule verifies a layer belongs to an authorized schedule.
// Foreign layers return 404 to avoid disclosing their existence.
func (h *OnCallHandler) resolveLayerForSchedule(w http.ResponseWriter, r *http.Request, paramName string, schedule *models.OnCallSchedule) (int, bool) {
	layerID, ok := requireIDParam(w, r, paramName)
	if !ok {
		return 0, false
	}

	layer, err := h.onCallRepo.GetLayerByID(layerID)
	if err != nil {
		respondLayerError(w, r, err)
		return 0, false
	}

	if layer.ScheduleID != schedule.ID {
		respondNotFound(w, r, "Layer")
		return 0, false
	}

	return layerID, true
}

func respondLayerError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, repository.ErrNotFound) {
		respondNotFound(w, r, "Layer")
		return
	}
	respondInternalError(w, r, err)
}

// resolvePolicy loads and authorizes management of an escalation policy.
func (h *OnCallHandler) resolvePolicy(w http.ResponseWriter, r *http.Request, paramName string) (*models.OnCallEscalationPolicy, bool) {
	id, ok := requireIDParam(w, r, paramName)
	if !ok {
		return nil, false
	}

	policy, err := h.onCallRepo.GetPolicyByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Policy")
			return nil, false
		}
		respondInternalError(w, r, err)
		return nil, false
	}

	if !h.canManageTeamOnCall(w, r, policy.TeamID) {
		return nil, false
	}

	return policy, true
}

// validateScheduleRequest validates required schedule fields.
func validateScheduleRequest(w http.ResponseWriter, r *http.Request, req models.OnCallScheduleRequest) bool {
	if strings.TrimSpace(req.Name) == "" {
		respondValidationError(w, r, "name is required")
		return false
	}
	if strings.TrimSpace(req.Timezone) == "" {
		respondValidationError(w, r, "timezone is required")
		return false
	}
	if _, _, err := services.ResolveTimezone(req.Timezone); err != nil {
		respondValidationError(w, r, err.Error())
		return false
	}
	return true
}

func validateLayerRequest(w http.ResponseWriter, r *http.Request, req models.OnCallScheduleLayerRequest) bool {
	if strings.TrimSpace(req.Name) == "" {
		respondValidationError(w, r, "name is required")
		return false
	}
	rotationType := strings.TrimSpace(req.RotationType)
	if rotationType != "daily" && rotationType != "weekly" && rotationType != "custom" {
		respondValidationError(w, r, "rotation_type must be daily, weekly, or custom")
		return false
	}
	if rotationType == "custom" && req.RotationIntervalDays <= 0 {
		respondValidationError(w, r, "rotation_interval_days must be positive for custom rotations")
		return false
	}
	if _, err := time.Parse("15:04", req.HandoffTime); err != nil {
		respondValidationError(w, r, "handoff_time must be in HH:MM format")
		return false
	}
	startDate, err := time.Parse(time.DateOnly, req.StartDate)
	if err != nil {
		respondValidationError(w, r, "start_date must be in YYYY-MM-DD format")
		return false
	}
	if req.EndDate != nil {
		endDate, err := time.Parse(time.DateOnly, *req.EndDate)
		if err != nil {
			respondValidationError(w, r, "end_date must be in YYYY-MM-DD format")
			return false
		}
		if endDate.Before(startDate) {
			respondValidationError(w, r, "end_date must be on or after start_date")
			return false
		}
	}
	return true
}

// ListSchedules returns all on-call schedules for a team.
func (h *OnCallHandler) ListSchedules(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	teamID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	includeRoster, err := h.hasTeamOnCallViewAccess(user.ID, teamID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	// The list exposes schedule names, timezones, active state, and creator,
	// so gate it on team view access like GetSchedule instead of returning
	// metadata to any authenticated user.
	if !includeRoster {
		respondForbidden(w, r)
		return
	}
	schedules, err := h.onCallRepo.ListSchedulesForTeam(teamID, true)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}

	if schedules == nil {
		schedules = []models.OnCallSchedule{}
	}
	if err := h.onCallService.PopulateCurrentOnCall(schedules, time.Now()); err != nil {
		respondInternalError(w, r, err)
		return
	}
	respondJSONOK(w, schedules)
}

// CreateSchedule creates a new on-call schedule for a team.
func (h *OnCallHandler) CreateSchedule(w http.ResponseWriter, r *http.Request) {
	teamID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	if !h.canManageTeamOnCall(w, r, teamID) {
		return
	}

	req, ok := decodeJSON[models.OnCallScheduleRequest](w, r)
	if !ok {
		return
	}
	sanitizeScheduleRequest(&req)

	if !validateScheduleRequest(w, r, req) {
		return
	}

	user, _ := RequireAuth(w, r)

	id, err := h.onCallRepo.CreateSchedule(teamID, req.Name, req.Description, req.Timezone, user.ID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}

	schedule, err := h.onCallRepo.GetScheduleByID(id)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallScheduleCreate, logger.ResourceOnCallSchedule, &id, schedule.Name, map[string]any{"team_id": teamID})

	respondJSONCreated(w, schedule)
}

// GetSchedule returns a single on-call schedule by ID.
func (h *OnCallHandler) GetSchedule(w http.ResponseWriter, r *http.Request) {
	_, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	id, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	schedule, err := h.onCallRepo.GetScheduleByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Schedule")
			return
		}
		respondInternalError(w, r, err)
		return
	}
	if !h.canViewTeamOnCall(w, r, schedule.TeamID) {
		return
	}

	respondJSONOK(w, schedule)
}

// UpdateSchedule updates an existing on-call schedule.
func (h *OnCallHandler) UpdateSchedule(w http.ResponseWriter, r *http.Request) {
	schedule, ok := h.resolveSchedule(w, r, "id")
	if !ok {
		return
	}

	req, ok := decodeJSON[models.OnCallScheduleRequest](w, r)
	if !ok {
		return
	}
	sanitizeScheduleRequest(&req)

	if !validateScheduleRequest(w, r, req) {
		return
	}

	isActive := schedule.IsActive
	if req.IsActive != nil {
		isActive = *req.IsActive
	}

	if err := h.onCallRepo.UpdateSchedule(schedule.ID, req.Name, req.Description, req.Timezone, isActive); err != nil {
		respondInternalError(w, r, err)
		return
	}

	updated, err := h.onCallRepo.GetScheduleByID(schedule.ID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallScheduleUpdate, logger.ResourceOnCallSchedule, &schedule.ID, updated.Name, map[string]any{"team_id": schedule.TeamID})

	respondJSONOK(w, updated)
}

// DeleteSchedule removes an on-call schedule.
func (h *OnCallHandler) DeleteSchedule(w http.ResponseWriter, r *http.Request) {
	schedule, ok := h.resolveSchedule(w, r, "id")
	if !ok {
		return
	}
	referenced, err := h.onCallRepo.EscalationRuleReferencesSchedule(schedule.ID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if referenced {
		respondConflict(w, r, "schedule is referenced by an escalation policy; remove the rule before deleting")
		return
	}

	if err := h.onCallRepo.DeleteSchedule(schedule.ID); err != nil {
		respondInternalError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallScheduleDelete, logger.ResourceOnCallSchedule, &schedule.ID, schedule.Name, map[string]any{"team_id": schedule.TeamID})

	w.WriteHeader(http.StatusNoContent)
}

// AddLayer adds a rotation layer to a schedule.
func (h *OnCallHandler) AddLayer(w http.ResponseWriter, r *http.Request) {
	schedule, ok := h.resolveSchedule(w, r, "id")
	if !ok {
		return
	}

	req, ok := decodeJSON[models.OnCallScheduleLayerRequest](w, r)
	if !ok {
		return
	}
	sanitizeLayerRequest(&req)

	if !validateLayerRequest(w, r, req) {
		return
	}
	rotationType := strings.TrimSpace(req.RotationType)

	id, err := h.onCallRepo.AddLayer(schedule.ID, req.Name, req.Priority, rotationType, req.RotationIntervalDays, req.HandoffTime, req.StartDate, req.EndDate)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallLayerCreate, logger.ResourceOnCallLayer, &id, req.Name, map[string]any{"schedule_id": schedule.ID})

	respondJSONCreated(w, map[string]int{"id": id})
}

// UpdateLayer updates an existing rotation layer.
func (h *OnCallHandler) UpdateLayer(w http.ResponseWriter, r *http.Request) {
	schedule, ok := h.resolveSchedule(w, r, "scheduleId")
	if !ok {
		return
	}

	layerID, ok := h.resolveLayerForSchedule(w, r, "layerId", schedule)
	if !ok {
		return
	}

	req, ok := decodeJSON[models.OnCallScheduleLayerRequest](w, r)
	if !ok {
		return
	}
	sanitizeLayerRequest(&req)
	if !validateLayerRequest(w, r, req) {
		return
	}

	if err := h.onCallRepo.UpdateLayer(schedule.ID, layerID, req.Name, req.Priority, strings.TrimSpace(req.RotationType), req.RotationIntervalDays, req.HandoffTime, req.StartDate, req.EndDate); err != nil {
		respondLayerError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallLayerUpdate, logger.ResourceOnCallLayer, &layerID, req.Name, map[string]any{"schedule_id": schedule.ID})

	respondJSONOK(w, map[string]string{"status": "ok"})
}

// DeleteLayer removes a rotation layer.
func (h *OnCallHandler) DeleteLayer(w http.ResponseWriter, r *http.Request) {
	schedule, ok := h.resolveSchedule(w, r, "scheduleId")
	if !ok {
		return
	}

	layerID, ok := h.resolveLayerForSchedule(w, r, "layerId", schedule)
	if !ok {
		return
	}

	if err := h.onCallRepo.DeleteLayer(schedule.ID, layerID); err != nil {
		respondLayerError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallLayerDelete, logger.ResourceOnCallLayer, &layerID, "", map[string]any{"schedule_id": schedule.ID})

	w.WriteHeader(http.StatusNoContent)
}

// SetLayerMembers replaces the member list for a rotation layer.
func (h *OnCallHandler) SetLayerMembers(w http.ResponseWriter, r *http.Request) {
	schedule, ok := h.resolveSchedule(w, r, "scheduleId")
	if !ok {
		return
	}

	layerID, ok := h.resolveLayerForSchedule(w, r, "layerId", schedule)
	if !ok {
		return
	}

	req, ok := decodeJSON[models.SetLayerMembersRequest](w, r)
	if !ok {
		return
	}

	valid, err := h.teamOnCallUsersValid(schedule.TeamID, req.UserIDs)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if !valid {
		respondValidationError(w, r, "all layer members must be members of this team")
		return
	}

	if err := h.onCallRepo.SetLayerMembers(schedule.ID, layerID, req.UserIDs); err != nil {
		respondLayerError(w, r, err)
		return
	}

	h.auditMutation(r, logger.ActionOnCallSetLayerMembers, logger.ResourceOnCallLayer, &layerID, "", map[string]any{"schedule_id": schedule.ID, "user_ids": req.UserIDs})

	respondJSONOK(w, map[string]string{"status": "ok"})
}

// CreateOverride creates a manual override for a schedule.
func (h *OnCallHandler) CreateOverride(w http.ResponseWriter, r *http.Request) {
	schedule, ok := h.resolveSchedule(w, r, "id")
	if !ok {
		return
	}

	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	req, ok := decodeJSON[models.OnCallOverrideRequest](w, r)
	if !ok {
		return
	}
	// Timestamp fields are sanitized before RFC3339 validation.
	sanitize.ApplyAll(
		sanitize.Pair{Target: &req.Reason, Policy: sanitize.RichText},
		sanitize.Pair{Target: &req.StartTime, Policy: sanitize.ShortIdentifier},
		sanitize.Pair{Target: &req.EndTime, Policy: sanitize.ShortIdentifier},
	)

	valid, err := h.teamOnCallUsersValid(schedule.TeamID, []int{req.UserID, req.OverrideUserID})
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if !valid {
		respondValidationError(w, r, "override user is not a member of this team")
		return
	}

	startTime, err := time.Parse(time.RFC3339, req.StartTime)
	if err != nil {
		respondValidationError(w, r, "start_time must be a valid RFC3339 timestamp")
		return
	}
	endTime, err := time.Parse(time.RFC3339, req.EndTime)
	if err != nil {
		respondValidationError(w, r, "end_time must be a valid RFC3339 timestamp")
		return
	}
	if !endTime.After(startTime) {
		respondValidationError(w, r, "end_time must be after start_time")
		return
	}

	id, err := h.onCallRepo.CreateOverride(schedule.ID, req.UserID, req.OverrideUserID, startTime, endTime, req.Reason, user.ID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallOverrideCreate, logger.ResourceOnCallOverride, &id, "", map[string]any{
		"schedule_id": schedule.ID, "user_id": req.UserID, "override_user_id": req.OverrideUserID,
	})

	respondJSONCreated(w, map[string]int{"id": id})
}

// DeleteOverride authorizes against the override's parent schedule.
func (h *OnCallHandler) DeleteOverride(w http.ResponseWriter, r *http.Request) {
	if _, ok := RequireAuth(w, r); !ok {
		return
	}

	overrideID, ok := requireIDParam(w, r, "overrideId")
	if !ok {
		return
	}

	override, err := h.onCallRepo.GetOverrideByID(overrideID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "override")
			return
		}
		respondInternalError(w, r, err)
		return
	}
	schedule, err := h.onCallRepo.GetScheduleByID(override.ScheduleID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if !h.canManageTeamOnCall(w, r, schedule.TeamID) {
		return
	}

	if err := h.onCallRepo.DeleteOverride(overrideID); err != nil {
		respondInternalError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallOverrideDelete, logger.ResourceOnCallOverride, &overrideID, "", map[string]any{"schedule_id": override.ScheduleID})

	w.WriteHeader(http.StatusNoContent)
}

// GetCurrentOnCall returns a schedule's roster to authorized team members.
func (h *OnCallHandler) GetCurrentOnCall(w http.ResponseWriter, r *http.Request) {
	scheduleID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	schedule, err := h.onCallRepo.GetScheduleByID(scheduleID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Schedule")
			return
		}
		respondInternalError(w, r, err)
		return
	}

	if !h.canViewTeamOnCall(w, r, schedule.TeamID) {
		return
	}

	result, err := h.onCallService.CurrentOnCallForSchedule(schedule, time.Now())
	if err != nil {
		respondInternalError(w, r, err)
		return
	}

	respondJSONOK(w, result)
}

// CreateSwapRequest creates a shift swap between members of one team.
func (h *OnCallHandler) CreateSwapRequest(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	scheduleID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	schedule, err := h.onCallRepo.GetScheduleByID(scheduleID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Schedule")
			return
		}
		respondInternalError(w, r, err)
		return
	}

	if !h.canViewTeamOnCall(w, r, schedule.TeamID) {
		return
	}

	req, ok := decodeJSON[models.OnCallSwapRequestCreate](w, r)
	if !ok {
		return
	}
	// Sanitize timestamps before validation errors can echo them.
	sanitize.ApplyAll(
		sanitize.Pair{Target: &req.SwapStart, Policy: sanitize.ShortIdentifier},
		sanitize.Pair{Target: &req.SwapEnd, Policy: sanitize.ShortIdentifier},
	)

	targetValid, err := h.teamOnCallUsersValid(schedule.TeamID, []int{req.TargetUserID})
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if !targetValid {
		respondValidationError(w, r, "target user is not a member of this team")
		return
	}

	swapStart, err := time.Parse(time.RFC3339, req.SwapStart)
	if err != nil {
		respondValidationError(w, r, "swap_start must be a valid RFC3339 timestamp")
		return
	}
	swapEnd, err := time.Parse(time.RFC3339, req.SwapEnd)
	if err != nil {
		respondValidationError(w, r, "swap_end must be a valid RFC3339 timestamp")
		return
	}
	if !swapEnd.After(swapStart) {
		respondValidationError(w, r, "swap_end must be after swap_start")
		return
	}

	id, err := h.onCallRepo.CreateSwapRequest(scheduleID, user.ID, req.TargetUserID, swapStart, swapEnd)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}

	respondJSONCreated(w, map[string]int{"id": id})
}

// RespondSwapRequest handles approval or rejection of a swap request.
func (h *OnCallHandler) RespondSwapRequest(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	id, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	req, ok := decodeJSON[models.OnCallSwapRequestResponse](w, r)
	if !ok {
		return
	}

	status := strings.TrimSpace(req.Status)
	if status != "approved" && status != "rejected" {
		respondValidationError(w, r, "status must be approved or rejected")
		return
	}

	swap, err := h.onCallRepo.GetSwapRequestByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Swap request")
			return
		}
		respondInternalError(w, r, err)
		return
	}

	if swap.TargetUserID != user.ID {
		respondForbidden(w, r)
		return
	}

	if err := h.onCallRepo.RespondSwapRequest(id, status, time.Now()); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Swap request")
			return
		}
		if errors.Is(err, repository.ErrSwapRequestNotPending) {
			respondConflict(w, r, "swap request has already been responded to")
			return
		}
		respondInternalError(w, r, err)
		return
	}

	respondJSONOK(w, map[string]string{"status": status})
}

// ListPolicies returns all escalation policies for a team.
func (h *OnCallHandler) ListPolicies(w http.ResponseWriter, r *http.Request) {
	teamID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	if !h.canViewTeamOnCall(w, r, teamID) {
		return
	}

	policies, err := h.onCallRepo.ListPoliciesForTeam(teamID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}

	if policies == nil {
		policies = []models.OnCallEscalationPolicy{}
	}
	respondJSONOK(w, policies)
}

// CreatePolicy creates a new escalation policy for a team.
func (h *OnCallHandler) CreatePolicy(w http.ResponseWriter, r *http.Request) {
	teamID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	if !h.canManageTeamOnCall(w, r, teamID) {
		return
	}

	req, ok := decodeJSON[models.OnCallEscalationPolicyRequest](w, r)
	if !ok {
		return
	}
	sanitizeEscalationPolicy(&req)

	if strings.TrimSpace(req.Name) == "" {
		respondValidationError(w, r, "name is required")
		return
	}

	if req.RepeatCount == 0 {
		req.RepeatCount = 1
	}
	if req.RepeatCount < 1 || req.RepeatCount > 100 {
		respondValidationError(w, r, "repeat_count must be between 1 and 100")
		return
	}
	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}
	user, _ := RequireAuth(w, r)

	id, err := h.onCallRepo.CreatePolicy(teamID, req.Name, req.Description, req.RepeatCount, isActive, user.ID)
	if err != nil {
		if errors.Is(err, repository.ErrDuplicateEntry) {
			respondConflict(w, r, "team already has an active escalation policy")
			return
		}
		respondInternalError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallPolicyCreate, logger.ResourceOnCallPolicy, &id, req.Name, map[string]any{"team_id": teamID})

	respondJSONCreated(w, map[string]int{"id": id})
}

// GetPolicy returns a single escalation policy by ID.
func (h *OnCallHandler) GetPolicy(w http.ResponseWriter, r *http.Request) {
	id, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	policy, err := h.onCallRepo.GetPolicyByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Policy")
			return
		}
		respondInternalError(w, r, err)
		return
	}
	if !h.canViewTeamOnCall(w, r, policy.TeamID) {
		return
	}

	respondJSONOK(w, policy)
}

// teamOnCallUsersValid reports whether every referenced user is a member or
// admin of the team. Layer members and overrides decide who gets paged, so a
// user outside the team would receive incident detail for a team they do not
// belong to. Non-positive IDs are rejected rather than skipped: the write path
// inserts every supplied id, and an id of 0 would otherwise fail the foreign
// key at insert time.
func (h *OnCallHandler) teamOnCallUsersValid(teamID int, userIDs []int) (bool, error) {
	for _, userID := range userIDs {
		if userID <= 0 {
			return false, nil
		}
		active, err := h.teamRepo.IsActiveUser(userID)
		if err != nil {
			return false, err
		}
		if !active {
			return false, nil
		}
		member, err := h.teamRepo.IsTeamMember(teamID, userID)
		if err != nil {
			return false, err
		}
		if member {
			continue
		}
		admin, err := h.teamRepo.IsTeamAdmin(teamID, userID)
		if err != nil {
			return false, err
		}
		if !admin {
			return false, nil
		}
	}
	return true, nil
}

// validateEscalationRules checks ordering, timing bounds, and notification
// rule vocabulary before replacing a policy's chain.
func validateEscalationRules(rules []models.EscalationRuleInput) error {
	if len(rules) > 50 {
		return fmt.Errorf("a policy may have at most 50 escalation rules")
	}
	seenSteps := make(map[int]bool, len(rules))
	for i, rule := range rules {
		if rule.StepOrder < 0 || seenSteps[rule.StepOrder] {
			return fmt.Errorf("rule %d: step_order must be a unique non-negative integer", i+1)
		}
		seenSteps[rule.StepOrder] = true
		if rule.EscalationDelayMinutes < 0 || rule.EscalationDelayMinutes > 525600 {
			return fmt.Errorf("rule %d: escalation_delay_minutes must be between 0 and 525600", i+1)
		}
		if len(rule.NotificationRules) > 20 {
			return fmt.Errorf("rule %d: at most 20 notification rules are allowed", i+1)
		}
		for j, nr := range rule.NotificationRules {
			switch nr.NotificationType {
			case "in_app", "email", "webhook":
			default:
				return fmt.Errorf("rule %d notification %d: notification_type must be in_app, email, or webhook", i+1, j+1)
			}
			if nr.DelayMinutes < 0 || nr.DelayMinutes > 525600 {
				return fmt.Errorf("rule %d notification %d: delay_minutes is out of range", i+1, j+1)
			}
			if nr.RepeatCount < 0 || nr.RepeatCount > 100 {
				return fmt.Errorf("rule %d notification %d: repeat_count must be between 0 and 100", i+1, j+1)
			}
			if nr.RepeatIntervalMinutes != nil && (*nr.RepeatIntervalMinutes < 0 || *nr.RepeatIntervalMinutes > 525600) {
				return fmt.Errorf("rule %d notification %d: repeat_interval_minutes is out of range", i+1, j+1)
			}
			if nr.RepeatCount > 1 && (nr.RepeatIntervalMinutes == nil || *nr.RepeatIntervalMinutes == 0) {
				return fmt.Errorf("rule %d notification %d: repeat_interval_minutes is required when repeat_count > 1", i+1, j+1)
			}
		}
	}
	return nil
}

// validateEscalationRuleTargets rejects rule targets that fall outside the
// policy's team. An escalation rule pages whatever it names, so a rule whose
// target belongs to another team would leak incident detail and let one team's
// admin direct another team's rotation. user targets must be team members or
// admins; team and on_call_schedule targets must be the policy's own team.
func (h *OnCallHandler) validateEscalationRuleTargets(policy *models.OnCallEscalationPolicy, rules []models.EscalationRuleInput) error {
	for i, rule := range rules {
		switch rule.TargetType {
		case "team":
			if rule.TargetID != policy.TeamID {
				return fmt.Errorf("rule %d: target team must be the policy's team", i+1)
			}
		case "on_call_schedule":
			schedule, err := h.onCallRepo.GetScheduleByID(rule.TargetID)
			if err != nil {
				if errors.Is(err, repository.ErrNotFound) {
					return fmt.Errorf("rule %d: on-call schedule was not found", i+1)
				}
				return err
			}
			if schedule.TeamID != policy.TeamID {
				return fmt.Errorf("rule %d: on-call schedule belongs to another team", i+1)
			}
		case "user":
			member, err := h.teamRepo.IsTeamMember(policy.TeamID, rule.TargetID)
			if err != nil {
				return err
			}
			if member {
				continue
			}
			admin, err := h.teamRepo.IsTeamAdmin(policy.TeamID, rule.TargetID)
			if err != nil {
				return err
			}
			if !admin {
				return fmt.Errorf("rule %d: target user is not a member of the policy's team", i+1)
			}
		default:
			return fmt.Errorf("rule %d: target_type must be user, team, or on_call_schedule", i+1)
		}
	}
	return nil
}

// UpdatePolicy updates an existing escalation policy.
func (h *OnCallHandler) UpdatePolicy(w http.ResponseWriter, r *http.Request) {
	policy, ok := h.resolvePolicy(w, r, "id")
	if !ok {
		return
	}

	req, ok := decodeJSON[models.OnCallEscalationPolicyRequest](w, r)
	if !ok {
		return
	}
	sanitizeEscalationPolicy(&req)

	if strings.TrimSpace(req.Name) == "" {
		respondValidationError(w, r, "name is required")
		return
	}

	if req.RepeatCount == 0 {
		req.RepeatCount = policy.RepeatCount
	}
	if req.RepeatCount < 1 || req.RepeatCount > 100 {
		respondValidationError(w, r, "repeat_count must be between 1 and 100")
		return
	}

	isActive := policy.IsActive
	if req.IsActive != nil {
		isActive = *req.IsActive
	}
	if policy.IsActive && !isActive {
		count, err := h.onCallRepo.CountOpenIncidentsForPolicy(policy.ID)
		if err != nil {
			respondInternalError(w, r, err)
			return
		}
		if count > 0 {
			respondConflict(w, r, "policy has active incidents; resolve them before deactivating")
			return
		}
	}

	if err := h.onCallRepo.UpdatePolicy(policy.ID, req.Name, req.Description, req.RepeatCount, isActive); err != nil {
		if errors.Is(err, repository.ErrDuplicateEntry) {
			respondConflict(w, r, "team already has an active escalation policy")
			return
		}
		respondInternalError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallPolicyUpdate, logger.ResourceOnCallPolicy, &policy.ID, req.Name, map[string]any{"team_id": policy.TeamID})

	respondJSONOK(w, map[string]string{"status": "ok"})
}

// DeletePolicy removes an escalation policy.
func (h *OnCallHandler) DeletePolicy(w http.ResponseWriter, r *http.Request) {
	policy, ok := h.resolvePolicy(w, r, "id")
	if !ok {
		return
	}
	count, err := h.onCallRepo.CountOpenIncidentsForPolicy(policy.ID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if count > 0 {
		respondConflict(w, r, "policy has active incidents; resolve them before deleting")
		return
	}

	if err := h.onCallRepo.DeletePolicy(policy.ID); err != nil {
		respondInternalError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallPolicyDelete, logger.ResourceOnCallPolicy, &policy.ID, policy.Name, map[string]any{"team_id": policy.TeamID})

	w.WriteHeader(http.StatusNoContent)
}

// SetRules replaces the escalation rules for a policy.
func (h *OnCallHandler) SetRules(w http.ResponseWriter, r *http.Request) {
	policy, ok := h.resolvePolicy(w, r, "id")
	if !ok {
		return
	}

	req, ok := decodeJSON[models.SetEscalationRulesRequest](w, r)
	if !ok {
		return
	}

	if err := validateEscalationRules(req.Rules); err != nil {
		respondValidationError(w, r, err.Error())
		return
	}
	if err := h.validateEscalationRuleTargets(policy, req.Rules); err != nil {
		respondValidationError(w, r, err.Error())
		return
	}
	count, err := h.onCallRepo.CountOpenIncidentsForPolicy(policy.ID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if count > 0 {
		respondConflict(w, r, "policy has active incidents; resolve them before changing its rules")
		return
	}

	if err := h.onCallRepo.SetEscalationRules(policy.ID, req.Rules); err != nil {
		respondInternalError(w, r, err)
		return
	}
	h.auditMutation(r, logger.ActionOnCallPolicySetRules, logger.ResourceOnCallPolicy, &policy.ID, policy.Name, map[string]any{"team_id": policy.TeamID, "rule_count": len(req.Rules)})

	respondJSONOK(w, map[string]string{"status": "ok"})
}

// ListIncidents returns active incidents, optionally filtered by policy.
func (h *OnCallHandler) ListIncidents(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	var policyID *int
	if pidStr := r.URL.Query().Get("policy_id"); pidStr != "" {
		parsed, err := strconv.Atoi(pidStr)
		if err != nil {
			respondValidationError(w, r, "Invalid policy_id")
			return
		}
		policyID = &parsed
	}
	status := r.URL.Query().Get("status")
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
		respondValidationError(w, r, "status must be active, all, triggered, acknowledged, or resolved")
		return
	}

	allTeams, err := h.permissionService.HasGlobalPermissionContext(r.Context(), user.ID, models.PermissionTeamsManage)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}

	var teamIDs []int
	if !allTeams {
		teams, teamErr := h.teamRepo.GetTeamsForUser(user.ID)
		if teamErr != nil {
			respondInternalError(w, r, teamErr)
			return
		}
		teamIDs = make([]int, len(teams))
		for i := range teams {
			teamIDs[i] = teams[i].ID
		}
	}

	workspaceIDs, err := h.permissionService.AccessibleWorkspaceIDs(user.ID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}

	incidents, err := h.onCallRepo.ListIncidents(repository.IncidentFilter{
		PolicyID:     policyID,
		Status:       filterStatus,
		ActiveOnly:   activeOnly,
		TeamIDs:      teamIDs,
		WorkspaceIDs: workspaceIDs,
		AllTeams:     allTeams,
	})
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	for i := range incidents {
		canRespond, err := h.canRespondToIncident(user.ID, &incidents[i])
		if err == nil {
			incidents[i].CanRespond = canRespond
		}
	}
	respondJSONOK(w, incidents)
}

type itemIncidentResponse struct {
	*models.Incident
	CanRespond bool `json:"can_respond"`
}

// GetItemIncident returns the incident currently attached to an item. Missing
// incidents return 404 so item-less workspaces do not leak pager state.
func (h *OnCallHandler) GetItemIncident(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	incident, ok := h.itemIncident(w, r)
	if !ok {
		return
	}

	canRespond, err := h.canRespondToIncident(user.ID, incident)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if !canRespond {
		allowed, err := h.permissionService.HasWorkspacePermission(user.ID, incident.WorkspaceID, models.PermissionItemView)
		if err != nil {
			respondInternalError(w, r, err)
			return
		}
		if !allowed {
			respondForbidden(w, r)
			return
		}
	}
	respondJSONOK(w, itemIncidentResponse{Incident: incident, CanRespond: canRespond})
}

// TriggerIncident declares an incident on an item. The item must have an
// assigned team, and the item's team must have an active escalation policy
// unless one is named explicitly. Gated on item edit permission.
func (h *OnCallHandler) TriggerIncident(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	itemID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}
	item, err := h.itemRepo.FindByIDWithDetails(itemID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Item")
			return
		}
		respondInternalError(w, r, err)
		return
	}

	allowed, err := h.permissionService.HasWorkspacePermission(user.ID, item.WorkspaceID, models.PermissionItemEdit)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if !allowed {
		respondForbidden(w, r)
		return
	}

	var req models.IncidentTriggerRequest
	if r.Body != nil && r.ContentLength != 0 {
		decoded, ok := decodeJSON[models.IncidentTriggerRequest](w, r)
		if !ok {
			return
		}
		req = decoded
	}

	incident, err := h.incidentService.TriggerWithDedup(itemID, req.PolicyID, req.Urgency, "manual", nil, user.ID)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrIncidentItemTeamRequired), errors.Is(err, services.ErrIncidentPolicyUnknown), errors.Is(err, services.ErrIncidentPolicyInactive):
			respondValidationError(w, r, err.Error())
		case errors.Is(err, services.ErrIncidentAlreadyOpen):
			respondConflict(w, r, err.Error())
		default:
			respondInternalError(w, r, err)
		}
		return
	}

	canRespond, err := h.canRespondToIncident(user.ID, incident)
	if err != nil {
		slog.Warn("failed to check responder access after incident creation", "incident_id", incident.ID, "error", err)
	}
	respondJSONCreated(w, itemIncidentResponse{Incident: incident, CanRespond: canRespond})
}

// AcknowledgeIncident records the ack handshake. Gated on responder-ship, not
// item permission: the 3am responder may have no rights in the item workspace.
func (h *OnCallHandler) AcknowledgeIncident(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	incident, ok := h.itemIncident(w, r)
	if !ok {
		return
	}
	if !h.requireResponderShip(w, r, user, incident) {
		return
	}

	if err := h.incidentService.Acknowledge(incident.ID, user.ID); err != nil {
		if errors.Is(err, services.ErrIncidentResolved) || errors.Is(err, services.ErrIncidentConflict) {
			respondConflict(w, r, err.Error())
			return
		}
		respondInternalError(w, r, err)
		return
	}

	respondJSONOK(w, h.reloadItemIncident(incident))
}

// UnacknowledgeIncident returns an acknowledged incident to the triggered state.
func (h *OnCallHandler) UnacknowledgeIncident(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	incident, ok := h.itemIncident(w, r)
	if !ok {
		return
	}
	if !h.requireResponderShip(w, r, user, incident) {
		return
	}

	if err := h.incidentService.Unacknowledge(incident.ID, user.ID); err != nil {
		if errors.Is(err, services.ErrIncidentResolved) || errors.Is(err, services.ErrIncidentConflict) || errors.Is(err, services.ErrIncidentNotAcknowledged) {
			respondConflict(w, r, err.Error())
			return
		}
		respondInternalError(w, r, err)
		return
	}

	respondJSONOK(w, h.reloadItemIncident(incident))
}

// ResolveIncident ends the incident. It does not complete the item.
func (h *OnCallHandler) ResolveIncident(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	incident, ok := h.itemIncident(w, r)
	if !ok {
		return
	}
	if !h.requireResponderShip(w, r, user, incident) {
		return
	}

	if err := h.incidentService.Resolve(incident.ID, user.ID); err != nil {
		respondInternalError(w, r, err)
		return
	}

	respondJSONOK(w, h.reloadItemIncident(incident))
}

// ListItemIncidents returns one item's incident history for workspace viewers
// or responders on the incident team.
func (h *OnCallHandler) ListItemIncidents(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}
	itemID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}
	item, err := h.itemRepo.FindByIDWithDetails(itemID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Item")
			return
		}
		respondInternalError(w, r, err)
		return
	}
	allowed, err := h.permissionService.HasWorkspacePermission(user.ID, item.WorkspaceID, models.PermissionItemView)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	incidents, err := h.onCallRepo.ListItemIncidentHistory(itemID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if !allowed {
		visibleIncidents := make([]models.Incident, 0, len(incidents))
		for _, incident := range incidents {
			if incident.TeamID == nil {
				continue
			}
			responder, err := h.hasTeamOnCallViewAccess(user.ID, *incident.TeamID)
			if err != nil {
				respondInternalError(w, r, err)
				return
			}
			if responder {
				visibleIncidents = append(visibleIncidents, incident)
			}
		}
		if len(visibleIncidents) == 0 {
			responder := item.TeamID != nil && len(incidents) == 0
			if responder {
				responder, err = h.hasTeamOnCallViewAccess(user.ID, *item.TeamID)
				if err != nil {
					respondInternalError(w, r, err)
					return
				}
			}
			if !responder {
				respondForbidden(w, r)
				return
			}
		}
		incidents = visibleIncidents
	}
	for i := range incidents {
		canRespond, err := h.canRespondToIncident(user.ID, &incidents[i])
		if err == nil {
			incidents[i].CanRespond = canRespond
		}
	}
	respondJSONOK(w, incidents)
}

// SnoozeIncident pauses paging for the item's current incident.
func (h *OnCallHandler) SnoozeIncident(w http.ResponseWriter, r *http.Request) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}
	incident, ok := h.itemIncident(w, r)
	if !ok {
		return
	}
	if !h.requireResponderShip(w, r, user, incident) {
		return
	}
	req, ok := decodeJSON[models.IncidentSnoozeRequest](w, r)
	if !ok {
		return
	}
	until, err := time.Parse(time.RFC3339, req.Until)
	if err != nil {
		respondValidationError(w, r, "until must be a valid RFC3339 timestamp")
		return
	}
	if err := h.incidentService.Snooze(incident.ID, until); err != nil {
		if errors.Is(err, services.ErrIncidentResolved) || errors.Is(err, services.ErrIncidentConflict) {
			respondConflict(w, r, err.Error())
			return
		}
		respondValidationError(w, r, err.Error())
		return
	}
	respondJSONOK(w, h.reloadItemIncident(incident))
}

// itemIncident loads the incident attached to the {id} item path parameter.
func (h *OnCallHandler) itemIncident(w http.ResponseWriter, r *http.Request) (*models.Incident, bool) {
	itemID, ok := requireIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	incident, err := h.onCallRepo.GetIncidentForItem(itemID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "Incident")
			return nil, false
		}
		respondInternalError(w, r, err)
		return nil, false
	}
	return incident, true
}

// reloadItemIncident retains responder access only while the incident is
// active and the item still belongs to the team that authorized the action.
func (h *OnCallHandler) reloadItemIncident(incident *models.Incident) itemIncidentResponse {
	updated, err := h.onCallRepo.GetIncidentByID(incident.ID)
	if err != nil {
		return itemIncidentResponse{Incident: incident}
	}
	sameTeam := updated.TeamID != nil && incident.TeamID != nil && *updated.TeamID == *incident.TeamID
	return itemIncidentResponse{Incident: updated, CanRespond: sameTeam && updated.Status != "resolved"}
}

func (h *OnCallHandler) canRespondToIncident(userID int, incident *models.Incident) (bool, error) {
	if incident.TeamID == nil || incident.Status == "resolved" {
		return false, nil
	}
	return h.hasTeamOnCallViewAccess(userID, *incident.TeamID)
}

// requireResponderShip enforces that the caller can respond to the incident:
// a member or admin of the incident's team, or a global team manager. It is
// deliberately independent of item workspace permission.
func (h *OnCallHandler) requireResponderShip(w http.ResponseWriter, r *http.Request, user *models.User, incident *models.Incident) bool {
	allowed, err := h.canRespondToIncident(user.ID, incident)
	if err != nil {
		respondInternalError(w, r, err)
		return false
	}
	if !allowed {
		respondForbidden(w, r)
		return false
	}
	return true
}
