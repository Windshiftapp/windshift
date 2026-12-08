package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
)

// E2BRunState is the controller's record of one sandbox-backed run.
type E2BRunState struct {
	RunID             int
	SandboxID         string
	PID               int
	TaskSent          bool
	SandboxCreatedAt  *time.Time
	StartedAt         *time.Time
	CancelRequestedAt *time.Time
	ContainerID       string
}

// E2BRepository stores the controller lease, pool API keys, and per-run sandbox state.
type E2BRepository struct {
	db database.Database
}

func NewE2BRepository(db database.Database) *E2BRepository {
	return &E2BRepository{db: db}
}

// TryLease claims or renews the single controller lease for owner until the deadline.
// It returns false when another live owner holds the lease.
func (r *E2BRepository) TryLease(ctx context.Context, owner string, now, until time.Time) (bool, error) {
	res, err := r.db.ExecWriteContext(ctx, `
		INSERT INTO e2b_controller_lease (id, owner, lease_until)
		VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			owner = excluded.owner,
			lease_until = excluded.lease_until
		WHERE e2b_controller_lease.lease_until IS NULL
		   OR e2b_controller_lease.lease_until < ?
		   OR e2b_controller_lease.owner = excluded.owner
	`, owner, until, now)
	if err != nil {
		return false, fmt.Errorf("e2b lease: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("e2b lease rows: %w", err)
	}
	return n > 0, nil
}

// ReleaseLease clears the lease when owner still holds it.
func (r *E2BRepository) ReleaseLease(ctx context.Context, owner string) error {
	_, err := r.db.ExecWriteContext(ctx, `
		UPDATE e2b_controller_lease
		SET owner = '', lease_until = NULL
		WHERE id = 1 AND owner = ?
	`, owner)
	if err != nil {
		return fmt.Errorf("e2b release lease: %w", err)
	}
	return nil
}

// LeaseFresh reports whether any owner holds an unexpired lease.
func (r *E2BRepository) LeaseFresh(ctx context.Context, now time.Time) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM e2b_controller_lease
		WHERE id = 1 AND owner <> '' AND lease_until IS NOT NULL AND lease_until >= ?
	`, now).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("e2b lease fresh: %w", err)
	}
	return n == 1, nil
}

// LeaseHeld reports whether owner holds an unexpired lease.
func (r *E2BRepository) LeaseHeld(ctx context.Context, owner string, now time.Time) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM e2b_controller_lease
		WHERE id = 1 AND owner = ? AND lease_until IS NOT NULL AND lease_until >= ?
	`, owner, now).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("e2b lease held: %w", err)
	}
	return n == 1, nil
}

// SetAPIKey stores the encrypted pool API key.
func (r *E2BRepository) SetAPIKey(ctx context.Context, capabilityID int, ciphertext string, now time.Time) error {
	_, err := r.db.ExecWriteContext(ctx, `
		INSERT INTO runner_pool_secrets (capability_id, api_key_encrypted, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(capability_id) DO UPDATE SET
			api_key_encrypted = excluded.api_key_encrypted,
			updated_at = excluded.updated_at
	`, capabilityID, ciphertext, now)
	if err != nil {
		return fmt.Errorf("e2b set api key: %w", err)
	}
	return nil
}

// APIKeyCiphertext returns the stored ciphertext. The second result is false when none is stored.
func (r *E2BRepository) APIKeyCiphertext(ctx context.Context, capabilityID int) (string, bool, error) {
	var ciphertext string
	err := r.db.QueryRowContext(ctx, `
		SELECT api_key_encrypted FROM runner_pool_secrets WHERE capability_id = ?
	`, capabilityID).Scan(&ciphertext)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("e2b api key: %w", err)
	}
	return ciphertext, ciphertext != "", nil
}

// SetPoolError records the latest provider error for diagnostics. An empty message clears it.
func (r *E2BRepository) SetPoolError(ctx context.Context, capabilityID int, message string, now time.Time) error {
	_, err := r.db.ExecWriteContext(ctx, `
		INSERT INTO e2b_pool_status (capability_id, last_error, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(capability_id) DO UPDATE SET
			last_error = excluded.last_error,
			updated_at = excluded.updated_at
	`, capabilityID, message, now)
	if err != nil {
		return fmt.Errorf("e2b pool error: %w", err)
	}
	return nil
}

// PoolError returns the latest provider error for a pool.
func (r *E2BRepository) PoolError(ctx context.Context, capabilityID int) (string, error) {
	var message string
	err := r.db.QueryRowContext(ctx, `
		SELECT last_error FROM e2b_pool_status WHERE capability_id = ?
	`, capabilityID).Scan(&message)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("e2b pool error: %w", err)
	}
	return message, nil
}

