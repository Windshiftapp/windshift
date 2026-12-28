package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"windshift/internal/e2b"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/sso"
)

var errE2BLeaseLost = errors.New("lost e2b controller lease")

// errE2BCreateInconclusive means a sandbox create may have succeeded but the
// controller could not confirm it. The run is left for a later tick so a
// duplicate sandbox is not created.
var errE2BCreateInconclusive = errors.New("sandbox create outcome unknown")

const (
	e2bLeaseTTL     = 30 * time.Second
	e2bRenewEvery   = 10 * time.Second
	e2bRefreshEvery = 45 * time.Second
	// e2bDeleteTimeout bounds one sandbox delete so a stalled provider call
	// cannot block the leader loop or a shutdown.
	e2bDeleteTimeout = 15 * time.Second
	// E2BPoolKeyInfo separates pool API keys from other secrets derived from SSO_SECRET.
	E2BPoolKeyInfo = "windshift-e2b-pool-key-v1" //nolint:gosec // G101: HKDF domain-separation label, not a credential
	// E2BRunTokenKeyInfo separates persisted run tokens from pool API keys.
	E2BRunTokenKeyInfo = "windshift-e2b-run-token-v1" //nolint:gosec // G101: HKDF domain-separation label, not a credential
)

// E2BController runs every e2b runner pool inside this process.
type E2BController struct {
	runs    *repository.AgentRunRepository
	store   *repository.E2BRepository
	caps    *repository.ActionRepository
	runSvc  *RunService
	keys    *sso.SecretEncryption
	runKeys *sso.SecretEncryption
	baseURL string
	owner   string
	client  func(apiBase, sandboxBase, apiKey string) *e2b.Client
	now     func() time.Time

	stopCh       chan struct{}
	wg           sync.WaitGroup
	mu           sync.Mutex
	active       map[int]struct{}
	opened       map[int]string
	leaderCtx    context.Context
	leaderCancel context.CancelFunc
	shuttingDown atomic.Bool
	retrying     atomic.Bool
}

// NewE2BController builds the in-process sandbox controller. baseURL is the
// browser-visible installation URL, without the /api suffix.
func NewE2BController(runs *repository.AgentRunRepository, store *repository.E2BRepository, caps *repository.ActionRepository, runSvc *RunService, sessionSecret, baseURL string) *E2BController {
	return &E2BController{
		runs:    runs,
		store:   store,
		caps:    caps,
		runSvc:  runSvc,
		keys:    sso.NewSecretEncryptionWithInfo(sessionSecret, E2BPoolKeyInfo),
		runKeys: sso.NewSecretEncryptionWithInfo(sessionSecret, E2BRunTokenKeyInfo),
		baseURL: strings.TrimRight(baseURL, "/"),
		owner:   e2bOwner(),
		client: func(apiBase, sandboxBase, apiKey string) *e2b.Client {
			return &e2b.Client{APIBase: apiBase, SandboxBase: sandboxBase, APIKey: apiKey}
		},
		now:    func() time.Time { return time.Now().UTC() },
		stopCh: make(chan struct{}),
		active: map[int]struct{}{},
		opened: map[int]string{},
	}
}

// E2BQueueWarning is the stall message for an e2b pool. handled is false for docker pools.
// An empty message means a leader is holding the lease and the last provider call succeeded.
func E2BQueueWarning(ctx context.Context, caps *repository.ActionRepository, store *repository.E2BRepository, poolID int, now time.Time) (message string, handled bool, err error) {
	capRow, err := caps.GetCapabilityByID(poolID)
	if err != nil || capRow == nil || capRow.CapabilityType != models.CapabilityRunnerPool {
		return "", false, nil //nolint:nilerr // unreadable or non-runner-pool capability is not handled here
	}
	var cfg models.RunnerPoolConfig
	if err := json.Unmarshal([]byte(capRow.Config), &cfg); err != nil || !cfg.IsE2B() {
		return "", false, nil //nolint:nilerr // an unreadable or docker pool config has no E2B warning
	}
	fresh, err := store.LeaseFresh(ctx, now)
	if err != nil {
		return "", true, err
	}
	last, err := store.PoolError(ctx, poolID)
	if err != nil {
		return "", true, err
	}
	if fresh && last == "" {
		return "", true, nil
	}
	message = "queued without an E2B controller lease"
	if fresh {
		message = "E2B pool last provider error: see runner pool diagnostics"
	}
	payload, err := json.Marshal(map[string]any{"message": message, "target_pool_id": poolID, "leader": fresh})
	if err != nil {
		return "", true, err
	}
	return string(payload), true, nil
}

func e2bOwner() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("e2b-%d", os.Getpid())
	}
	return hex.EncodeToString(buf)
}

// Start begins the leader loop. It is safe to call once.
func (c *E2BController) Start() {
	c.wg.Add(1)
	go c.loop()
	slog.Info("e2b controller started", "owner", c.owner)
}

