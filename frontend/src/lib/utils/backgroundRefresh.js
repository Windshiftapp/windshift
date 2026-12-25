import { surfaceError } from '../stores/toasts.svelte.js';
import {
  canRunBackgroundSync,
  isExpectedBackgroundSyncError,
  onBackgroundSyncAvailable,
} from './backgroundSync.js';

const PHASE = Object.freeze({
  IDLE: 'idle',
  SCHEDULED: 'scheduled',
  SUSPENDED: 'suspended',
  RUNNING: 'running',
  RUNNING_WITH_TRAILING: 'running-with-trailing',
  DISPOSED: 'disposed',
});

/**
 * Coalesce view invalidations and retain one trailing refresh during slow reads.
 * Callers keep ownership of polling cadence.
 * @param {() => unknown} refresh
 * @param {{ delay?: number }} [options]
 */
export function createBackgroundRefresh(refresh, { delay = 250 } = {}) {
  /** @type {(typeof PHASE)[keyof typeof PHASE]} */
  let phase = PHASE.IDLE;
  let timer = null;

  function clearTimer() {
    if (timer === null) return;
    clearTimeout(timer);
    timer = null;
  }

  function scheduleTimer(wait) {
    phase = PHASE.SCHEDULED;
    timer = setTimeout(runScheduled, wait);
  }

  /** @param {(typeof PHASE)[keyof typeof PHASE]} expected */
  function isPhase(expected) {
    return phase === expected;
  }

  function queue(wait) {
    switch (phase) {
      case PHASE.DISPOSED:
      case PHASE.SCHEDULED:
      case PHASE.RUNNING_WITH_TRAILING:
        return;
      case PHASE.RUNNING:
        phase = PHASE.RUNNING_WITH_TRAILING;
        return;
      case PHASE.IDLE:
      case PHASE.SUSPENDED:
        if (!canRunBackgroundSync()) {
          phase = PHASE.SUSPENDED;
          return;
        }
        scheduleTimer(wait);
        return;
    }
  }

  async function runScheduled() {
    timer = null;
    if (phase === PHASE.DISPOSED) return;
    if (!canRunBackgroundSync()) {
      phase = PHASE.SUSPENDED;
      return;
    }

    phase = PHASE.RUNNING;
    try {
      await refresh();
    } catch (error) {
      if (!isPhase(PHASE.DISPOSED) && !isExpectedBackgroundSyncError(error)) {
        surfaceError(error, { silent: true, context: 'backgroundRefresh' });
      }
    } finally {
      if (!isPhase(PHASE.DISPOSED)) {
        if (isPhase(PHASE.RUNNING_WITH_TRAILING)) {
          if (!canRunBackgroundSync()) {
            phase = PHASE.SUSPENDED;
          } else {
            scheduleTimer(delay);
          }
        } else {
          phase = PHASE.IDLE;
        }
      }
    }
  }

  const schedule = () => queue(delay);
  const stopRecovery = onBackgroundSyncAvailable(() => {
    if (phase === PHASE.DISPOSED) return;
    clearTimer();
    if (phase === PHASE.SCHEDULED) phase = PHASE.IDLE;
    queue(0);
  });

  return {
    schedule,
    dispose() {
      phase = PHASE.DISPOSED;
      clearTimer();
      stopRecovery();
    },
  };
}
