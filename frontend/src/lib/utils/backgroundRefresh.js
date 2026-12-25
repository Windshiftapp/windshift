import { surfaceError } from '../stores/toasts.svelte.js';
import {
  canRunBackgroundSync,
  isExpectedBackgroundSyncError,
  onBackgroundSyncAvailable,
} from './backgroundSync.js';

/** @typedef {'idle' | 'scheduled' | 'suspended' | 'running' | 'running-trailing' | 'disposed'} Phase */

/**
 * Coalesce view invalidations and retain one trailing refresh during slow reads.
 * Callers keep ownership of polling cadence.
 * @param {() => unknown} refresh
 * @param {{ delay?: number }} [options]
 */
export function createBackgroundRefresh(refresh, { delay = 250 } = {}) {
  /** @type {Phase} */
  let phase = 'idle';
  let timer = null;

  /** @param {Phase} next */
  function transition(next) {
    phase = next;
  }

  function isDisposed() {
    return phase === 'disposed';
  }

  function queue(wait) {
    if (phase === 'disposed' || phase === 'scheduled' || phase === 'running-trailing') return;
    if (phase === 'running') {
      transition('running-trailing');
      return;
    }
    if (!canRunBackgroundSync()) {
      transition('suspended');
      return;
    }
    transition('scheduled');
    timer = setTimeout(runScheduled, wait);
  }

  async function runScheduled() {
    timer = null;
    if (isDisposed()) return;
    if (!canRunBackgroundSync()) {
      transition('suspended');
      return;
    }
    transition('running');
    try {
      await refresh();
    } catch (error) {
      if (!isDisposed() && !isExpectedBackgroundSyncError(error)) {
        surfaceError(error, { silent: true, context: 'backgroundRefresh' });
      }
    } finally {
      if (!isDisposed()) {
        const hadTrailing = phase === 'running-trailing';
        transition('idle');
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
    if (phase === 'scheduled') transition('idle');
    queue(0);
  });

  return {
    schedule: () => queue(delay),
    dispose() {
      transition('disposed');
      if (timer !== null) clearTimeout(timer);
      timer = null;
      stopRecovery();
    },
  };
}