// Stop releases the lease. Runs this process is still driving fail, and the
// sandboxes it created are destroyed.
func (c *E2BController) Stop(ctx context.Context) {
	c.shuttingDown.Store(true)
	select {
	case <-c.stopCh:
	default:
		close(c.stopCh)
	}
	c.mu.Lock()
	if c.leaderCancel != nil {
		c.leaderCancel()
	}
	c.mu.Unlock()
	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		slog.Warn("e2b controller stop timed out", "error", ctx.Err())
	}
	retryCtx, cancelRetry := context.WithTimeout(ctx, e2bDeleteTimeout)
	c.retryPendingDeletes(retryCtx)
	cancelRetry()
	if err := c.store.ReleaseLease(context.Background(), c.owner); err != nil {
		slog.Warn("e2b controller release lease", "error", err)
	}
}

// LeaderHeld reports whether this process currently owns the lease.
func (c *E2BController) LeaderHeld(ctx context.Context) bool {
	ok, err := c.store.LeaseHeld(ctx, c.owner, c.now())
	return err == nil && ok
}

func (c *E2BController) loop() {
	defer c.wg.Done()
	ticker := time.NewTicker(e2bRenewEvery)
	defer ticker.Stop()
	c.tick()
	for {
		select {
		case <-c.stopCh:
			return
		case <-ticker.C:
			c.tick()
		}
	}
}

func (c *E2BController) tick() {
	ctx := context.Background()
	now := c.now()
	ok, err := c.store.TryLease(ctx, c.owner, now, now.Add(e2bLeaseTTL))
	if err != nil {
		slog.Warn("e2b controller lease", "error", err)
		return
	}
	if !ok {
		c.dropLeadership()
		return
	}
	leaderCtx := c.holdLeadership()
	pools, err := c.e2bPools(ctx)
	if err != nil {
		slog.Warn("e2b controller list pools", "error", err)
		return
	}
	for _, pool := range pools {
		c.reconcilePool(leaderCtx, pool)
	}
	c.startDeleteRetries(leaderCtx)
}

// startDeleteRetries runs retained sandbox deletes off the lease-renewal loop,
// so a stalled provider call cannot delay dispatch for every pool. At most one
// pass runs at a time.
func (c *E2BController) startDeleteRetries(ctx context.Context) {
	if !c.retrying.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer c.retrying.Store(false)
		c.retryPendingDeletes(ctx)
	}()
}

func (c *E2BController) holdLeadership() context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.leaderCtx != nil {
		return c.leaderCtx
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.leaderCtx = ctx
	c.leaderCancel = cancel
	return ctx
}

func (c *E2BController) dropLeadership() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.shuttingDown.Load() || c.leaderCancel == nil {
		return
	}
	c.leaderCancel()
	c.leaderCancel = nil
	c.leaderCtx = nil
}

type e2bPool struct {
	capability *models.ActionCapability
	config     models.RunnerPoolConfig
	apiKey     string
}

func (c *E2BController) e2bPools(ctx context.Context) ([]e2bPool, error) {
	caps, err := c.caps.ListCapabilities()
	if err != nil {
		return nil, err
	}
	var pools []e2bPool
	for _, cap := range caps {
		if cap.CapabilityType != models.CapabilityRunnerPool || !cap.IsEnabled {
			continue
		}
		var cfg models.RunnerPoolConfig
		if err := json.Unmarshal([]byte(cap.Config), &cfg); err != nil || !cfg.IsE2B() {
			continue
		}
		cipher, ok, err := c.store.APIKeyCiphertext(ctx, cap.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			_ = c.store.SetPoolError(ctx, cap.ID, "API key is not configured", c.now())
			continue
		}
		key, err := c.keys.Decrypt(cipher)
		if err != nil {
			_ = c.store.SetPoolError(ctx, cap.ID, "API key cannot be decrypted", c.now())
			continue
		}
		pools = append(pools, e2bPool{capability: cap, config: cfg, apiKey: key})
	}
	return pools, nil
}

func (c *E2BController) reconcilePool(ctx context.Context, pool e2bPool) {
	running, err := c.store.ListRunning(ctx, pool.capability.ID)
	if err != nil {
		slog.Warn("e2b controller list running", "pool_id", pool.capability.ID, "error", err)
		return
	}
	for _, row := range running {
		c.track(ctx, pool, row.RunID)
	}
	count, err := c.runs.CountRunningForPool(ctx, pool.capability.ID)
	if err != nil {
		return
	}
	limit := pool.config.MaxConcurrentRuns
	for limit <= 0 || count < limit {
		if ctx.Err() != nil {
			return
		}
		claimed, err := c.store.ClaimQueued(ctx, pool.capability.ID, c.now())
		if err != nil {
			slog.Warn("e2b controller claim", "pool_id", pool.capability.ID, "error", err)
			return
		}
		if claimed == nil {
			return
		}
		count++
		c.track(ctx, pool, claimed.ID)
		if limit > 0 && count >= limit {
			return
		}
	}
}

