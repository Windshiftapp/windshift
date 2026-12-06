import { NOTIFICATION_SEEN_DELAY_MS, notificationActions } from '../../stores/notifications.js';

export function useNotificationSeen(getDisplayedNewIDs) {
  const deadlines = new Map();
  let timer;
  let scheduledAt = Infinity;

  function reset() {
    clearTimeout(timer);
    scheduledAt = Infinity;
    deadlines.clear();
  }

  function schedule() {
    let next = Infinity;
    for (const deadline of deadlines.values()) {
      if (deadline !== null) next = Math.min(next, deadline);
    }
    if (next === scheduledAt) return;
    clearTimeout(timer);
    scheduledAt = next;
    if (next !== Infinity) {
      timer = setTimeout(acknowledge, Math.max(0, Math.ceil(next - performance.now())));
    }
  }

  function acknowledge() {
    scheduledAt = Infinity;
    if (document.visibilityState !== 'visible') {
      reset();
      return;
    }
    const displayed = new Set(getDisplayedNewIDs());
    const now = performance.now();
    const due = [];
    for (const [id, deadline] of deadlines) {
      if (!displayed.has(id)) {
        deadlines.delete(id);
      } else if (deadline !== null && deadline <= now) {
        deadlines.set(id, null);
        due.push(id);
      }
    }
    if (due.length) void notificationActions.markAsSeen(due);
    schedule();
  }

  function reconcile() {
    const displayedIDs = getDisplayedNewIDs();
    if (document.visibilityState !== 'visible') {
      reset();
      return;
    }
    const displayed = new Set(displayedIDs);
    for (const id of deadlines.keys()) {
      if (!displayed.has(id)) deadlines.delete(id);
    }
    const deadline = performance.now() + NOTIFICATION_SEEN_DELAY_MS;
    for (const id of displayed) {
      if (!deadlines.has(id)) deadlines.set(id, deadline);
    }
    schedule();
  }

  $effect(() => {
    document.addEventListener('visibilitychange', reconcile);
    return () => {
      document.removeEventListener('visibilitychange', reconcile);
      reset();
    };
  });
  $effect(reconcile);
}
