package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
)

// RunnerRegistryService manages remote runner credentials and pool assignment.
type RunnerRegistryService struct {
	repo *repository.RunnerRepository
	now  func() time.Time

	turnMu sync.Mutex
	turns  map[int]*poolTurn
}

// poolTurn is the per-pool claim rotation. lastClaimerID anchors the turn to the
// stable oldest-first runner order, lastPoll records when each live runner last
// asked for work, and advertised holds each runner's self-reported poll
// cadence, which the turn grace follows.
type poolTurn struct {
	lastClaimerID int
	lastPoll      map[int]time.Time
	advertised    map[int]time.Duration
}

func NewRunnerRegistryService(repo *repository.RunnerRepository, now func() time.Time) *RunnerRegistryService {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &RunnerRegistryService{repo: repo, now: now, turns: map[int]*poolTurn{}}
}

const (
	// runnerTurnGrace is the minimum silence before the designated runner is
	// treated as gone and the turn is opened to its peers.
	runnerTurnGrace = 30 * time.Second
	// runnerTurnGracePolls scales that silence to the designated runner's own
	// poll cadence: WSRUNNER_POLL_INTERVAL may exceed runnerTurnGrace, and a
	// slow-but-healthy runner must not have its turn taken between polls.
	runnerTurnGracePolls = 2
	// runnerTurnGraceMax caps the scaled grace so an extreme cadence cannot
	// park a pool for long.
	runnerTurnGraceMax = 5 * time.Minute
	// runnerPollIntervalBounds reject nonsense advertised cadences.
	runnerPollIntervalMin = time.Second
	runnerPollIntervalMax = time.Hour
)

const (
	runnerRegistrationTokenPrefix = "wsrt_"
	runnerCredentialPrefix        = "wsrc_"
	runnerTokenBodyBytes          = 32
)

// ErrInvalidRegistrationToken is returned when a presented registration token
// is malformed, unknown, revoked, or expired.
var ErrInvalidRegistrationToken = errors.New("runner registry: invalid or expired registration token")

// ErrRunnerPoolUnavailable means the token/instance points at a pool that was
// deleted, disabled, or is no longer a runner_pool capability.
var ErrRunnerPoolUnavailable = errors.New("runner registry: runner pool is unavailable")

// ErrRunnerUnauthenticated is returned when a presented runner credential
// does not match an active runner instance.
var ErrRunnerUnauthenticated = errors.New("runner registry: unauthenticated runner")

// MintRegistrationToken returns a single-use pool token whose plaintext is not
// stored. A nonpositive TTL means the token does not expire.
func (s *RunnerRegistryService) MintRegistrationToken(ctx context.Context, poolID int, createdBy *int, description string, ttl time.Duration) (string, *models.RunnerRegistrationToken, error) {
	return s.mintRegistrationToken(ctx, nil, poolID, createdBy, description, ttl)
}

func (s *RunnerRegistryService) MintWorkspaceRegistrationToken(ctx context.Context, workspaceID, poolID int, createdBy *int, description string, ttl time.Duration) (string, *models.RunnerRegistrationToken, error) {
	return s.mintRegistrationToken(ctx, &workspaceID, poolID, createdBy, description, ttl)
}

func (s *RunnerRegistryService) mintRegistrationToken(ctx context.Context, workspaceID *int, poolID int, createdBy *int, description string, ttl time.Duration) (string, *models.RunnerRegistrationToken, error) {
	enabled, err := s.repo.IsEnabledRunnerPool(ctx, poolID)
	if err != nil {
		return "", nil, err
	}
	if !enabled {
		return "", nil, ErrRunnerPoolUnavailable
	}

	full, hash, prefix, err := generateRunnerToken(runnerRegistrationTokenPrefix)
	if err != nil {
		return "", nil, err
	}
	var expiresAt *time.Time
	if ttl > 0 {
		t := s.now().Add(ttl)
		expiresAt = &t
	}
	id, err := s.repo.InsertRegistrationToken(ctx, poolID, workspaceID, hash, prefix, description, createdBy, expiresAt)
	if err != nil {
		return "", nil, err
	}
	return full, &models.RunnerRegistrationToken{
		ID:               id,
		PoolCapabilityID: poolID,
		WorkspaceID:      workspaceID,
		TokenPrefix:      prefix,
		Description:      description,
		CreatedByUserID:  createdBy,
		CreatedAt:        s.now(),
		ExpiresAt:        expiresAt,
	}, nil
}