func (c *E2BController) track(ctx context.Context, pool e2bPool, runID int) {
	c.mu.Lock()
	if _, ok := c.active[runID]; ok {
		c.mu.Unlock()
		return
	}
	c.active[runID] = struct{}{}
	c.mu.Unlock()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer c.untrack(runID)
		c.supervise(ctx, pool, runID)
	}()
}

func (c *E2BController) untrack(runID int) {
	c.mu.Lock()
	delete(c.active, runID)
	c.mu.Unlock()
}

func (c *E2BController) supervise(ctx context.Context, pool e2bPool, runID int) {
	run, err := c.runs.Get(ctx, runID)
	if err != nil || run == nil {
		return
	}
	if run.Status != models.AgentRunStatusRunning {
		return
	}
	client := c.client(pool.config.APIBaseURL, pool.config.SandboxBaseURL, pool.apiKey)
	state, err := c.store.RunState(ctx, runID)
	if err != nil {
		c.fail(ctx, client, run, "", fmt.Sprintf("load sandbox state: %v", err))
		return
	}
	sandboxID := state.SandboxID
	createdHere := false
	if sandboxID == "" {
		sandboxID = run.ContainerID
	}
	reattached := sandboxID != ""
	apiBase, allowHost, err := e2bPublicAPI(c.baseURL)
	if err != nil {
		c.fail(ctx, client, run, sandboxID, err.Error())
		return
	}
	if !c.fence(ctx) {
		return
	}
	// A reattached sandbox already holds the run token, so resolving the claim
	// without minting keeps the running agent's broker grants intact.
	var spec JobSpec
	if reattached {
		spec, err = c.runSvc.ReattachRemoteClaim(ctx, run, c.loadRunToken(ctx, run.ID))
	} else {
		spec, err = c.runSvc.PrepareRemoteClaim(ctx, run)
	}
	if err != nil {
		c.fail(ctx, client, run, sandboxID, err.Error())
		return
	}
	// Persist the minted token so a controller that reattaches after a
	// failover reuses the exact token the running agent holds.
	if !reattached && spec.Env["WS_TOKEN"] != "" {
		c.saveRunToken(ctx, run.ID, spec.Env["WS_TOKEN"])
	}
	if spec.Env == nil {
		spec.Env = map[string]string{}
	}
	if err := retargetSandboxAPI(spec.Env, apiBase); err != nil {
		c.fail(ctx, client, run, sandboxID, err.Error())
		return
	}
	deadline := runDeadline(run, pool.config, c.now())
	if sandboxID == "" {
		id, err := c.createSandbox(ctx, client, pool, run, allowHost, deadline)
		if err != nil {
			// A lost lease is not a provider failure: the new leader owns the
			// run, so do not requeue or fail it here.
			if errors.Is(err, errE2BLeaseLost) {
				return
			}
			// An inconclusive create may have succeeded; a later tick reconciles
			// it rather than risking a duplicate sandbox.
			if errors.Is(err, errE2BCreateInconclusive) {
				return
			}
			if e2b.Retryable(err) {
				c.requeue(ctx, run, err)
				return
			}
			c.stopRun(ctx, client, run, "", false, err)
			return
		}
		sandboxID = id
		createdHere = true
		c.rememberOpened(runID, sandboxID)
	}
	sb := e2b.Sandbox{ID: sandboxID, APIBase: pool.config.APIBaseURL}
	if !createdHere {
		connected, err := c.connectSandbox(ctx, client, sb, deadline)
		if err != nil {
			c.stopRun(ctx, client, run, sandboxID, createdHere, err)
			return
		}
		sb = connected
	} else {
		fresh, err := client.Connect(ctx, sandboxID, remaining(deadline, c.now()))
		if err == nil {
			sb = fresh
		}
	}
	if ctx.Err() != nil {
		c.onCancel(client, run, sandboxID, createdHere)
		return
	}
	repos, err := c.checkout(ctx, client, sb, spec, run.ID, apiBase)
	if err != nil {
		c.stopRun(ctx, client, run, sandboxID, createdHere, err)
		return
	}
	// A cancel that arrived during checkout must not start the agent.
	if canceled, _ := c.runs.CancelRequested(ctx, run.ID); canceled {
		c.finalizeCanceled(ctx, client, run, sandboxID)
		return
	}
	result, err := c.driveAgent(ctx, client, sb, spec, run, pool, repos, state)
	if err != nil {
		c.stopRun(ctx, client, run, sandboxID, createdHere, err)
		return
	}
	if result.Status == models.AgentRunStatusSucceeded && len(repos) > 0 {
		if canceled, _ := c.runs.CancelRequested(ctx, run.ID); canceled {
			// A cancel during the run must not publish partial work.
			result = RunnerResult{Status: models.AgentRunStatusCanceled, Error: "canceled"}
		} else {
			pushed, err := c.push(ctx, client, sb, spec.Env, repos)
			if err != nil {
				c.stopRun(ctx, client, run, sandboxID, createdHere, err)
				return
			}
			result.Repos = pushed
		}
	}
	if err := c.killSandbox(context.Background(), client, runPoolID(run), run.ID, sandboxID); err != nil {
		slog.Warn("e2b sandbox delete failed; retained for retry", "run_id", run.ID, "sandbox_id", sandboxID, "error", err)
	} else {
		_ = c.store.SetPoolError(ctx, pool.capability.ID, "", c.now())
	}
	c.forgetOpened(run.ID)
	branch, base := primaryRemoteRefs(result.Repos)
	if err := c.runSvc.FinalizeRemote(ctx, run.ID, result, branch, base); err != nil {
		slog.Warn("e2b finalize", "run_id", run.ID, "error", err)
	}
}

