package scm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"windshift/internal/models"
)

// Keep the provider (including its installation token) for the duration of
// the poll, but no issue or comment payloads between turns.
type syncJob struct {
	service     *IssueSyncService
	config      *models.IssueSyncConfig
	provider    IssueProvider
	comments    RepositoryCommentProvider
	owner, repo string
	labels      []string
	eligible    map[int]bool
	unlock      func()
	retries     int
}

const sweepInterval = 24 * time.Hour

type syncSource int

const (
	initialSync syncSource = iota
	manualSync
	scheduledSync
)

func newSyncJob(s *IssueSyncService, provider IssueProvider, cfg *models.IssueSyncConfig, name string, scheduled bool) (*syncJob, error) {
	owner, repo, ok := strings.Cut(name, "/")
	if !ok {
		return nil, s.recordSyncError(cfg.ID, fmt.Errorf("invalid repository name: %s", name))
	}
	j := &syncJob{service: s, config: cfg, provider: provider, owner: owner, repo: repo}
	_ = json.Unmarshal([]byte(cfg.FilterLabels), &j.labels)
	if cfg.SyncComments {
		j.comments, _ = provider.(RepositoryCommentProvider)
		if len(j.labels) > 0 {
			j.eligible = make(map[int]bool)
		}
	}
	p := &cfg.Progress
	if p.Phase == "" || p.Phase == "complete" {
		now := time.Now().UTC()
		s.clearSyncWarning(cfg.ID)
		*p = models.IssueSyncProgress{StartedAt: now, Phase: "issues", NextPage: 1, LastSweep: p.LastSweep}
		if cfg.LastFullSyncAt == nil {
			p.LastSweep = &now
		} else if scheduled && (p.LastSweep == nil || now.Sub(*p.LastSweep) >= sweepInterval) {
			p.LastSweep = &now
			p.Widen = sinceCutoff(cfg.LastFullSyncAt).After(now.Add(-sweepInterval))
		}
	}
	return j, nil
}

// Each config stays locked from loading its cursor to committing or yielding
// on failure. A short rate-limit delay only stalls the loop if nobody else
// can make progress. Longer delays belong to the next eligible poll.
func (s *IssueSyncService) runSyncJobs(ctx context.Context, ids []int, source syncSource) error {
	scheduled := source == scheduledSync
	var jobs []*syncJob
	var failures []error
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		unlock, ok := s.tryLockConfig(id)
		if !ok {
			if scheduled {
				continue
			}
			return ErrSyncInProgress
		}
		job, err := s.loadSyncJob(ctx, id, source)
		if err != nil {
			unlock()
			if !scheduled || !errors.Is(err, ErrRateLimited) {
				failures = append(failures, fmt.Errorf("issue sync config %d: %w", id, err))
			}
			continue
		}
		job.unlock = unlock
		jobs = append(jobs, job)
	}
	for len(jobs) > 0 && ctx.Err() == nil {
		active := jobs[:0]
		var earliest time.Time
		waiting := 0
		for _, j := range jobs {
			if ctx.Err() != nil {
				j.unlock()
				continue
			}
			p := &j.config.Progress
			if p.RetryAt == nil || !time.Now().Before(*p.RetryAt) {
				err := j.turn(ctx)
				if err != nil {
					failures = append(failures, fmt.Errorf("issue sync config %d: %w", j.config.ID, err))
				}
				if err != nil || p.Phase == "complete" {
					j.unlock()
					continue
				}
			}
			active = append(active, j)
			if p.RetryAt != nil {
				waiting++
				if earliest.IsZero() || p.RetryAt.Before(earliest) {
					earliest = *p.RetryAt
				}
			}
		}
		jobs = active
		if waiting > 0 && waiting == len(jobs) {
			select {
			case <-ctx.Done():
			case <-time.After(time.Until(earliest)):
			}
		}
	}
	for _, j := range jobs {
		j.unlock()
	}
	return errors.Join(append(failures, ctx.Err())...)
}

func (j *syncJob) turn(ctx context.Context) error {
	p := &j.config.Progress
	p.RetryAt = nil
	p.Denied = false
	save, err := j.batch(ctx)
	if err == nil {
		j.retries = 0
		if p.Phase == "complete" {
			return j.finish(ctx)
		}
		if !save {
			return nil
		}
		return j.persist(nil)
	}
	p.Failures++
	var limit *rateLimitError
	if errors.As(err, &limit) {
		p.RetryAt = &limit.retryAt
		if j.retries < 2 && time.Until(limit.retryAt) <= 2*time.Second {
			j.retries++
			return j.persist(err)
		}
		if j.retries >= 2 && time.Until(limit.retryAt) < IssueSyncPollInterval {
			next := time.Now().UTC().Add(IssueSyncPollInterval)
			p.RetryAt = &next
		}
	} else if errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidCredentials) || errors.Is(err, ErrNotFound) {
		next := time.Now().UTC().Add(24 * time.Hour)
		p.RetryAt = &next
		p.Denied = true
	}
	return errors.Join(err, j.persist(err))
}

// Never advance past a failing page. A crash between committing data and
// saving this cursor can only replay the current idempotent batch.
func (j *syncJob) persist(cause error) error {
	data, err := json.Marshal(j.config.Progress)
	if err != nil {
		return err
	}
	var message *string
	if cause != nil {
		text := cause.Error()
		message = &text
	}
	return requireSyncWrite(j.service.db.ExecWrite(
		`UPDATE issue_sync_configs SET sync_progress = ?, last_sync_error = ?, updated_at = ?
		 WHERE id = ? AND filter_labels = ? AND sync_comments = ?`,
		string(data), message, time.Now(), j.config.ID, j.config.FilterLabels, j.config.SyncComments))
}

