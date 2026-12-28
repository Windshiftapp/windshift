const PHASE = Object.freeze({
  IDLE: 'idle',
  LOADING: 'loading',
  READY: 'ready',
  ERROR: 'error',
});

/**
 * @typedef {{ phase: typeof PHASE.IDLE | typeof PHASE.LOADING | typeof PHASE.READY }
 *   | { phase: typeof PHASE.ERROR, error: string }} RequestState
 */

/**
 * Tracks the latest request independently of the data retained across reloads.
 * The loading snapshot doubles as the request token until it is replaced.
 * @param {Function} fetchFn - Async function that fetches data
 */
export function createAsyncLoader(fetchFn) {
  let data = $state([]);
  /** @type {RequestState} */
  let request = $state.raw({ phase: PHASE.IDLE });
  let disposed = false;

  async function run() {
    /** @type {RequestState} */
    const current = { phase: PHASE.LOADING };
    request = current;

    try {
      const result = await fetchFn();
      if (disposed || request !== current) return;
      data = result || [];
      request = { phase: PHASE.READY };
    } catch (e) {
      // Navigation can destroy the owner or abort its in-flight request.
      if (disposed || request !== current || e?.name === 'AbortError') return;
      console.error('Failed to load data:', e);
      const error = e.message || 'Failed to load data';
      data = [];
      request = { phase: PHASE.ERROR, error };
    } finally {
      if (request === current) request = { phase: PHASE.IDLE };
    }
  }

  async function load() {
    if (request.phase === PHASE.LOADING || disposed) return;
    await run();
  }

  // Reload even when a load is already in flight. Callers use this when the
  // loader's inputs (for example a workspace scope) change.
  async function reload() {
    if (disposed) return;
    await run();
  }

  async function refetch() {
    data = [];
    await reload();
  }

  function dispose() {
    disposed = true;
  }

  return {
    get data() {
      return data;
    },
    get loading() {
      return request.phase === PHASE.LOADING;
    },
    get error() {
      return request.phase === PHASE.ERROR ? request.error : null;
    },
    load,
    reload,
    refetch,
    dispose,
  };
}