func (c *E2BController) stopRun(ctx context.Context, client *e2b.Client, run *models.AgentRun, sandboxID string, createdHere bool, err error) {
	if errors.Is(err, errE2BLeaseLost) || ctx.Err() != nil {
		c.onCancel(client, run, sandboxID, createdHere)
		return
	}
	c.fail(ctx, client, run, sandboxID, err.Error())
}

func (c *E2BController) onCancel(client *e2b.Client, run *models.AgentRun, sandboxID string, createdHere bool) {
	if !c.shuttingDown.Load() {
		c.forgetOpened(run.ID)
		return
	}
	reason := "controller shutting down"
	if createdHere || c.openedSandbox(run.ID) != "" {
		if err := c.killSandbox(context.Background(), client, runPoolID(run), run.ID, sandboxID); err != nil {
			slog.Warn("e2b sandbox delete failed; retained for retry", "run_id", run.ID, "sandbox_id", sandboxID, "error", err)
		}
		c.forgetOpened(run.ID)
	}
	c.runSvc.FailRemoteClaim(context.Background(), run.ID, reason)
}

func (c *E2BController) fail(ctx context.Context, client *e2b.Client, run *models.AgentRun, sandboxID, reason string) {
	if err := c.killSandbox(context.Background(), client, runPoolID(run), run.ID, sandboxID); err != nil {
		slog.Warn("e2b sandbox delete failed; retained for retry", "run_id", run.ID, "sandbox_id", sandboxID, "error", err)
	}
	c.forgetOpened(run.ID)
	c.runSvc.FailRemoteClaim(ctx, run.ID, reason)
	if run.TargetPoolID != nil {
		_ = c.store.SetPoolError(ctx, *run.TargetPoolID, truncateText(reason, 500), c.now())
	}
}

// finalizeCanceled destroys the sandbox and finalizes the run as canceled.
func (c *E2BController) finalizeCanceled(ctx context.Context, client *e2b.Client, run *models.AgentRun, sandboxID string) {
	if err := c.killSandbox(context.Background(), client, runPoolID(run), run.ID, sandboxID); err != nil {
		slog.Warn("e2b sandbox delete failed; retained for retry", "run_id", run.ID, "sandbox_id", sandboxID, "error", err)
	}
	c.forgetOpened(run.ID)
	if err := c.runSvc.FinalizeRemote(ctx, run.ID, RunnerResult{Status: models.AgentRunStatusCanceled, Error: "canceled"}, "", ""); err != nil {
		slog.Warn("e2b finalize canceled", "run_id", run.ID, "error", err)
	}
}

// requeue releases a claim whose sandbox was never created. A transient provider
// failure preserves the queued run for a later tick instead of failing it; a run
// the user canceled meanwhile is finalized as canceled.
func (c *E2BController) requeue(ctx context.Context, run *models.AgentRun, reason error) {
	if canceled, err := c.runs.CancelRequested(ctx, run.ID); err == nil && canceled {
		c.finalizeCanceled(ctx, nil, run, "")
		return
	}
	released, err := c.store.ReleaseClaim(ctx, c.owner, run.ID, c.now())
	if err != nil {
		slog.Warn("e2b requeue", "run_id", run.ID, "error", err)
		return
	}
	if !released {
		// The lease moved on; the current owner drives the run now.
		return
	}
	if run.TargetPoolID != nil {
		_ = c.store.SetPoolError(ctx, *run.TargetPoolID, truncateText("sandbox create failed: "+reason.Error(), 500), c.now())
	}
	slog.Warn("e2b sandbox create failed; run requeued", "run_id", run.ID, "error", reason)
}

func (c *E2BController) fence(ctx context.Context) bool {
	if c.shuttingDown.Load() || ctx.Err() != nil {
		return false
	}
	ok, err := c.store.TryLease(ctx, c.owner, c.now(), c.now().Add(e2bLeaseTTL))
	return err == nil && ok
}

func (c *E2BController) requireLease(ctx context.Context) error {
	if c.shuttingDown.Load() || ctx.Err() != nil {
		return errE2BLeaseLost
	}
	if !c.fence(ctx) {
		return errE2BLeaseLost
	}
	return nil
}