// Register exchanges a single-use pool token for an instance credential.
func (s *RunnerRegistryService) Register(ctx context.Context, registrationToken, name string) (string, *models.RunnerInstance, error) {
	if !strings.HasPrefix(registrationToken, runnerRegistrationTokenPrefix) {
		return "", nil, ErrInvalidRegistrationToken
	}
	tok, err := s.repo.GetActiveRegistrationTokenByHash(ctx, hashRunnerToken(registrationToken), s.now())
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrInvalidRegistrationToken
	}
	if err != nil {
		return "", nil, fmt.Errorf("register runner: lookup token: %w", err)
	}
	enabled, err := s.repo.IsEnabledRunnerPool(ctx, tok.PoolCapabilityID)
	if err != nil {
		return "", nil, fmt.Errorf("register runner: validate pool: %w", err)
	}
	if !enabled {
		return "", nil, ErrRunnerPoolUnavailable
	}

	consumed, err := s.repo.ConsumeRegistrationToken(ctx, tok.ID, s.now())
	if err != nil {
		return "", nil, fmt.Errorf("register runner: consume token: %w", err)
	}
	if !consumed {
		return "", nil, ErrInvalidRegistrationToken
	}

	cred, credHash, _, err := generateRunnerToken(runnerCredentialPrefix)
	if err != nil {
		return "", nil, err
	}
	now := s.now()
	id, err := s.repo.InsertInstance(ctx, tok.PoolCapabilityID, tok.WorkspaceID, name, credHash, now)
	if err != nil {
		return "", nil, fmt.Errorf("register runner: insert instance: %w", err)
	}
	return cred, &models.RunnerInstance{
		ID:               id,
		PoolCapabilityID: tok.PoolCapabilityID,
		WorkspaceID:      tok.WorkspaceID,
		Name:             name,
		Status:           models.RunnerInstanceStatusActive,
		RegisteredAt:     now,
	}, nil
}

// Authenticate resolves a credential to its active runner instance.
func (s *RunnerRegistryService) Authenticate(ctx context.Context, credential string) (*models.RunnerInstance, error) {
	if !strings.HasPrefix(credential, runnerCredentialPrefix) {
		return nil, ErrRunnerUnauthenticated
	}
	inst, err := s.repo.GetActiveInstanceByCredentialHash(ctx, hashRunnerToken(credential))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRunnerUnauthenticated
	}
	if err != nil {
		return nil, fmt.Errorf("authenticate runner: %w", err)
	}
	return inst, nil
}

func (s *RunnerRegistryService) Heartbeat(ctx context.Context, instanceID int) error {
	return s.repo.TouchHeartbeat(ctx, instanceID, s.now())
}

// ListRegistrationTokens returns every registration token for a pool (active,
// revoked, and expired), newest-first. For the admin lifecycle surface.
func (s *RunnerRegistryService) ListRegistrationTokens(ctx context.Context, poolID int) ([]*models.RunnerRegistrationToken, error) {
	return s.repo.ListRegistrationTokensForPool(ctx, poolID)
}

// ListInstances returns every runner instance registered against a pool
// (active and revoked), newest-first. For the admin lifecycle surface.
func (s *RunnerRegistryService) ListInstances(ctx context.Context, poolID int) ([]*models.RunnerInstance, error) {
	return s.repo.ListInstancesForPool(ctx, poolID)
}

// RevokeRegistrationToken disables a registration token (stops new
// registrations; does not evict already-registered runners).
func (s *RunnerRegistryService) RevokeRegistrationToken(ctx context.Context, id int) error {
	return s.repo.RevokeRegistrationToken(ctx, id, s.now())
}

func (s *RunnerRegistryService) RevokeInstance(ctx context.Context, id int) error {
	return s.repo.RevokeInstance(ctx, id, s.now())
}

func generateRunnerToken(prefix string) (full, hash, displayPrefix string, err error) {
	b := make([]byte, runnerTokenBodyBytes)
	if _, err = rand.Read(b); err != nil {
		return "", "", "", fmt.Errorf("generate runner token: %w", err)
	}
	full = prefix + hex.EncodeToString(b)
	hash = hashRunnerToken(full)
	displayPrefix = full[:len(prefix)+8]
	return full, hash, displayPrefix, nil
}

func hashRunnerToken(full string) string {
	sum := sha256.Sum256([]byte(full))
	return hex.EncodeToString(sum[:])
}

