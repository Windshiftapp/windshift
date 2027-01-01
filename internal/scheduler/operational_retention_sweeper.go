package scheduler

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

// Default retention windows for the operational retention sweeper. Operators
// can override them via the system_settings keys below (integer day counts;
// unparsable or non-positive values fall back to these defaults).
const (
	DefaultSchedulerRunsRetentionDays        = 30
	DefaultSCMWebhookDeliveriesRetentionDays = 30
	DefaultAgentRunEventsRetentionDays       = 90

	systemSettingSchedulerRunsRetentionDays        = "scheduler_runs_retention_days"
	systemSettingSCMWebhookDeliveriesRetentionDays = "scm_webhook_deliveries_retention_days"
	systemSettingAgentRunEventsRetentionDays       = "agent_run_events_retention_days"

	operationalRetentionBatchSize = 1000
	maxOperationalRetentionDays   = 36500
)

// OperationalRetentionSweeper prunes append-only operational rows that
// nothing else removes: scheduler run history, SCM webhook delivery records
// (only needed for redelivery dedup) and the event streams of agent runs that
// ended long ago. The agent_runs rows themselves are kept.
//
// Deletes run in batches so the first sweep after an upgrade does not hold
// SQLite's single write lock for long.
type OperationalRetentionSweeper struct {
	db      database.Database
	runRepo *repository.SchedulerRunRepository

	ticker   *time.Ticker
	stopChan chan struct{}
	mu       sync.RWMutex
	running  bool

	interval time.Duration
}

// NewOperationalRetentionSweeper builds a sweeper with daily ticks. Callers
// wire Start/Stop into the same lifecycle as the other in-process schedulers.
func NewOperationalRetentionSweeper(db database.Database) *OperationalRetentionSweeper {
	return &OperationalRetentionSweeper{
		db:       db,
		runRepo:  repository.NewSchedulerRunRepository(db),
		interval: 24 * time.Hour,
		stopChan: make(chan struct{}),
	}
}

// Start begins the daily sweep loop. Safe to call multiple times — second
// call is a no-op.
func (s *OperationalRetentionSweeper) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return
	}
	s.ticker = time.NewTicker(s.interval)
	s.stopChan = make(chan struct{})
	s.running = true
	slog.Info("starting operational retention sweeper", "interval", s.interval)
	go s.loop(s.ticker, s.stopChan)
}

// Stop halts the sweeper. Safe to call multiple times.
func (s *OperationalRetentionSweeper) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return
	}
	s.running = false
	if s.ticker != nil {
		s.ticker.Stop()
		s.ticker = nil
	}
	close(s.stopChan)
	slog.Info("operational retention sweeper stopped")
}

func (s *OperationalRetentionSweeper) loop(ticker *time.Ticker, stopChan <-chan struct{}) {
	s.tick()
	for {
		select {
		case <-ticker.C:
			s.tick()
		case <-stopChan:
			return
		}
	}
}

func (s *OperationalRetentionSweeper) tick() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	start := time.Now()
	var runErr error
	items := 0
	defer recordSchedulerRun(s.runRepo, "operational_retention", start, &items, &runErr, time.Now)

	runDays := readRetentionDaysSetting(ctx, s.db, systemSettingSchedulerRunsRetentionDays, DefaultSchedulerRunsRetentionDays)
	deliveryDays := readRetentionDaysSetting(ctx, s.db, systemSettingSCMWebhookDeliveriesRetentionDays, DefaultSCMWebhookDeliveriesRetentionDays)
	eventDays := readRetentionDaysSetting(ctx, s.db, systemSettingAgentRunEventsRetentionDays, DefaultAgentRunEventsRetentionDays)

	deletedRuns, err := s.deleteBatched(ctx, `
		DELETE FROM scheduler_runs WHERE id IN (
			SELECT id FROM scheduler_runs WHERE started_at < ? LIMIT ?
		)
	`, retentionCutoff(runDays))
	items += int(deletedRuns)
	if err != nil {
		err = fmt.Errorf("purge scheduler runs: %w", err)
		slog.Error("operational retention sweeper: scheduler run purge failed", "error", err)
		runErr = errors.Join(runErr, err)
	}

	deletedDeliveries, err := s.deleteBatched(ctx, `
		DELETE FROM scm_webhook_deliveries WHERE id IN (
			SELECT id FROM scm_webhook_deliveries WHERE created_at < ? LIMIT ?
		)
	`, retentionCutoff(deliveryDays))
	items += int(deletedDeliveries)
	if err != nil {
		err = fmt.Errorf("purge SCM webhook deliveries: %w", err)
		slog.Error("operational retention sweeper: SCM webhook delivery purge failed", "error", err)
		runErr = errors.Join(runErr, err)
	}

	deletedEvents, err := s.deleteBatched(ctx, `
		DELETE FROM agent_run_events WHERE id IN (
			SELECT e.id FROM agent_run_events e
			JOIN agent_runs r ON r.id = e.run_id
			WHERE r.status IN (?, ?, ?, ?) AND r.ended_at < ?
			LIMIT ?
		)
	`, models.AgentRunStatusSucceeded, models.AgentRunStatusFailed,
		models.AgentRunStatusCanceled, models.AgentRunStatusKilled, retentionCutoff(eventDays))
	items += int(deletedEvents)
	if err != nil {
		err = fmt.Errorf("purge agent run events: %w", err)
		slog.Error("operational retention sweeper: agent run event purge failed", "error", err)
		runErr = errors.Join(runErr, err)
	}

	if items > 0 {
		slog.Info("operational retention sweeper: pruned operational rows",
			"scheduler_runs", deletedRuns, "scm_webhook_deliveries", deletedDeliveries,
			"agent_run_events", deletedEvents, "scheduler_runs_retention_days", runDays,
			"scm_webhook_deliveries_retention_days", deliveryDays,
			"agent_run_events_retention_days", eventDays)
	}
}

// deleteBatched runs query (whose last placeholder is the batch LIMIT) until
// a batch deletes fewer rows than the batch size. Returns the total deleted.
func (s *OperationalRetentionSweeper) deleteBatched(ctx context.Context, query string, args ...any) (int64, error) {
	args = append(args, operationalRetentionBatchSize)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		res, err := s.db.ExecWriteContext(ctx, query, args...)
		if err != nil {
			return total, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return total, err
		}
		total += n
		if n < operationalRetentionBatchSize {
			return total, nil
		}
	}
}

// retentionCutoff caps days so a huge "keep forever" value stays a valid
// PostgreSQL timestamp.
func retentionCutoff(days int) time.Time {
	return time.Now().AddDate(0, 0, -min(days, maxOperationalRetentionDays))
}
