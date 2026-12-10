/**
 * Which appearance the shell paints on the stationary background pane for a
 * route view.
 *
 * The map is the single source of truth, so the shell can paint the incoming
 * appearance before the view mounts instead of waiting for a registration.
 * Views that need a live preview (the look-and-feel editor) register an
 * override through `viewBackgroundPane.svelte.js`.
 *
 * @typedef {Object} PaneAppearance
 * @property {'workspace' | 'dashboard'} source Saved appearance to paint.
 * @property {boolean} [contextVars] Apply the source's glass tokens to the
 *   scroll surface. Defaults to true for `workspace`, false otherwise.
 * @property {boolean} [dotGrid] Show the default dot grid. Defaults to the
 *   source's `!hasCustomBackground`.
 */

/** @type {PaneAppearance} */
const WORKSPACE = { source: 'workspace' };
/** @type {PaneAppearance} */
const WORKSPACE_NO_DOTS = { source: 'workspace', dotGrid: false };
/** @type {PaneAppearance} */
const WORKSPACE_PLAIN = { source: 'workspace', dotGrid: false, contextVars: false };
/** @type {PaneAppearance} */
// Dashboard backgrounds are user-selected paint; never add the shared workspace
// dot grid on top of them (the grid makes image presets look unchanged).
const DASHBOARD = { source: 'dashboard', dotGrid: false };

/** @type {Record<string, PaneAppearance>} */
const VIEW_APPEARANCE = {
  'workspace-board': WORKSPACE,
  'collection-board': WORKSPACE,
  'workspace-backlog': WORKSPACE,
  'collection-backlog': WORKSPACE,
  'workspace-list': WORKSPACE,
  'collection-list': WORKSPACE,
  'workspace-tree': WORKSPACE,
  'collection-tree': WORKSPACE,
  'workspace-map': WORKSPACE,
  'collection-map': WORKSPACE,
  'workspace-roadmap': WORKSPACE,
  'collection-roadmap': WORKSPACE,
  'workspace-overview': WORKSPACE,
  'workspace-detail': WORKSPACE,
  'workspace-board-config': WORKSPACE_NO_DOTS,
  'collection-board-config': WORKSPACE_NO_DOTS,
  'workspace-queue': WORKSPACE,
  'workspace-look-and-feel': WORKSPACE_PLAIN,
  homepage: DASHBOARD,
};

/** @param {string | null | undefined} view */
export function paneAppearanceForView(view) {
  return (view && VIEW_APPEARANCE[view]) || null;
}