// ClaimQueued marks the oldest queued run in the pool as running and opens its E2B state row.
// runner_id stays null. A concurrent claim loses the status compare-and-swap and returns nil.
func (r *E2BRepository) ClaimQueued(ctx context.Context, poolID int, now time.Time) (*models.AgentRun, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("e2b claim begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var id int
	err = tx.QueryRowContext(ctx, `
		SELECT ar.id
		FROM agent_runs ar
		JOIN action_capabilities ac ON ac.id = ar.target_pool_id
		WHERE ar.status = ?
		  AND ar.target_pool_id = ?
		  AND ac.capability_type = ?
		  AND ac.is_enabled = true
		  AND (
			ac.applies_to_all_workspaces = true
			OR EXISTS (
				SELECT 1 FROM action_capability_workspaces acw
				WHERE acw.capability_id = ac.id AND acw.workspace_id = ar.workspace_id
			)
		  )
		ORDER BY ar.queued_at ASC
		LIMIT 1
	`, models.AgentRunStatusQueued, poolID, models.CapabilityRunnerPool).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("e2b claim select: %w", err)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE agent_runs
		SET status = ?, runner_id = NULL, started_at = ?, updated_at = ?
		WHERE id = ? AND status = ?
	`, models.AgentRunStatusRunning, now, now, id, models.AgentRunStatusQueued)
	if err != nil {
		return nil, fmt.Errorf("e2b claim update: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("e2b claim rows: %w", err)
	}
	if n != 1 {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO e2b_run_state (run_id, task_sent) VALUES (?, ?)
	`, id, false); err != nil {
		return nil, fmt.Errorf("e2b claim state: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("e2b claim commit: %w", err)
	}
	return &models.AgentRun{ID: id, TargetPoolID: &poolID, Status: models.AgentRunStatusRunning, StartedAt: &now}, nil
}

// ReleaseClaim returns a claimed run whose sandbox was never created to the
// queue, so a transient provider failure preserves the work for a later tick
// instead of failing it. The partial sandbox state and container id are cleared
// and the run re-queues at the tail.
func (r *E2BRepository) ReleaseClaim(ctx context.Context, owner string, runID int, now time.Time) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("e2b release begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		UPDATE agent_runs
		SET status = ?, queued_at = ?, started_at = NULL, container_id = NULL, updated_at = ?
		WHERE id = ? AND status = ?
		  AND EXISTS (
			SELECT 1 FROM e2b_controller_lease
			WHERE id = 1 AND owner = ? AND lease_until IS NOT NULL AND lease_until >= ?
		  )
	`, models.AgentRunStatusQueued, now, now, runID, models.AgentRunStatusRunning, owner, now)
	if err != nil {
		return false, fmt.Errorf("e2b release update: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("e2b release rows: %w", err)
	}
	if n == 0 {
		// The lease moved on (or the run is no longer running); the current
		// owner is responsible for the run, so leave it untouched.
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM e2b_run_state WHERE run_id = ?`, runID); err != nil {
		return false, fmt.Errorf("e2b release state: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("e2b release commit: %w", err)
	}
	return true, nil
}

// ListRunning returns running runs for one pool, including sandbox state when present.
func (r *E2BRepository) ListRunning(ctx context.Context, poolID int) ([]E2BRunState, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT ar.id, ar.started_at, ar.cancel_requested_at, ar.container_id,
		       s.sandbox_id, s.pid, s.task_sent, s.sandbox_created_at
		FROM agent_runs ar
		LEFT JOIN e2b_run_state s ON s.run_id = ar.id
		WHERE ar.status = ? AND ar.target_pool_id = ?
		ORDER BY ar.id
	`, models.AgentRunStatusRunning, poolID)
	if err != nil {
		return nil, fmt.Errorf("e2b list running: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []E2BRunState
	for rows.Next() {
		var state E2BRunState
		var started, cancel, created sql.NullTime
		var container, sandbox sql.NullString
		var pid sql.NullInt64
		var taskSent sql.NullBool
		if err := rows.Scan(&state.RunID, &started, &cancel, &container, &sandbox, &pid, &taskSent, &created); err != nil {
			return nil, fmt.Errorf("e2b scan running: %w", err)
		}
		if started.Valid {
			t := started.Time
			state.StartedAt = &t
		}
		if cancel.Valid {
			t := cancel.Time
			state.CancelRequestedAt = &t
		}
		if created.Valid {
			t := created.Time
			state.SandboxCreatedAt = &t
		}
		state.ContainerID = container.String
		state.SandboxID = sandbox.String
		if state.SandboxID == "" {
			state.SandboxID = state.ContainerID
		}
		if pid.Valid {
			state.PID = int(pid.Int64)
		}
		state.TaskSent = taskSent.Valid && taskSent.Bool
		out = append(out, state)
	}
	return out, rows.Err()
}

// RunState loads the controller row for one run. A missing row returns a zero value.
func (r *E2BRepository) RunState(ctx context.Context, runID int) (E2BRunState, error) {
	var state E2BRunState
	var created sql.NullTime
	var sandbox sql.NullString
	var pid sql.NullInt64
	var taskSent sql.NullBool
	err := r.db.QueryRowContext(ctx, `
		SELECT run_id, sandbox_id, pid, task_sent, sandbox_created_at
		FROM e2b_run_state WHERE run_id = ?
	`, runID).Scan(&state.RunID, &sandbox, &pid, &taskSent, &created)
	if err == sql.ErrNoRows {
		state.RunID = runID
		return state, nil
	}
	if err != nil {
		return E2BRunState{}, fmt.Errorf("e2b run state: %w", err)
	}
	state.SandboxID = sandbox.String
	if pid.Valid {
		state.PID = int(pid.Int64)
	}
	state.TaskSent = taskSent.Valid && taskSent.Bool
	if created.Valid {
		t := created.Time
		state.SandboxCreatedAt = &t
	}
	return state, nil
}

// SetSandbox records the provider sandbox id once.
func (r *E2BRepository) SetSandbox(ctx context.Context, runID int, sandboxID string, now time.Time) error {
	res, err := r.db.ExecWriteContext(ctx, `
		UPDATE e2b_run_state
		SET sandbox_id = ?, sandbox_created_at = ?
		WHERE run_id = ? AND (sandbox_id IS NULL OR sandbox_id = '')
	`, sandboxID, now, runID)
	if err != nil {
		return fmt.Errorf("e2b set sandbox: %w", err)
	}
	if _, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("e2b set sandbox rows: %w", err)
	}
	return nil
}

// SetRunToken persists the encrypted run token so a controller reattaching
// after a failover can reuse the exact token the running agent holds. The
// broker accepts only the run's current token, so a fresh mint would lock the
// agent out of its git and LLM proxies.
func (r *E2BRepository) SetRunToken(ctx context.Context, runID int, ciphertext string, now time.Time) error {
	_, err := r.db.ExecWriteContext(ctx, `
		UPDATE e2b_run_state SET run_token_encrypted = ?, sandbox_created_at = COALESCE(sandbox_created_at, ?) WHERE run_id = ?
	`, ciphertext, now, runID)
	if err != nil {
		return fmt.Errorf("e2b set run token: %w", err)
	}
	return nil
}

// RunTokenCiphertext returns the persisted encrypted run token, if any.
func (r *E2BRepository) RunTokenCiphertext(ctx context.Context, runID int) (ciphertext string, ok bool, err error) {
	var cipher sql.NullString
	err = r.db.QueryRowContext(ctx, `
		SELECT run_token_encrypted FROM e2b_run_state WHERE run_id = ?
	`, runID).Scan(&cipher)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("e2b run token: %w", err)
	}
	if !cipher.Valid || cipher.String == "" {
		return "", false, nil
	}
	return cipher.String, true, nil
}

// SetCreationID records the unique id for a run's create attempt before the
// provider call, so a retry is idempotent and an ambiguous create can be
// reconciled across installations (a numeric run id is not unique).
func (r *E2BRepository) SetCreationID(ctx context.Context, runID int, creationID string, now time.Time) error {
	_, err := r.db.ExecWriteContext(ctx, `
		UPDATE e2b_run_state
		SET creation_id = COALESCE(creation_id, ?), sandbox_created_at = COALESCE(sandbox_created_at, ?)
		WHERE run_id = ?
	`, creationID, now, runID)
	if err != nil {
		return fmt.Errorf("e2b set creation id: %w", err)
	}
	return nil
}

// CreationID returns the run's create-attempt id, if one was recorded.
func (r *E2BRepository) CreationID(ctx context.Context, runID int) (creationID string, ok bool, err error) {
	var id sql.NullString
	err = r.db.QueryRowContext(ctx, `SELECT creation_id FROM e2b_run_state WHERE run_id = ?`, runID).Scan(&id)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("e2b creation id: %w", err)
	}
	if !id.Valid || id.String == "" {
		return "", false, nil
	}
	return id.String, true, nil
}

// SetPID records the agent process id once.
func (r *E2BRepository) SetPID(ctx context.Context, runID, pid int) error {
	_, err := r.db.ExecWriteContext(ctx, `
		UPDATE e2b_run_state SET pid = ? WHERE run_id = ? AND (pid IS NULL OR pid = 0)
	`, pid, runID)
	if err != nil {
		return fmt.Errorf("e2b set pid: %w", err)
	}
	return nil
}

// MarkTaskSent records that the prompt line was written. It returns false when
// another caller already recorded the write.
func (r *E2BRepository) MarkTaskSent(ctx context.Context, runID int) (bool, error) {
	res, err := r.db.ExecWriteContext(ctx, `
		UPDATE e2b_run_state SET task_sent = ? WHERE run_id = ? AND task_sent = ?
	`, true, runID, false)
	if err != nil {
		return false, fmt.Errorf("e2b mark task sent: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("e2b mark task sent rows: %w", err)
	}
	return n == 1, nil
}

// SandboxIDs lists sandbox ids for running runs in the pool.
func (r *E2BRepository) SandboxIDs(ctx context.Context, poolID int) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT COALESCE(NULLIF(s.sandbox_id, ''), ar.container_id)
		FROM agent_runs ar
		LEFT JOIN e2b_run_state s ON s.run_id = ar.id
		WHERE ar.status = ? AND ar.target_pool_id = ?
		  AND COALESCE(NULLIF(s.sandbox_id, ''), ar.container_id, '') <> ''
		ORDER BY ar.id
	`, models.AgentRunStatusRunning, poolID)
	if err != nil {
		return nil, fmt.Errorf("e2b sandbox ids: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// PendingDelete is a sandbox the provider refused to delete. It is retried
// until the provider confirms deletion, so it survives a restart or a leader
// change instead of leaking until the sandbox TTL.
type PendingDelete struct {
	SandboxID    string
	CapabilityID int
	RunID        int
	Attempts     int
	LastError    string
}

// AddPendingDelete records a failed sandbox delete, bumping the attempt count
// when the sandbox is already pending.
func (r *E2BRepository) AddPendingDelete(ctx context.Context, sandboxID string, capabilityID, runID int, lastError string, now time.Time) error {
	_, err := r.db.ExecWriteContext(ctx, `
		INSERT INTO e2b_pending_delete (sandbox_id, capability_id, run_id, attempts, last_error, created_at, updated_at)
		VALUES (?, ?, ?, 1, ?, ?, ?)
		ON CONFLICT(sandbox_id) DO UPDATE SET
			attempts = e2b_pending_delete.attempts + 1,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at
	`, sandboxID, capabilityID, runID, lastError, now, now)
	if err != nil {
		return fmt.Errorf("e2b add pending delete: %w", err)
	}
	return nil
}

// ListPendingDeletes returns sandboxes still awaiting provider deletion.
func (r *E2BRepository) ListPendingDeletes(ctx context.Context) ([]PendingDelete, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT sandbox_id, capability_id, run_id, attempts, last_error
		FROM e2b_pending_delete
		ORDER BY updated_at
	`)
	if err != nil {
		return nil, fmt.Errorf("e2b pending deletes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PendingDelete
	for rows.Next() {
		var p PendingDelete
		if err := rows.Scan(&p.SandboxID, &p.CapabilityID, &p.RunID, &p.Attempts, &p.LastError); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// RecordPendingDeleteAttempt bumps a pending delete after another failed try.
func (r *E2BRepository) RecordPendingDeleteAttempt(ctx context.Context, sandboxID, lastError string, now time.Time) error {
	_, err := r.db.ExecWriteContext(ctx, `
		UPDATE e2b_pending_delete
		SET attempts = attempts + 1, last_error = ?, updated_at = ?
		WHERE sandbox_id = ?
	`, lastError, now, sandboxID)
	if err != nil {
		return fmt.Errorf("e2b pending delete attempt: %w", err)
	}
	return nil
}

// DeletePendingDelete clears a sandbox once the provider confirms deletion.
func (r *E2BRepository) DeletePendingDelete(ctx context.Context, sandboxID string) error {
	_, err := r.db.ExecWriteContext(ctx, `DELETE FROM e2b_pending_delete WHERE sandbox_id = ?`, sandboxID)
	if err != nil {
		return fmt.Errorf("e2b delete pending delete: %w", err)
	}
	return nil
}
