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

  /** @type {'idle' | 'tracking' | 'pulling' | 'pulling-disarmed' | 'refreshing'} */
  let phase = $state('idle');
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
    if (phase === 'refreshing') return;
    // Only pull from the top.
    const el = getTarget();
    if (!el || el.scrollTop > 0) {
      if (phase === 'tracking') phase = 'idle';
      else if (phase === 'pulling') phase = 'pulling-disarmed';
      return;
    }
    const touch = e.touches[0];
    startY = touch.clientY;
    if (phase === 'idle') phase = 'tracking';
    else if (phase === 'pulling-disarmed') phase = 'pulling';
  }

  function onTouchMove(e) {
    if (phase !== 'tracking' && phase !== 'pulling') return;
    const touch = e.touches[0];
    const delta = touch.clientY - startY;
    if (delta <= 0) {
      // Dragging up — reset and let the browser scroll normally.
      if (phase === 'pulling') phase = 'tracking';
      pullDistance = 0;
      return;
    }
    // The container is at the top and the drag is downward: claim the gesture
    // so the page doesn't also rubber-band-scroll, and translate the content.
    if (e.cancelable) e.preventDefault();
    phase = 'pulling';
    pullDistance = clamp(resistanceOffset(delta), maxPull);
  }

  async function onTouchEnd() {
    if (phase !== 'tracking' && phase !== 'pulling') return;
    const shouldRefresh = phase === 'pulling' && pullDistance >= threshold;
    if (!shouldRefresh) {
      // Under threshold — snap back without firing.
      phase = 'idle';
      pullDistance = 0;
      return;
    }
    phase = 'refreshing';
    pullDistance = threshold;
    try {
      await onRefresh();
    } finally {
      phase = 'idle';
      pullDistance = 0;
    }
  }

  function onTouchCancel() {
    if (phase !== 'refreshing') phase = 'idle';
    pullDistance = 0;
  }

  $effect(() => {
    const el = getTarget();
    if (!el) return;
    // passive:false so preventDefault can stop the native overscroll on pull.
    el.addEventListener('touchstart', onTouchStart, { passive: true });
    el.addEventListener('touchmove', onTouchMove, { passive: false });
    el.addEventListener('touchend', onTouchEnd, { passive: true });
    el.addEventListener('touchcancel', onTouchCancel, { passive: true });
    return () => {
      el.removeEventListener('touchstart', onTouchStart);
      el.removeEventListener('touchmove', onTouchMove);
      el.removeEventListener('touchend', onTouchEnd);
      el.removeEventListener('touchcancel', onTouchCancel);
    };
  });

  return {
    get pulling() {
      return phase === 'pulling' || phase === 'pulling-disarmed';
    },
    get pullDistance() {
      return pullDistance;
    },
    get refreshing() {
      return phase === 'refreshing';
    },
    get threshold() {
      return threshold;
    },
  };
}