// TurnFor reports whether instanceID may claim the pool's next run. The turn
// belongs to the live runner after the last successful claimer; other callers
// may claim once that runner has stayed silent beyond the grace its own
// advertised poll cadence allows, so a wedged runner cannot strand the queue
// while a slow one keeps its turn. A caller that claims a run reports it
// through TurnHeld, which moves the turn on.
func (s *RunnerRegistryService) TurnFor(ctx context.Context, poolID, instanceID int) (bool, error) {
	freshSince := s.now().Add(-models.RunnerLivenessWindow)
	live, err := s.repo.ListLiveInstancesForPool(ctx, poolID, freshSince)
	if err != nil {
		return false, fmt.Errorf("runner turn: list live: %w", err)
	}
	if len(live) == 0 {
		return false, ErrNoLiveRunner
	}
	now := s.now()
	s.turnMu.Lock()
	turn := s.turnLocked(poolID)
	prunePolls(turn, live)
	designated := designatedRunner(live, turn.lastClaimerID)
	allowed := turnAllowed(designated, instanceID, turn.lastPoll, turnGrace(turn.advertised[designated.ID]), now)
	turn.lastPoll[instanceID] = now
	s.turnMu.Unlock()
	return allowed, nil
}

// AdvertisePollInterval records the claim cadence an instance reports for
// itself. A reconfigured runner overwrites its previous value, so the grace
// follows its new configuration instead of caching the fastest cadence ever
// seen.
func (s *RunnerRegistryService) AdvertisePollInterval(poolID, instanceID int, interval time.Duration) {
	if interval < runnerPollIntervalMin {
		interval = runnerPollIntervalMin
	}
	if interval > runnerPollIntervalMax {
		interval = runnerPollIntervalMax
	}
	s.turnMu.Lock()
	s.turnLocked(poolID).advertised[instanceID] = interval
	s.turnMu.Unlock()
}

func (s *RunnerRegistryService) turnLocked(poolID int) *poolTurn {
	turn := s.turns[poolID]
	if turn == nil {
		turn = &poolTurn{lastPoll: map[int]time.Time{}, advertised: map[int]time.Duration{}}
		s.turns[poolID] = turn
	}
	return turn
}

// turnGrace is the silence that marks the designated runner as gone. It is at
// least runnerTurnGrace and otherwise follows the runner's own poll cadence.
func turnGrace(pollInterval time.Duration) time.Duration {
	grace := runnerTurnGrace
	if scaled := runnerTurnGracePolls * pollInterval; scaled > grace {
		grace = scaled
	}
	if grace > runnerTurnGraceMax {
		grace = runnerTurnGraceMax
	}
	return grace
}

// turnAllowed lets the designated runner claim, or any runner once the
// designated one has been silent for its grace period.
func turnAllowed(designated *models.RunnerInstance, callerID int, lastPoll map[int]time.Time, grace time.Duration, now time.Time) bool {
	return designated.ID == callerID || now.Sub(lastPoll[designated.ID]) >= grace
}

// TurnHeld records that instanceID claimed a run for the pool, moving the turn
// to the next live runner.
func (s *RunnerRegistryService) TurnHeld(poolID, instanceID int) {
	s.turnMu.Lock()
	s.turnLocked(poolID).lastClaimerID = instanceID
	s.turnMu.Unlock()
}

// designatedRunner returns the live runner after lastClaimerID, or the oldest
// live runner when the last claimer is no longer live.
func designatedRunner(live []*models.RunnerInstance, lastClaimerID int) *models.RunnerInstance {
	for i, inst := range live {
		if inst.ID == lastClaimerID {
			return live[(i+1)%len(live)]
		}
	}
	return live[0]
}

// prunePolls drops poll state for runners that are no longer live so the turn
// tracks only the current pool membership.
func prunePolls(turn *poolTurn, live []*models.RunnerInstance) {
	if len(turn.lastPoll) <= len(live) {
		return
	}
	alive := make(map[int]struct{}, len(live))
	for _, inst := range live {
		alive[inst.ID] = struct{}{}
	}
	for id := range turn.lastPoll {
		if _, ok := alive[id]; !ok {
			delete(turn.lastPoll, id)
			delete(turn.advertised, id)
		}
	}
}

// ErrNoLiveRunner is returned by TurnFor when no live runner is registered for
// the pool (none with a heartbeat within the liveness window).
var ErrNoLiveRunner = errors.New("runner registry: no live runner for pool")