func (c *E2BController) createSandbox(ctx context.Context, client *e2b.Client, pool e2bPool, run *models.AgentRun, allowHost string, deadline time.Time) (string, error) {
	if err := c.requireLease(ctx); err != nil {
		return "", err
	}
	creationID, err := c.creationID(ctx, run.ID)
	if err != nil {
		return "", err
	}
	createCtx, cancel := context.WithTimeout(ctx, pool.config.StartupTimeout())
	defer cancel()
	sb, err := client.Create(createCtx, e2b.CreateRequest{
		TemplateID:     pool.config.TemplateID,
		Timeout:        remaining(deadline, c.now()),
		AllowOut:       []string{allowHost},
		Metadata:       map[string]string{"windshift_run_id": fmt.Sprintf("%d", run.ID), "windshift_creation_id": creationID},
		IdempotencyKey: creationID,
	})
	if err != nil {
		// An ambiguous failure may have created the sandbox anyway; adopt it by
		// its unique creation id before issuing another create, so a lost
		// response cannot leave two billable sandboxes for one run. A lookup
		// that fails is inconclusive, not "not found".
		if !e2b.Ambiguous(err) {
			return "", err
		}
		adopted, found, lookupErr := c.findOrphanSandbox(ctx, client, creationID)
		if lookupErr != nil {
			return "", errE2BCreateInconclusive
		}
		if !found {
			return "", err
		}
		sb = e2b.Sandbox{ID: adopted}
	}
	if err := c.runs.SetContainerID(ctx, run.ID, sb.ID); err != nil {
		if killErr := c.killSandbox(context.Background(), client, pool.capability.ID, run.ID, sb.ID); killErr != nil {
			slog.Warn("e2b sandbox delete failed; retained for retry", "run_id", run.ID, "sandbox_id", sb.ID, "error", killErr)
		}
		return "", err
	}
	if err := c.store.SetSandbox(ctx, run.ID, sb.ID, c.now()); err != nil {
		if killErr := c.killSandbox(context.Background(), client, pool.capability.ID, run.ID, sb.ID); killErr != nil {
			slog.Warn("e2b sandbox delete failed; retained for retry", "run_id", run.ID, "sandbox_id", sb.ID, "error", killErr)
		}
		return "", err
	}
	return sb.ID, nil
}

// findOrphanSandbox returns the provider sandbox carrying this run's unique
// creation id, if any. It lets an ambiguous create adopt the sandbox it may
// already have made instead of creating a second one. found is false only when
// the lookup succeeded and no such sandbox exists; a lookup error is returned
// so the caller can treat the outcome as inconclusive.
func (c *E2BController) findOrphanSandbox(ctx context.Context, client *e2b.Client, creationID string) (sandboxID string, found bool, err error) {
	sandboxes, err := client.List(ctx)
	if err != nil {
		slog.Warn("e2b list sandboxes", "creation_id", creationID, "error", err)
		return "", false, err
	}
	for _, sb := range sandboxes {
		if sb.Metadata["windshift_creation_id"] == creationID {
			return sb.ID, true, nil
		}
	}
	return "", false, nil
}

// creationID returns the run's create-attempt id, minting and persisting one on
// first use so the provider metadata and Idempotency-Key stay stable across
// retries. A numeric run id is not unique across installations that share an
// E2B account, so it cannot be used for adoption.
func (c *E2BController) creationID(ctx context.Context, runID int) (string, error) {
	if id, ok, err := c.store.CreationID(ctx, runID); err != nil {
		return "", err
	} else if ok {
		return id, nil
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("e2b creation id: %w", err)
	}
	id := hex.EncodeToString(buf)
	if err := c.store.SetCreationID(ctx, runID, id, c.now()); err != nil {
		return "", err
	}
	return id, nil
}

// saveRunToken persists the run's broker token, encrypted, so a controller that
// reattaches after a failover can hand the push the exact token the running
// agent holds.
func (c *E2BController) saveRunToken(ctx context.Context, runID int, token string) {
	cipher, err := c.runKeys.Encrypt(token)
	if err != nil {
		slog.Warn("e2b run token encrypt", "run_id", runID, "error", err)
		return
	}
	if err := c.store.SetRunToken(ctx, runID, cipher, c.now()); err != nil {
		slog.Warn("e2b run token persist", "run_id", runID, "error", err)
	}
}

// loadRunToken returns the run's persisted broker token, or "" when none was
// recorded (e.g. a run claimed before the token was persisted).
func (c *E2BController) loadRunToken(ctx context.Context, runID int) string {
	cipher, ok, err := c.store.RunTokenCiphertext(ctx, runID)
	if err != nil || !ok {
		return ""
	}
	token, err := c.runKeys.Decrypt(cipher)
	if err != nil {
		slog.Warn("e2b run token decrypt", "run_id", runID, "error", err)
		return ""
	}
	return token
}

