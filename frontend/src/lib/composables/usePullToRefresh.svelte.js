const PHASE = Object.freeze({
  IDLE: 'idle',
  TRACKING: 'tracking',
  PULLING: 'pulling',
  REFRESHING: 'refreshing',
});

/** @typedef {(typeof PHASE)[keyof typeof PHASE]} GesturePhase */

/**
 * Adds pull-to-refresh to a scroll container. It engages only at scroll top,
 * damps and caps the gesture, and ignores pulls while refresh is in flight.
 * Call from an $effect so listeners follow the target lifecycle.
 *
 * @param {() => HTMLElement|null} getTarget
 * @param {() => Promise<void>|void} onRefresh
 * @param {{ threshold?: number, maxPull?: number, resistance?: number }} [opts]
 * @returns {{ pulling: boolean, pullDistance: number, refreshing: boolean, threshold: number }}
 */
export function usePullToRefresh(getTarget, onRefresh, opts = {}) {
  const threshold = opts.threshold ?? 64;
  const maxPull = opts.maxPull ?? 96;
  const resistance = opts.resistance ?? 2;

  /** @type {GesturePhase} */
  let phase = $state(PHASE.IDLE);
  let pullDistance = $state(0);
  let startY = 0;

  function resistanceOffset(raw) {
    if (raw <= 0) return 0;
    // Dampen fast pulls.
    return raw / resistance;
  }

  function clamp(value, max) {
    return Math.min(Math.max(value, 0), max);
  }

  function onTouchStart(e) {
    if (phase === PHASE.REFRESHING) return;
    // Only pull from the top.
    const el = getTarget();
    if (!el || el.scrollTop > 0) {
      cancelPull();
      return;
    }
    const touch = e.touches[0];
    startY = touch.clientY;
    if (phase === PHASE.IDLE) phase = PHASE.TRACKING;
  }

  function onTouchMove(e) {
    if (phase !== PHASE.TRACKING && phase !== PHASE.PULLING) return;
    const touch = e.touches[0];
    const delta = touch.clientY - startY;
    if (delta <= 0) {
      // Dragging up — reset and let the browser scroll normally.
      phase = PHASE.TRACKING;
      pullDistance = 0;
      return;
    }
    // The container is at the top and the drag is downward: claim the gesture
    // so the page doesn't also rubber-band-scroll, and translate the content.
    if (e.cancelable) e.preventDefault();
    phase = PHASE.PULLING;
    pullDistance = clamp(resistanceOffset(delta), maxPull);
  }

  async function onTouchEnd() {
    if (phase === PHASE.REFRESHING) return;
    if (phase !== PHASE.PULLING || pullDistance < threshold) {
      cancelPull();
      return;
    }
    phase = PHASE.REFRESHING;
    pullDistance = threshold;
    try {
      await onRefresh();
    } finally {
      phase = PHASE.IDLE;
      pullDistance = 0;
    }
  }

  function cancelPull() {
    if (phase !== PHASE.REFRESHING) phase = PHASE.IDLE;
    pullDistance = 0;
  }

  $effect(() => {
    const el = getTarget();
    if (!el) return;
    // passive:false so preventDefault can stop the native overscroll on pull.
    el.addEventListener('touchstart', onTouchStart, { passive: true });
    el.addEventListener('touchmove', onTouchMove, { passive: false });
    el.addEventListener('touchend', onTouchEnd, { passive: true });
    el.addEventListener('touchcancel', cancelPull, { passive: true });
    return () => {
      el.removeEventListener('touchstart', onTouchStart);
      el.removeEventListener('touchmove', onTouchMove);
      el.removeEventListener('touchend', onTouchEnd);
      el.removeEventListener('touchcancel', cancelPull);
    };
  });

  return {
    get pulling() {
      return phase === PHASE.PULLING;
    },
    get pullDistance() {
      return pullDistance;
    },
    get refreshing() {
      return phase === PHASE.REFRESHING;
    },
    get threshold() {
      return threshold;
    },
  };
}
