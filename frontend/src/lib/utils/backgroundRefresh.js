import { surfaceError } from '../stores/toasts.svelte.js';
import {
  canRunBackgroundSync,
  isExpectedBackgroundSyncError,
  onBackgroundSyncAvailable,
} from './backgroundSync.js';

const PHASE = Object.freeze({
  IDLE: 'idle',
  SCHEDULED: 'scheduled',
  RUNNING: 'running',
  RUNNING_WITH_TRAILING: 'running-with-trailing',
  DISPOSED: 'disposed',
});

/** @typedef {(typeof PHASE)[keyof typeof PHASE]} Phase */

/**
 * Coalesce view invalidations and retain one trailing refresh during slow reads.
 * Callers keep ownership of polling cadence.
 * @param {() => unknown} refresh
 * @param {{ delay?: number }} [options]
 */
export function createBackgroundRefresh(refresh, { delay = 250 } = {}) {
  /** @type {Phase} */
  let phase = PHASE.IDLE;
  let timer = null;

  function isDisposed() {
    return phase === PHASE.DISPOSED;
  }

  function hasTrailing() {
    return phase === PHASE.RUNNING_WITH_TRAILING;
  }

  function queue(wait) {
    if (
      phase === PHASE.DISPOSED ||
      phase === PHASE.SCHEDULED ||
      phase === PHASE.RUNNING_WITH_TRAILING
    ) {
      return;
    }
    if (phase === PHASE.RUNNING) {
      phase = PHASE.RUNNING_WITH_TRAILING;
      return;
    }
    if (!canRunBackgroundSync()) return;
    phase = PHASE.SCHEDULED;
    timer = setTimeout(runScheduled, wait);
  }

  async function runScheduled() {
    timer = null;
    if (isDisposed()) return;
    if (!canRunBackgroundSync()) {
      phase = PHASE.IDLE;
      return;
    }
    phase = PHASE.RUNNING;
    try {
      await refresh();
    } catch (error) {
      if (!isDisposed() && !isExpectedBackgroundSyncError(error)) {
        surfaceError(error, { silent: true, context: 'backgroundRefresh' });
      }
    } finally {
      if (!isDisposed()) {
        const hadTrailing = hasTrailing();
        phase = PHASE.IDLE;
        if (hadTrailing) queue(delay);
      }
    }
  }

  const stopRecovery = onBackgroundSyncAvailable(() => {
    if (isDisposed()) return;
    if (timer !== null) {
      clearTimeout(timer);
      timer = null;
    }
    if (phase === PHASE.SCHEDULED) phase = PHASE.IDLE;
    queue(0);
  });

  return {
    schedule: () => queue(delay),
    dispose() {
      phase = PHASE.DISPOSED;
      if (timer !== null) clearTimeout(timer);
      timer = null;
      stopRecovery();
    },
  };
}