func (c *E2BController) connectSandbox(ctx context.Context, client *e2b.Client, sb e2b.Sandbox, deadline time.Time) (e2b.Sandbox, error) {
	if err := c.requireLease(ctx); err != nil {
		return e2b.Sandbox{}, err
	}
	connected, err := client.Connect(ctx, sb.ID, remaining(deadline, c.now()))
	if err != nil {
		return e2b.Sandbox{}, fmt.Errorf("sandbox %s is gone: %w", sb.ID, err)
	}
	return connected, nil
}

func (c *E2BController) checkout(ctx context.Context, client *e2b.Client, sb e2b.Sandbox, spec JobSpec, runID int, apiBase string) ([]e2bPreparedRepo, error) {
	plan, err := planE2BCheckout(apiBase, runID, spec, spec.Env)
	if err != nil {
		return nil, err
	}
	if plan.Script == "" {
		_, err := c.runScript(ctx, client, sb, spec.Env, "mkdir -p "+strconv.Quote(e2bWorkspaceRoot))
		return nil, err
	}
	if err := c.requireLease(ctx); err != nil {
		return nil, err
	}
	stdout, err := c.runScript(ctx, client, sb, spec.Env, plan.Script)
	if err != nil {
		return nil, err
	}
	return parseE2BCheckoutOutput(stdout)
}

