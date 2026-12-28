import { onDestroy, tick, untrack } from 'svelte';
import { fromStore } from 'svelte/store';
import { useCollectionEventStream } from '../composables/useCollectionEventStream.svelte.js';
import { useLastSettled } from '../composables/useLastSettled.svelte.js';
import { hydrateCurrentWorkspaceFromSharedData } from '../services/authenticatedShellUI.js';
import { collectionStore } from '../stores/collectionContext.svelte.js';
import { resetScopedNavigation } from '../stores/scopedNavigation.js';
import { workspaceDataStore } from '../stores/workspaceDataStore.svelte.js';
import { loadWorkspaceGradient } from '../stores/workspaceGradient.svelte.js';
import { currentWorkspace, workspacesStore } from '../stores/workspaces.svelte.js';
import {
  mainAppNavigationIdentity,
  mainAppShellIdentity,
  resolveMainAppWorkspaceContext,
} from './mainAppWorkspaceContext.js';

const collectionViews = new Set(['board', 'backlog', 'list', 'tree', 'map', 'roadmap']);
const componentLoadedViews = new Set(['workspace-backlog', 'collection-backlog']);

/**
 * Scope of the items on a collection route. Their live updates follow the
 * route rather than the mounted view, so each navigation opens its stream
 * before the items are read.
 *
 * @param {{ kind: string, workspaceId?: number|string }} context
 * @param {{ view?: string, params?: Record<string, string> }} route
 * @returns {{ workspaceId: number|string|null, collectionId: number|string|null }|null}
 */
function collectionItemScope(context, route) {
  if (!collectionViews.has(route.view?.split('-').at(-1))) return null;
  if (context.kind === 'workspace') {
    return { workspaceId: context.workspaceId, collectionId: route.params?.collectionId ?? null };
  }
  if (context.kind === 'global-collection') {
    return { workspaceId: null, collectionId: route.params.id };
  }
  return null;
}

/**
 * Backlog waits for the component's iteration preferences so its first
 * request can use the final server-side partition instead of loading and
 * discarding an unscoped page first.
 *
 * @param {{ workspaceId: number|string|null, collectionId: number|string|null }|null} scope
 * @param {string|null} view
 */
function loadCollectionItems(scope, view) {
  if (!scope || componentLoadedViews.has(view)) return;
  void collectionStore.load(scope.workspaceId, scope.collectionId, view);
}

export function useMainAppWorkspaceContext(getRoute, getPersonalWorkspaceId) {
  const identity = $derived(mainAppNavigationIdentity(getRoute(), getPersonalWorkspaceId()));
  const shellIdentity = $derived(mainAppShellIdentity(getRoute(), getPersonalWorkspaceId()));
  const loadedWorkspace = fromStore(currentWorkspace);
  let activeIdentity = $state(null);
  let activeShellIdentity = $state(null);
  let refreshing = $state(false);
  const shellWorkspace = useLastSettled(
    () => loadedWorkspace.current,
    () => !refreshing || loadedWorkspace.current !== null
  );
  let ready = $state(false);
  let generation = $state(0);
  let request = 0;

  useCollectionEventStream(
    () => {
      const route = getRoute();
      const context = resolveMainAppWorkspaceContext(route, getPersonalWorkspaceId());
      const scope = collectionItemScope(context, route);
      if (!scope) return null;
      return scope.collectionId
        ? { kind: 'collection', id: scope.collectionId, session: identity }
        : { kind: 'workspace', id: scope.workspaceId, session: identity };
    },
    { onInvalidate: () => collectionStore.scheduleLocalReconciliation() }
  );

  // Remove outgoing content first so save-on-leave handlers still see its state.
  $effect.pre(() => {
    const key = identity;
    const shellKey = untrack(() => shellIdentity);
    const route = untrack(getRoute);
    const context = untrack(() => resolveMainAppWorkspaceContext(route, getPersonalWorkspaceId()));
    const token = ++request;
    untrack(() => {
      ready = false;
      generation += 1;
      void activate();
    });

    async function activate() {
      await tick();
      if (token !== request) return;
      const keepShell = shellKey === activeShellIdentity;
      refreshing = keepShell;
      if (!keepShell) activeShellIdentity = null;
      resetScopedNavigation({ keepWorkspaceGradient: keepShell });
      const itemScope = collectionItemScope(context, route);
      if (context.kind === 'workspace') {
        const hydration = hydrateCurrentWorkspaceFromSharedData(context.workspaceId);
        loadCollectionItems(itemScope, route.view);
        const hydrated = await hydration;
        if (token !== request) return;
        if (!hydrated) refreshing = false;
        await loadWorkspaceGradient(context.workspaceId);
      } else if (context.kind === 'personal-pending') {
        void workspacesStore.loadPersonalWorkspace();
      } else if (context.kind === 'global-collection') {
        const initialization = workspaceDataStore.initializeGlobal();
        loadCollectionItems(itemScope, route.view);
        await initialization;
      }
      if (token !== request) return;
      activeIdentity = key;
      activeShellIdentity = shellKey;
      refreshing = false;
      ready = true;
    }
  });

  onDestroy(() => {
    request += 1;
    resetScopedNavigation();
  });

  return {
    get ready() {
      return ready && activeIdentity === identity;
    },
    get shellReady() {
      return activeShellIdentity === shellIdentity;
    },
    get shellWorkspace() {
      return shellWorkspace.current;
    },
    get generation() {
      return generation;
    },
  };
}
