package webhook

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"windshift/internal/logger"
	"windshift/internal/models"
)

// The normal delivery code hydrates the item after matching a subscription.
// Only a delete needs the original snapshot, since its row is already gone.
type queuedEvent struct {
	Event       string         `json:"event"`
	ItemID      int            `json:"item_id"`
	WorkspaceID int            `json:"workspace_id"`
	Targets     map[int]string `json:"targets,omitempty"`
	Deleted     *models.Item   `json:"deleted,omitempty"`
}

// PersistentQueue supplies storage and the number of jobs awaiting
// recovery when this dispatcher starts.
type PersistentQueue struct {
	Store   func([]byte) bool
	Pending int
}

// SetQueue installs the embedding runtime's queue before serving requests.
func (w *WebhookSender) SetQueue(queue PersistentQueue) {
	w.dispatchMu.Lock()
	defer w.dispatchMu.Unlock()
	w.storeEvent = queue.Store
	if queue.Pending > 0 {
		w.enqueued.Add(uint64(queue.Pending))
		w.pending.Store(int64(queue.Pending))
		w.oldestEventNS.Store(time.Now().UnixNano())
	}
}

// targetKey identifies the destination without writing its URL, credentials
// or headers to the queue. Delivery must still pass current subscriptions.
func targetKey(hook WebhookConfig) string {
	data, _ := json.Marshal([4]string{hook.URL, hook.PluginName, hook.PluginWebhookID, hook.PluginHandler})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (w *WebhookSender) persistEvent(job dispatchJob) bool {
	if job.event == "" || job.item.ID <= 0 || job.item.WorkspaceID <= 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(w.dispatchCtx, 15*time.Second)
	defer cancel()
	start := time.Now()
	hooks, err := w.GetMatchingWebhooks(ctx, job.event, &job.item)
	w.databaseNanos.Add(time.Since(start).Nanoseconds())
	if err != nil {
		logger.Get().Error("Failed to resolve webhook subscriptions", "event", job.event, "error", err)
		return false
	}
	if len(hooks) == 0 {
		w.enqueued.Add(1)
		w.processed.Add(1)
		return true
	}
	record := queuedEvent{Event: job.event, ItemID: job.item.ID, WorkspaceID: job.item.WorkspaceID}
	record.Targets = make(map[int]string, len(hooks))
	for _, hook := range hooks {
		record.Targets[hook.ChannelID] = targetKey(hook)
	}
	if job.event == "item.deleted" {
		record.Deleted = &job.item
	}
	data, err := json.Marshal(record)
	if err != nil {
		return false
	}
	w.pending.Add(1)
	if !w.storeEvent(data) {
		w.pending.Add(-1)
		return false
	}
	w.enqueued.Add(1)
	w.persisted.Add(1)
	w.oldestEventNS.CompareAndSwap(0, start.UnixNano())
	return true
}

// DeliverQueued uses the same bounded workers, live subscription checks,
// destination limits, retries and delivery log as a normal event. A true
// return means the dispatch attempt completed, including terminal failures.
func (w *WebhookSender) DeliverQueued(id string, data []byte) bool {
	var record queuedEvent
	if err := json.Unmarshal(data, &record); err != nil || id == "" || record.Event == "" || record.ItemID <= 0 || record.WorkspaceID <= 0 {
		return false
	}
	item := models.Item{ID: record.ItemID, WorkspaceID: record.WorkspaceID}
	if record.Event == "item.deleted" {
		if record.Deleted == nil || record.Deleted.ID != item.ID || record.Deleted.WorkspaceID != item.WorkspaceID {
			return false
		}
		item = *record.Deleted
	}
	job := dispatchJob{event: record.Event, item: item, targets: record.Targets, id: id, done: make(chan struct{})}
	w.dispatchMu.RLock()
	if !w.accepting || w.storeEvent == nil {
		w.dispatchMu.RUnlock()
		return false
	}
	select {
	case w.dispatchQueue <- job:
		w.dispatchMu.RUnlock()
	case <-time.After(time.Second):
		w.dispatchMu.RUnlock()
		return false
	}
	w.pending.Add(-1)
	<-job.done
	return true
}