func (c *E2BController) push(ctx context.Context, client *e2b.Client, sb e2b.Sandbox, env map[string]string, repos []e2bPreparedRepo) ([]RunnerRepoResult, error) {
	stdout, err := c.runScript(ctx, client, sb, env, e2bPushScript(repos))
	if err != nil {
		return nil, err
	}
	var out []RunnerRepoResult
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var row struct {
			Slug       string `json:"slug"`
			Branch     string `json:"branch"`
			Head       string `json:"head"`
			BaseCommit string `json:"base_commit"`
			Skipped    bool   `json:"skipped"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, err
		}
		if row.Skipped || row.Head == "" || row.Head == row.BaseCommit {
			continue
		}
		out = append(out, RunnerRepoResult{RepoSlug: row.Slug, Branch: row.Branch, BaseCommit: row.BaseCommit})
	}
	return out, nil
}

func (c *E2BController) runScript(ctx context.Context, client *e2b.Client, sb e2b.Sandbox, env map[string]string, script string) (string, error) {
	_, events, err := client.StartCommand(ctx, sb, e2b.CommandRequest{Cmd: "/bin/sh", Args: []string{"-c", script}, Env: env})
	if err != nil {
		return "", err
	}
	stdout, stderr, code, err := collectProc(events)
	if err != nil {
		return stdout, err
	}
	if code != 0 {
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = strings.TrimSpace(stdout)
		}
		return stdout, fmt.Errorf("sandbox command exited %d: %s", code, truncateText(detail, 500))
	}
	return stdout, nil
}

func (c *E2BController) driveAgent(ctx context.Context, client *e2b.Client, sb e2b.Sandbox, spec JobSpec, run *models.AgentRun, pool e2bPool, repos []e2bPreparedRepo, state repository.E2BRunState) (RunnerResult, error) {
	workdir := e2bWorkspaceRoot
	if len(repos) == 1 {
		workdir = repos[0].Path
	}
	deadline := runDeadline(run, pool.config, c.now())
	pid := state.PID
	reattached := pid != 0
	var events <-chan e2b.ProcEvent
	var err error
	if pid == 0 {
		if err := c.requireLease(ctx); err != nil {
			return RunnerResult{}, err
		}
		pid, events, err = client.StartCommand(ctx, sb, e2b.CommandRequest{
			Cmd:   "windshift-agent",
			Env:   spec.Env,
			Cwd:   workdir,
			Stdin: true,
		})
		if err != nil {
			return RunnerResult{}, err
		}
		if err := c.store.SetPID(ctx, run.ID, pid); err != nil {
			return RunnerResult{}, err
		}
	} else {
		events, err = client.ConnectCommand(ctx, sb, pid)
		if err != nil {
			return RunnerResult{}, err
		}
	}
	sent := state.TaskSent
	if !sent {
		if err := c.requireLease(ctx); err != nil {
			return RunnerResult{}, err
		}
		line, err := json.Marshal(map[string]string{"type": "prompt", "message": spec.InitialPrompt})
		if err != nil {
			return RunnerResult{}, err
		}
		stdinCtx, stdinCancel := context.WithTimeout(ctx, 30*time.Second)
		err = client.StreamStdin(stdinCtx, sb, pid, string(line)+"\n")
		stdinCancel()
		if err != nil {
			return RunnerResult{}, err
		}
		if _, err := c.store.MarkTaskSent(ctx, run.ID); err != nil {
			return RunnerResult{}, err
		}
		sent = true
	}
	return c.readAgent(ctx, client, sb, run, pool, pid, events, deadline, sent, reattached)
}

func (c *E2BController) readAgent(ctx context.Context, client *e2b.Client, sb e2b.Sandbox, run *models.AgentRun, pool e2bPool, pid int, events <-chan e2b.ProcEvent, deadline time.Time, taskSent, reattached bool) (RunnerResult, error) {
	state, _ := c.store.RunState(ctx, run.ID)
	started := c.now()
	if state.SandboxCreatedAt != nil {
		started = *state.SandboxCreatedAt
	}
	startup := started.Add(pool.config.StartupTimeout())
	if startup.After(deadline) {
		startup = deadline
	}
	var stdout bytes.Buffer
	var agentErr, summary, outcome string
	sawStarting := false
	sawIdle := false
	refresh := time.NewTicker(e2bRefreshEvery)
	defer refresh.Stop()
	cancelPoll := time.NewTicker(2 * time.Second)
	defer cancelPoll.Stop()
	for {
		select {
		case <-ctx.Done():
			return RunnerResult{}, ctx.Err()
		case <-refresh.C:
			if !c.fence(ctx) {
				return RunnerResult{}, errE2BLeaseLost
			}
			if err := client.SetTimeout(ctx, sb.ID, remaining(deadline, c.now())); err != nil {
				return RunnerResult{}, err
			}
		case <-cancelPoll.C:
			canceled, err := c.runs.CancelRequested(ctx, run.ID)
			if err == nil && canceled {
				if taskSent || sawStarting {
					abortCtx, abortCancel := context.WithTimeout(ctx, 15*time.Second)
					_ = client.StreamStdin(abortCtx, sb, pid, "{\"type\":\"abort\"}\n")
					abortCancel()
				}
				return RunnerResult{Status: models.AgentRunStatusCanceled, Error: "canceled"}, nil
			}
			if c.now().After(deadline) {
				return RunnerResult{}, errors.New("run exceeded the pool timeout")
			}
			if !reattached && !sawStarting && c.now().After(startup) {
				return RunnerResult{}, errors.New("windshift-agent did not emit starting")
			}
		case ev, ok := <-events:
			if !ok {
				if !sawIdle {
					return RunnerResult{}, errors.New("windshift-agent exited before session_idle")
				}
				return agentResult(summary, agentErr, outcome), nil
			}
			if ev.Err != nil && ev.ExitCode == nil {
				return RunnerResult{}, ev.Err
			}
			stdout.WriteString(ev.Stdout)
			c.consumeAgentLines(ctx, run.ID, &stdout, &sawStarting, &sawIdle, &agentErr, &summary, &outcome)
			if ev.ExitCode != nil && !sawIdle {
				if agentErr != "" {
					return RunnerResult{}, errors.New(agentErr)
				}
				return RunnerResult{}, fmt.Errorf("windshift-agent exited %d", *ev.ExitCode)
			}
			if sawIdle {
				return agentResult(summary, agentErr, outcome), nil
			}
		}
	}
}

func (c *E2BController) consumeAgentLines(ctx context.Context, runID int, buf *bytes.Buffer, sawStarting, sawIdle *bool, agentErr, summary, outcome *string) {
	for {
		line, err := buf.ReadBytes('\n')
		if err != nil {
			buf.Write(line)
			return
		}
		text := strings.TrimSpace(string(line))
		if text == "" {
			continue
		}
		payload, _ := json.Marshal(map[string]string{"line": truncateText(RedactString(text), 8000)})
		_ = c.runs.AppendEvent(ctx, runID, "stdout", string(payload))
		var event struct {
			Type    string `json:"type"`
			Message string `json:"message"`
			Summary string `json:"summary"`
			Outcome string `json:"outcome"`
		}
		if json.Unmarshal([]byte(text), &event) != nil || event.Type == "" {
			continue
		}
		switch event.Type {
		case "starting":
			*sawStarting = true
		case "error":
			*agentErr = event.Message
		case "finish":
			if event.Summary != "" {
				*summary = event.Summary
			}
			*outcome = event.Outcome
		case "session_idle":
			*sawIdle = true
		}
	}
}

func agentResult(summary, agentErr, outcome string) RunnerResult {
	if agentErr != "" {
		return RunnerResult{Status: models.AgentRunStatusFailed, Error: agentErr, Summary: summary}
	}
	if outcome == "blocked" {
		return RunnerResult{Status: models.AgentRunStatusFailed, Error: "agent blocked: " + summary, Summary: summary}
	}
	return RunnerResult{Status: models.AgentRunStatusSucceeded, Summary: summary}
}

func primaryRemoteRefs(repos []RunnerRepoResult) (branch, base string) {
	if len(repos) == 0 {
		return "", ""
	}
	return repos[0].Branch, repos[0].BaseCommit
}

// runPoolID returns the run's target pool id, or 0 when it has none.
func runPoolID(run *models.AgentRun) int {
	if run.TargetPoolID != nil {
		return *run.TargetPoolID
	}
	return 0
}

func (c *E2BController) rememberOpened(runID int, sandboxID string) {
	c.mu.Lock()
	c.opened[runID] = sandboxID
	c.mu.Unlock()
}

func (c *E2BController) forgetOpened(runID int) {
	c.mu.Lock()
	delete(c.opened, runID)
	c.mu.Unlock()
}

func (c *E2BController) openedSandbox(runID int) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.opened[runID]
}

// killSandbox destroys a sandbox and persists it for retry when the delete
// fails. Persisting, rather than forgetting, keeps a transient failure from
// leaking a billable sandbox until its TTL and out of diagnostics, across a
// restart or a leader change.
func (c *E2BController) killSandbox(ctx context.Context, client *e2b.Client, poolID, runID int, sandboxID string) error {
	if sandboxID == "" {
		return nil
	}
	err := client.Kill(ctx, sandboxID)
	if err != nil {
		if perr := c.store.AddPendingDelete(ctx, sandboxID, poolID, runID, err.Error(), c.now()); perr != nil {
			slog.Warn("e2b pending delete persist", "sandbox_id", sandboxID, "error", perr)
		}
		return err
	}
	if derr := c.store.DeletePendingDelete(ctx, sandboxID); derr != nil {
		slog.Warn("e2b pending delete clear", "sandbox_id", sandboxID, "error", derr)
	}
	return nil
}

// retryPendingDeletes re-attempts every persisted sandbox delete. It runs off
// the lease-renewal loop, resolves each sandbox's pool itself, and bounds every
// delete so a stalled provider call cannot wedge dispatch.
func (c *E2BController) retryPendingDeletes(ctx context.Context) {
	rows, err := c.store.ListPendingDeletes(ctx)
	if err != nil {
		slog.Warn("e2b pending delete list", "error", err)
		return
	}
	if len(rows) == 0 {
		return
	}
	pools, err := c.e2bPools(ctx)
	if err != nil {
		slog.Warn("e2b pending delete pools", "error", err)
		return
	}
	byPool := make(map[int]e2bPool, len(pools))
	for _, pool := range pools {
		byPool[pool.capability.ID] = pool
	}
	for _, row := range rows {
		pool, ok := byPool[row.CapabilityID]
		if !ok {
			// The pool is gone or disabled; leave the row for an operator.
			continue
		}
		client := c.client(pool.config.APIBaseURL, pool.config.SandboxBaseURL, pool.apiKey)
		delCtx, cancel := context.WithTimeout(ctx, e2bDeleteTimeout)
		err := client.Kill(delCtx, row.SandboxID)
		cancel()
		if err != nil {
			_ = c.store.RecordPendingDeleteAttempt(ctx, row.SandboxID, err.Error(), c.now())
			slog.Warn("e2b sandbox delete retry failed", "sandbox_id", row.SandboxID, "run_id", row.RunID, "attempts", row.Attempts+1, "error", err)
			continue
		}
		_ = c.store.DeletePendingDelete(ctx, row.SandboxID)
		slog.Info("e2b sandbox deleted after retry", "sandbox_id", row.SandboxID, "run_id", row.RunID)
	}
}

func collectProc(events <-chan e2b.ProcEvent) (stdout, stderr string, exitCode int, err error) {
	var out, errBuf strings.Builder
	exitCode = -1
	for ev := range events {
		if ev.Err != nil && ev.ExitCode == nil {
			return out.String(), errBuf.String(), exitCode, ev.Err
		}
		out.WriteString(ev.Stdout)
		errBuf.WriteString(ev.Stderr)
		if ev.ExitCode != nil {
			exitCode = *ev.ExitCode
		}
	}
	if exitCode < 0 {
		return out.String(), errBuf.String(), exitCode, errors.New("sandbox command closed without an exit code")
	}
	return out.String(), errBuf.String(), exitCode, nil
}

func retargetSandboxAPI(env map[string]string, apiBase string) error {
	old := strings.TrimRight(env["WS_API_URL"], "/")
	env["WS_API_URL"] = strings.TrimRight(apiBase, "/")
	if llm := env["LLM_BASE_URL"]; llm != "" && old != "" && old != env["WS_API_URL"] {
		env["LLM_BASE_URL"] = strings.Replace(llm, old, env["WS_API_URL"], 1)
	}
	delete(env, "WS_URL")
	return pinSandboxWSEnvironment(env)
}

func e2bPublicAPI(baseURL string) (apiBase, host string, err error) {
	raw := strings.TrimSpace(baseURL)
	if raw == "" {
		return "", "", errors.New("BaseURL is not configured")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return "", "", fmt.Errorf("BaseURL %q has no host", raw)
	}
	return strings.TrimRight(raw, "/") + "/api", parsed.Hostname(), nil
}

func runDeadline(run *models.AgentRun, cfg models.RunnerPoolConfig, now time.Time) time.Time {
	start := now
	if run.StartedAt != nil {
		start = *run.StartedAt
	}
	return start.Add(cfg.RunTimeout())
}

func remaining(deadline, now time.Time) time.Duration {
	d := deadline.Sub(now)
	if d < time.Second {
		return time.Second
	}
	return d
}

func truncateText(s string, limit int) string {
	if limit <= 0 || len(s) <= limit {
		return s
	}
	return s[:limit]
}