func (j *syncJob) finish(ctx context.Context) error {
	p := &j.config.Progress
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	err = requireSyncWrite(j.service.db.ExecWriteContext(ctx, `
		UPDATE issue_sync_configs SET last_full_sync_at = ?, sync_progress = ?, last_sync_error = NULL, updated_at = ?
		WHERE id = ? AND filter_labels = ? AND sync_comments = ? AND (NOT sync_comments OR NOT EXISTS (
			SELECT 1 FROM issue_comment_outbox q JOIN issue_sync_items m ON m.id = q.issue_sync_item_id
			WHERE m.issue_sync_config_id = issue_sync_configs.id
		))`, p.StartedAt, string(data), time.Now(), j.config.ID, j.config.FilterLabels, j.config.SyncComments))
	if err != nil {
		p.Phase = "outbox"
		p.Failures++
		err = fmt.Errorf("save checkpoint with no pending comments: %w", err)
		return errors.Join(err, j.persist(err))
	}
	return nil
}

// A turn visits one provider page or ten pending threads/deliveries.
func (j *syncJob) batch(ctx context.Context) (bool, error) {
	s, cfg := j.service, j.config
	p := &cfg.Progress
	switch p.Phase {
	case "backfill":
		if err := s.backfillPendingIssueComments(ctx, j.provider, cfg, j.owner, j.repo, j.eligible); err != nil {
			return false, err
		}
		if p.AfterID != 0 {
			return true, nil
		}
		p.Phase = "comments"
		return false, nil
	case "outbox":
		if cfg.SyncComments {
			after, err := s.flushPendingComments(ctx, j.provider, cfg.ID, p.AfterID)
			if err != nil {
				return false, err
			}
			p.AfterID = after
			if after != 0 {
				return true, nil
			}
		}
		p.Phase = "complete"
		return false, nil
	case "issues", "comments":
		return j.feedPage(ctx)
	default:
		return false, fmt.Errorf("unknown issue sync phase %q", p.Phase)
	}
}

func (j *syncJob) feedPage(ctx context.Context) (bool, error) {
	cfg := j.config
	p := &cfg.Progress
	since := sinceCutoff(cfg.LastFullSyncAt)
	if p.Widen {
		start := p.StartedAt.Add(-sweepInterval)
		since = &start
	}
	var info PageInfo
	var err error
	if p.Phase == "issues" {
		info, err = j.issuePage(ctx, since)
	} else {
		if j.comments == nil {
			return false, errors.New("repository comments unavailable")
		}
		var rows []RepoComment
		rows, info, err = j.comments.ListRepoCommentsPage(ctx, j.owner, j.repo, since, p.NextPage, 100)
		if err == nil && len(rows) > 0 {
			err = j.service.syncRepoCommentPage(ctx, j.provider, cfg, j.owner, j.repo, rows, j.eligible)
		}
	}
	if err != nil {
		return false, fmt.Errorf("%s page %d: %w", p.Phase, p.NextPage, err)
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	p.PagesCompleted++
	p.RemainingPages = nil
	if info.HasNext {
		if p.Widen {
			p.Widen = false
		} else {
			p.NextPage++
			p.RemainingPages = info.Remaining
		}
		return true, nil
	}
	save := cfg.LastFullSyncAt == nil || p.NextPage > 1 || p.Widen
	p.Widen = false
	if p.Phase == "issues" && j.comments != nil {
		p.Phase = "backfill"
		p.NextPage = 1
		p.Widen = j.eligible == nil && cfg.LastFullSyncAt != nil && p.LastSweep != nil &&
			p.LastSweep.Equal(p.StartedAt) && sinceCutoff(cfg.LastFullSyncAt).After(p.StartedAt.Add(-sweepInterval))
	} else {
		p.NextPage = 0
		p.Phase = "outbox"
		if !cfg.SyncComments {
			p.Phase = "complete"
		}
	}
	return save, nil
}

func (j *syncJob) issuePage(ctx context.Context, since *time.Time) (PageInfo, error) {
	cfg := j.config
	labels := j.labels
	if len(labels) > 1 {
		labels = nil
	}
	opts := ListIssueOptions{State: "all", Since: since, PerPage: 100, Page: cfg.Progress.NextPage, Labels: labels}
	var issues []Issue
	var info PageInfo
	var err error
	if paginated, ok := j.provider.(PaginatedIssueProvider); ok {
		issues, info, err = paginated.ListIssuesPage(ctx, j.owner, j.repo, opts)
	} else {
		issues, err = j.provider.ListIssues(ctx, j.owner, j.repo, opts)
		info.HasNext = len(issues) == opts.PerPage
	}
	if err != nil {
		return info, err
	}
	issues = latestInPage(issues, func(i Issue) (int, time.Time) { return i.Number, i.UpdatedAt })
	if len(j.labels) > 0 {
		matched := make([]Issue, 0, len(issues))
		for i := range issues {
			matches := issueMatchesFilter(cfg, &issues[i])
			if j.eligible != nil {
				j.eligible[issues[i].Number] = matches
			}
			if matches {
				matched = append(matched, issues[i])
			}
		}
		issues = matched
	}
	errs := j.service.syncIssuePage(ctx, j.provider, cfg, j.owner, j.repo, issues, j.comments != nil, sinceCutoff(cfg.LastFullSyncAt))
	return info, errors.Join(errs...)
}
