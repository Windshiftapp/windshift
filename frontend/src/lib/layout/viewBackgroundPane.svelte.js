import { untrack } from 'svelte';

/**
 * Live appearance override for the shell's stationary background pane.
 *
 * The pane lives in the app shell, outside the scrolling <main> surface, so a
 * custom image is painted once instead of being repainted on every scroll frame
 * (WI-2515). The route's saved appearance is the baseline (viewAppearance.js);
 * this registry is only for views that paint something the route cannot
 * describe, such as the look-and-feel editor's unsaved preview (WI-2580).
 *
 * Registrations form a stack: the most recently registered view wins, and
 * unmounting it falls back to the view underneath. A registration is only
 * considered while its owning route view is current, so a route swap drops the
 * outgoing override on the first paint instead of waiting for the old view's
 * unmount (which can trail the new view by a frame).
 *
 * Requests are read-only closures so the shell re-evaluates them with the
 * owning view's reactivity instead of the view writing state on every change.
 *
 * @typedef {Object} PaneBackgroundRequest
 * @property {string} view Route view that owns this registration.
 * @property {() => string} style CSS declarations for the pane. Use the
 *   stationary (non-fixed) variant so the image does not repaint while content
 *   scrolls.
 * @property {() => boolean} dotGrid Whether the pane may show the default dot
 *   grid. An inline `background` shorthand in `style` supersedes it, matching
 *   the behaviour of the views that used to paint this themselves.
 */

/**
 * Context flag set by the app shell. Views render standalone (the design-system
 * viewer) fall back to painting their own background.
 */
export const VIEW_BACKGROUND_PANE_CONTEXT = 'windshift:view-background-pane';

/**
 * `$state.raw`: the requests hold closures and must keep their identity so the
 * unregister callback can find its own entry. A deep `$state` proxy would make
 * `entry !== request` always true and leak every registration.
 * @type {PaneBackgroundRequest[]}
 */
let stack = $state.raw([]);

/**
 * @param {PaneBackgroundRequest} request
 * @returns {() => void} unregister callback, safe to call more than once
 */
export function registerPaneBackground(request) {
  // `untrack`: registering from a `$effect.pre` must not make the effect depend
  // on the stack it just mutated, or the effect would invalidate itself forever.
  stack = untrack(() => [...stack, request]);
  let registered = true;
  return () => {
    if (!registered) return;
    registered = false;
    stack = untrack(() => stack.filter((entry) => entry !== request));
  };
}

/**
 * @param {string} view Route view that owns the registration.
 * @returns {PaneBackgroundRequest | null}
 */
export function paneBackground(view) {
  for (let index = stack.length - 1; index >= 0; index -= 1) {
    if (stack[index].view === view) return stack[index];
  }
  return null;
}
