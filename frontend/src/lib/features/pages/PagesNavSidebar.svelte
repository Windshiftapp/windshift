<script>
  import { onDestroy, untrack } from 'svelte';
  import { draggable, dropTargetForElements } from '@atlaskit/pragmatic-drag-and-drop/element/adapter';
  import { attachInstruction, extractInstruction } from '@atlaskit/pragmatic-drag-and-drop-hitbox/tree-item';
  import { isSelfOrDescendant, orderPagesDepthFirst } from './pageHierarchy.js';
  import { pages as pagesApi } from '../../api/pages.js';
  import { navigate, currentRoute } from '../../router.js';
  import { t } from '../../stores/i18n.svelte.js';
  import { confirm } from '../../composables/useConfirm.js';
  import { errorToast } from '../../stores/toasts.svelte.js';
  import Plus from '@tabler/icons-svelte-runes/icons/plus';
  import Dots from '@tabler/icons-svelte-runes/icons/dots';
  import Book from '@tabler/icons-svelte-runes/icons/book';
  import X from '@tabler/icons-svelte-runes/icons/x';
  import Search from '@tabler/icons-svelte-runes/icons/search';
  import ChevronsDown from '@tabler/icons-svelte-runes/icons/chevrons-down';
  import ChevronsUp from '@tabler/icons-svelte-runes/icons/chevrons-up';
  import Archive from '@tabler/icons-svelte-runes/icons/archive';
  import DropdownMenu from '../../layout/DropdownMenu.svelte';
  import ScrollableSidebar from '../../layout/ScrollableSidebar.svelte';
  import EmptyState from '../../components/EmptyState.svelte';
  import Lozenge from '../../components/Lozenge.svelte';
  import Tooltip from '../../components/Tooltip.svelte';
  import TreeView from '../../components/TreeView.svelte';
  import Input from '../../components/Input.svelte';
  import PageMoveDialog from './PageMoveDialog.svelte';
  import PagePermissionsDialog from './PagePermissionsDialog.svelte';
  import PageLabelPicker from './PageLabelPicker.svelte';
  import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
  import { workspaceIconMap } from '../../utils/icons.js';
  import { safeCssColor } from '../../utils/sanitize';
  import { pagesTreeRefresh } from './pagesTreeRefresh.svelte.js';
  import { pagesFocusTitle } from './pagesFocusTitle.svelte.js';
  import { pagesFilter } from './pagesFilter.svelte.js';
  import { buildRequirementKeyByPageId } from '../requirements/requirementKeyMap.js';

  import { viewSettingsStore } from '../../stores/viewSettings.svelte.js';
  import Button from '../../components/Button.svelte';

  let { workspaceId, embedded = false, requirementsOnly = false } = $props();
  const heading = $derived(t(requirementsOnly ? 'requirements.navTitle' : 'pages.treeHeading'));
  const addLabel = $derived(t(requirementsOnly ? 'requirements.create' : 'pages.addPageAria'));

  let pages = $state([]);
  // Caller's effective level per page id ('view'|'edit'|'admin'), loaded
  // alongside the tree. Empty while loading or on failure; gates the row
  // kebab so viewers don't see actions the server would reject.
  let effectiveLevels = $state(/** @type {Map<number, string>} */ (new Map()));
  let loading = $state(true);
  let creating = $state(false);
  let moveDialogOpen = $state(false);
  let moveDialogPage = $state(null);
  let permsDialogOpen = $state(false);
  let permsDialogPage = $state(null);
  let dndState = $state(new Map());
  let dwellExpandTimer;
  let dwellExpandPageId = null;

  // Cache of workspace labels keyed by id. Populated lazily on first
  // page-tree load by walking the preloaded `labels` arrays on each page.
  // Lets the filter row render colored chips for active filters even when
  // the picker popover is closed.
  let labelLookup = $state(/** @type {Map<number, any>} */ (new Map()));
  let documents = $state(new Map());
  const documentPageIds = $derived.by(() => {
    if (!requirementsOnly) return null;
    const ids = new Set();
    for (const page of pages) {
      if (!documents.has(page.id)) continue;
      ids.add(page.id);
      for (const id of (page.path || '').split('/').filter(Boolean)) ids.add(Number(id));
    }
    return ids;
  });
  const treePages = $derived(documentPageIds ? pages.filter((page) => documentPageIds.has(page.id)) : pages);

  // Set of page ids whose subtree is currently shown. Persisted to
  // localStorage per workspace; first visit defaults to "every root
  // expanded, every nested subtree collapsed". The set stores expanded
  // ids (not collapsed) because the default seed is small (one entry per
  // root) and only grows as the user opens subtrees.
  let expandedIds = $state(/** @type {Set<number>} */ (new Set()));

  function expandedStorageKey(wsId) {
    return `${requirementsOnly ? 'requirements' : 'pages'}Tree_expanded_${wsId}`;
  }

  function loadExpanded(wsId, rootIds) {
    if (typeof localStorage === 'undefined') return new Set(rootIds);
    try {
      const raw = localStorage.getItem(expandedStorageKey(wsId));
      if (raw == null) return new Set(rootIds);
      const parsed = JSON.parse(raw);
      return new Set(Array.isArray(parsed) ? parsed.map(Number) : []);
    } catch {
      return new Set(rootIds);
    }
  }

  function persistExpanded() {
    if (typeof localStorage === 'undefined') return;
    try {
      localStorage.setItem(
        expandedStorageKey(workspaceId),
        JSON.stringify(Array.from(expandedIds)),
      );
    } catch {
      // Storage quota / private-window fallback: ignore — collapse state
      // gracefully degrades to in-memory only for this session.
    }
  }

  function toggleNode(pageId) {
    const next = new Set(expandedIds);
    if (next.has(pageId)) next.delete(pageId);
    else next.add(pageId);
    expandedIds = next;
    persistExpanded();
  }

  function expandAll() {
    expandedIds = new Set(pages.map((p) => p.id));
    persistExpanded();
  }

  function collapseAll() {
    expandedIds = new Set();
    persistExpanded();
  }

  // Reset the per-workspace filter when the workspace id changes — filters
  // are session-only and a workspace switch shouldn't carry a stale label
  // set into a workspace where those ids don't exist.
  $effect(() => {
    pagesFilter.reset(workspaceId);
  });

  let filterLabelIds = $derived(pagesFilter.labelIds);
  let activeFilterLabels = $derived(
    Array.from(filterLabelIds)
      .map((id) => labelLookup.get(id))
      .filter(Boolean)
  );

  // Visibility filter: when no filters are active, every page is visible.
  // Otherwise, a page is visible iff its own labels intersect the filter set
  // OR it is an ancestor of a matching page (kept for tree context). Ancestor
  // detection uses the materialized `path` field that the backend stamps on
  // every page row.
  let labelVisibleIds = $derived.by(() => {
    if (filterLabelIds.size === 0) return null; // null means "show everything"
    const visible = new Set();
    for (const page of pages) {
      const hit = (page.labels || []).some((l) => filterLabelIds.has(l.id));
      if (!hit) continue;
      visible.add(page.id);
      // Walk the path "1/4/9/" → ancestor ids 1, 4, 9.
      const segments = (page.path || '').split('/').filter(Boolean);
      for (const seg of segments) {
        const ancestorId = Number(seg);
        if (Number.isFinite(ancestorId)) visible.add(ancestorId);
      }
    }
    return visible;
  });

  // Combined visibility: a page is visible iff every active filter says so.
  // Label + title search compose with AND semantics — both filters must
  // include the page (or its descendant chain) for it to survive.
  let visibleIds = $derived.by(() => {
    if (labelVisibleIds === null && titleMatchIds === null) return null;
    if (labelVisibleIds === null) return titleMatchIds;
    if (titleMatchIds === null) return labelVisibleIds;
    const intersection = new Set();
    for (const id of labelVisibleIds) {
      if (titleMatchIds.has(id)) intersection.add(id);
    }
    return intersection;
  });

  function isLabelHit(page) {
    return (page.labels || []).some((l) => filterLabelIds.has(l.id));
  }

  function isPageHit(page) {
    // "Hit" = matches every active filter, not just an ancestor of a match.
    const titleOK = titleMatchIds === null || isSearchHit(page);
    const labelOK = filterLabelIds.size === 0 || isLabelHit(page);
    return titleOK && labelOK;
  }

  function isAncestorOnly(page) {
    if (requirementsOnly && !documents.has(page.id)) return true;
    // Visible only because of the ancestor-context rule; rendered dimmer
    // so the user can tell which rows are the actual matches.
    if (visibleIds === null) return false;
    return visibleIds.has(page.id) && !isPageHit(page);
  }

  function pageRowClass(ctx) {
    const dropMode = dndState.get(ctx.key)?.dropMode;
    const classes = [];
    if (isAncestorOnly(ctx.node)) classes.push('dimmed');
    if (dropMode === 'top') classes.push('drop-top');
    else if (dropMode === 'bottom') classes.push('drop-bottom');
    else if (dropMode === 'child') classes.push('drop-on');
    return classes.join(' ');
  }

  function pageRowAttrs(ctx) {
    const page = ctx.node;
    const hasChildren = (childCountById.get(page.id) || 0) > 0;
    const isExpanded = effectiveExpanded.has(page.id);
    const isOver = dndState.get(page.id)?.over;
    const dropMode = dndState.get(page.id)?.dropMode;
    return {
      'data-page-row': page.id,
      'data-page-id': page.id,
      'data-expanded': hasChildren ? String(isExpanded) : undefined,
      'data-drop-mode': isOver ? dropMode : undefined,
    };
  }

  // Number of direct children per page id. Drives the per-row chevron
  // (only render it on rows that actually have children).
  let childCountById = $derived.by(() => {
    const m = new Map();
    for (const p of treePages) {
      const parent = p.parent_id;
      if (parent == null) continue;
      m.set(parent, (m.get(parent) || 0) + 1);
    }
    return m;
  });

  // id -> page lookup, rebuilt once per render. The DnD wiring resolves a
  // page by id for every rendered row (and again inside canDrop /
  // handleDrop); a Map makes each lookup O(1) instead of pages.find O(n)
  // per call — pages.find per row is what made setupDnd O(n^2) per tree
  // mutation (~1M ops at 1000 nodes).
  let pageById = $derived.by(() => {
    const m = new Map();
    for (const p of pages) m.set(p.id, p);
    return m;
  });

  // Filters virtually expand matching ancestors without changing saved collapse
  // state, which returns when the filter clears.
  let effectiveExpanded = $derived.by(() => {
    if (visibleIds === null) return expandedIds;
    const out = new Set(expandedIds);
    for (const id of visibleIds) out.add(id);
    return out;
  });

  function isCollapseHidden(page) {
    if (!page.path) return false; // root pages are never hidden by collapse
    const segments = page.path.split('/').filter(Boolean);
    for (const seg of segments) {
      if (!effectiveExpanded.has(Number(seg))) return true;
    }
    return false;
  }

  // Render only visible rows, avoiding hidden subtree DOM nodes and ensuring
  // drag/drop sees only draggable rows.
  let visibleRows = $derived.by(() => {
    const out = [];
    for (const page of treePages) {
      if (visibleIds !== null && !visibleIds.has(page.id)) continue;
      if (isCollapseHidden(page)) continue;
      out.push(page);
    }
    return out;
  });

  let treeNodes = $derived.by(() =>
    visibleRows.map((page) => ({
      ...page,
      hasChildren: (childCountById.get(page.id) || 0) > 0,
    }))
  );

  function onFilterToggle(label) {
    labelLookup.set(label.id, label);
    labelLookup = labelLookup; // trigger reactivity
    pagesFilter.toggle(workspaceId, label.id);
  }

  function removeFilter(labelId) {
    pagesFilter.remove(workspaceId, labelId);
  }

  function clearFilters() {
    pagesFilter.clear(workspaceId);
  }

  // --- title search ---
  // Local search filter on page titles. Client-side substring match
  // (case-insensitive) over the already-loaded tree — fast, no extra
  // round-trip. The input lives in a toggleable row revealed by the
  // search icon in the header so the default sidebar stays compact.
  let searchOpen = $state(false);
  let searchQuery = $state('');
  let searchInputEl = $state(null);

  function toggleSearch() {
    searchOpen = !searchOpen;
    if (searchOpen) {
      // Focus on next tick so the input mounts first.
      setTimeout(() => searchInputEl?.focus(), 0);
    } else {
      searchQuery = '';
    }
  }

  function clearSearch() {
    searchQuery = '';
    searchInputEl?.focus();
  }

  function onSearchKeydown(e) {
    if (e.key === 'Escape') {
      e.preventDefault();
      searchOpen = false;
      searchQuery = '';
    }
  }

  // Title-match: case-insensitive substring on each page's title. Pages
  // that don't match are hidden; ancestors of matches stay visible for
  // tree context (same rule the label filter uses).
  let titleMatchIds = $derived.by(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return null;
    const visible = new Set();
    for (const page of treePages) {
      if (!matchesTitleOrKey(page, q)) continue;
      visible.add(page.id);
      const segments = (page.path || '').split('/').filter(Boolean);
      for (const seg of segments) {
        const ancestorId = Number(seg);
        if (Number.isFinite(ancestorId)) visible.add(ancestorId);
      }
    }
    return visible;
  });

  function matchesTitleOrKey(page, q) {
    return page.title?.toLowerCase().includes(q) || documents.get(page.id)?.key?.toLowerCase().includes(q);
  }

  function isSearchHit(page) {
    if (titleMatchIds === null) return false;
    const q = searchQuery.trim().toLowerCase();
    return Boolean(q) && matchesTitleOrKey(page, q);
  }

  // The currently active page id comes from the route param, not local state —
  // navigating back/forward (or PagesView selecting via a different path) must
  // keep the sidebar's highlight in sync.
  let activePageId = $derived.by(() => {
    if (!requirementsOnly) return Number($currentRoute.params.pageId) || null;
    const number = Number($currentRoute.params.requirementNumber);
    return treePages.find((page) => documents.get(page.id)?.requirement_number === number)?.id ?? null;
  });

  $effect(() => {
    const route = $currentRoute;
    if (!requirementsOnly || loading || route.view !== 'workspace-requirements' ||
      route.params.requirementNumber || route.query.view === 'register') return;
    const first = treePages.find((page) => documents.has(page.id));
    if (first) navigate(documentUrl(first.id), { replace: true });
  });

  let lastRevealedPath = null;
  $effect(() => {
    const id = activePageId;
    const lookup = pageById;
    if (id == null) {
      lastRevealedPath = null;
      return;
    }
    const page = lookup.get(id);
    if (!page) return; // tree not loaded yet, or page not in this workspace
    const path = `${page.path}:${id}`;
    if (lastRevealedPath === path) return;
    lastRevealedPath = path;
    untrack(() => {
      const ancestorIds = (page.path || '')
        .split('/')
        .filter(Boolean)
        .map(Number)
        .filter((a) => Number.isFinite(a) && !expandedIds.has(a));
      if (ancestorIds.length === 0) return;
      const next = new Set(expandedIds);
      for (const a of ancestorIds) next.add(a);
      expandedIds = next;
      persistExpanded();
    });
  });

  onDestroy(() => {
    clearDwellExpand();
  });

  // Initial load + external refresh in one effect. Reading
  // `pagesTreeRefresh.tick` makes the effect re-run when it bumps; the
  // effect's first invocation handles the mount-time load. Critically we
  // do NOT read `loading` here — loadTree() mutates it, which would
  // self-retrigger the effect into an infinite loop.
  $effect(() => {
    pagesTreeRefresh.tick;
    loadTree();
  });

  // A title-only save patches the one renamed node in place rather than
  // refetching the whole tree — no network call, no expand/collapse reseed,
  // no DnD re-wire, no flash. A no-op if the page isn't in the loaded tree.
  $effect(() => {
    const r = pagesTreeRefresh.renamed;
    if (!r) return;
    const node = pages.find((p) => p.id === r.id);
    if (node && node.title !== r.title) {
      node.title = r.title;
      pages = pages;
    }
  });

  let treeRequest = 0;
  async function loadTree() {
    const request = ++treeRequest;
    loading = true;
    try {
      const [tree, levels, keys] = await Promise.all([
        pagesApi.getAll(workspaceId),
        pagesApi.getEffectiveLevels(workspaceId).catch(() => null),
        viewSettingsStore.requirementsEnabled(workspaceId) ? buildRequirementKeyByPageId(workspaceId) : new Map(),
      ]);
      if (request !== treeRequest) return;
      pages = orderPagesDepthFirst(tree || []);
      documents = keys;
      // A failed levels lookup degrades to hiding management actions for
      // this pass; the server still enforces everything.
      effectiveLevels = new Map(
        Object.entries(levels || {}).map(([id, level]) => [Number(id), String(level)]),
      );
      // Cache every label we encounter so the filter row can render names
      // + colors for active filters without an extra round-trip.
      for (const page of pages) {
        for (const label of page.labels || []) {
          labelLookup.set(label.id, label);
        }
      }
      labelLookup = labelLookup;

      // Seed expanded state from localStorage; on a workspace's first
      // visit the seed is just the root ids so the tree opens with the
      // top level visible and every nested subtree collapsed.
      const rootIds = pages
        .filter((page) => page.parent_id == null)
        .map((page) => page.id)
        .filter((id) => Number.isFinite(id));
      expandedIds = loadExpanded(workspaceId, rootIds);
    } catch (err) {
      errorToast(err?.message || t('pages.errorLoadTree'));
    } finally {
      if (request === treeRequest) loading = false;
    }
  }

  function documentUrl(id) {
    const number = requirementsOnly && documents.get(id)?.requirement_number;
    return number ? `/workspaces/${workspaceId}/requirements/${number}` : `/workspaces/${workspaceId}/pages/${id}`;
  }

  function selectPage(id) {
    if (requirementsOnly && !documents.has(id)) {
      toggleNode(id);
      return;
    }
    // Selecting a page opens its own subtree so its direct children are
    // immediately available. Descendant subtrees keep their existing state.
    if ((childCountById.get(id) || 0) > 0 && !expandedIds.has(id)) {
      expandedIds = new Set(expandedIds).add(id);
      persistExpanded();
    }
    navigate(documentUrl(id));
  }

  async function createPage(parentId) {
    if (requirementsOnly) {
      navigate(`/workspaces/${workspaceId}/requirements/new${parentId ? `?parent=${parentId}` : ''}`);
      return;
    }
    if (creating) return;
    creating = true;
    try {
      const page = await pagesApi.createPage(workspaceId, {
        title: t('pages.untitled'),
        content: '',
        parentId: parentId ?? null,
      });
      // Auto-expand the parent so the new child row is visible after
      // loadTree() reseeds expandedIds from localStorage. Without this,
      // adding a child under a collapsed (or never-expanded) parent
      // would create a row the user can't see.
      if (parentId != null && !expandedIds.has(parentId)) {
        expandedIds = new Set(expandedIds).add(parentId);
        persistExpanded();
      }
      pagesFocusTitle.request(page.id);
      navigate(`/workspaces/${workspaceId}/pages/${page.id}`);
      await loadTree();
    } catch (err) {
      errorToast(err?.message || t('pages.errorCreate'));
    } finally {
      creating = false;
    }
  }

  async function archivePage(page) {
    const ok = await confirm({
      title: t('pages.archiveTitle', { title: page.title }),
      message: t('pages.archiveMessage'),
      confirmText: t('pages.archiveConfirm'),
      cancelText: t('common.cancel'),
      variant: 'danger',
    });
    if (!ok) return;
    try {
      await pagesApi.archivePage(workspaceId, page.id);
      if (activePageId === page.id) {
        navigate(`/workspaces/${workspaceId}/${requirementsOnly ? 'requirements' : 'pages'}`);
      }
      await loadTree();
    } catch (err) {
      errorToast(err?.message || t('pages.errorArchive'));
    }
  }

  function requestRename(page) {
    if (activePageId !== page.id) {
      navigate(documentUrl(page.id));
    }
    pagesFocusTitle.request(page.id);
  }

  // Effective level of a page for the current caller: 'view' | 'edit' |
  // 'admin'. Levels lagging behind a failed lookup read as no access.
  function levelOf(page) {
    return effectiveLevels.get(page.id) || '';
  }

  function kebabItems(page) {
    // Mirror the server's write contract: rename/move need edit on the
    // page, add-child needs a create-capable caller plus edit on the
    // parent, permissions need admin, archive needs admin and page.delete.
    const level = levelOf(page);
    const canEdit = level === 'edit' || level === 'admin';
    const canCreate = canEdit && workspacePermissions.canCreatePages(workspaceId);
    const items = [];
    if (canCreate) {
      items.push({ id: 'add-child', type: 'regular', icon: Plus, title: t('pages.menuAddChild'), testid: 'page-kebab-add-child', onClick: () => createPage(page.id) });
    }
    if (canEdit) {
      items.push({ id: 'rename', type: 'regular', title: t('pages.menuRename'), testid: 'page-kebab-rename', onClick: () => requestRename(page) });
      items.push({ id: 'move', type: 'regular', title: t('pages.menuMove'), testid: 'page-kebab-move', onClick: () => { moveDialogPage = page; moveDialogOpen = true; } });
    }
    if (level === 'admin') {
      items.push({ id: 'permissions', type: 'regular', title: t('pages.menuPermissions'), testid: 'page-kebab-permissions', onClick: () => { permsDialogPage = page; permsDialogOpen = true; } });
    }
    if (level === 'admin' && workspacePermissions.canDeletePages(workspaceId)) {
      if (items.length > 0) items.push({ id: 'divider', type: 'divider' });
      items.push({ id: 'archive', type: 'regular', title: t('pages.menuArchive'), color: 'var(--ds-text-danger)', testid: 'page-kebab-archive', onClick: () => archivePage(page) });
    }
    return items;
  }

  // --- DnD ---

  function clearDwellExpand(pageId = null) {
    if (pageId != null && dwellExpandPageId !== pageId) return;
    if (dwellExpandTimer) clearTimeout(dwellExpandTimer);
    dwellExpandTimer = undefined;
    dwellExpandPageId = null;
  }

  function instructionDropMode(instruction) {
    if (instruction?.type === 'reorder-above') return 'top';
    if (instruction?.type === 'reorder-below') return 'bottom';
    if (instruction?.type === 'make-child') return 'child';
    return null;
  }

  function scheduleDwellExpand(pageId, dropMode) {
    const canExpand =
      dropMode === 'child' &&
      (childCountById.get(pageId) || 0) > 0 &&
      !expandedIds.has(pageId);
    if (!canExpand) {
      clearDwellExpand(pageId);
      return;
    }
    if (dwellExpandPageId === pageId && dwellExpandTimer) return;

    clearDwellExpand();
    dwellExpandPageId = pageId;
    dwellExpandTimer = setTimeout(() => {
      const next = new Set(expandedIds);
      next.add(pageId);
      expandedIds = next;
      persistExpanded();
      dwellExpandTimer = undefined;
      dwellExpandPageId = null;
    }, 500);
  }

  function updateDropState(pageId, instruction) {
    const dropMode = instructionDropMode(instruction);
    dndState.set(pageId, { dropMode, over: dropMode !== null });
    dndState = new Map(dndState);
    scheduleDwellExpand(pageId, dropMode);
  }

  function wirePageDnd(element, pageId) {
    const dragCleanup = draggable({
      element,
      getInitialData: () => {
        const page = pageById.get(pageId);
        return { type: 'page', pageId, parentId: page?.parent_id ?? null };
      },
      onDragStart: () => {
        element.style.opacity = '0.5';
      },
      onDrop: () => {
        element.style.opacity = '';
        clearDwellExpand();
        dndState = new Map();
      },
    });

    const dropCleanup = dropTargetForElements({
      element,
      canDrop: ({ source }) => {
        if (source.data.type !== 'page') return false;
        // Forbid dropping a page onto itself or any of its own descendants.
        if (source.data.pageId === pageId) return false;
        const page = pageById.get(pageId);
        const dragged = pageById.get(source.data.pageId);
        if (!page) return false;
        // Source row not in the current tree slice: the self-check above
        // is all we can enforce here, and the backend answers 409 on a
        // cycle regardless.
        return !dragged || !isSelfOrDescendant(page, dragged);
      },
      getData: ({ input, element: target }) => {
        const page = pageById.get(pageId);
        return attachInstruction({}, {
          input,
          element: target,
          currentLevel: page?.depth ?? 0,
          indentPerLevel: 12,
          mode: 'standard',
        });
      },
      onDragEnter: ({ self }) => {
        updateDropState(pageId, extractInstruction(self.data));
      },
      onDrag: ({ self }) => {
        updateDropState(pageId, extractInstruction(self.data));
      },
      onDragLeave: () => {
        clearDwellExpand(pageId);
        dndState.set(pageId, { dropMode: null, over: false });
        dndState = new Map(dndState);
      },
      onDrop: ({ self, source }) => {
        const dropMode = instructionDropMode(extractInstruction(self.data));
        clearDwellExpand(pageId);
        dndState = new Map();
        handleDrop(source.data.pageId, pageId, dropMode);
      },
    });

    return {
      destroy() {
        clearDwellExpand(pageId);
        element.style.opacity = '';
        dragCleanup();
        dropCleanup();
      },
    };
  }

  async function handleDrop(draggedId, targetId, dropMode) {
    if (draggedId === targetId || !dropMode) return;
    const target = pageById.get(targetId);
    if (!target) return;
    let newParentId;
    let prevSiblingId = null;
    let nextSiblingId = null;

    if (dropMode === 'top' || dropMode === 'bottom') {
      // Sibling drop: parent of dropped page becomes parent of target.
      newParentId = target.parent_id ?? null;
      // Identify the target's siblings (children of newParentId, in
      // display order) so we can pick the prev/next that bracket the
      // drop. `pages` is depth-first so siblings are contiguous when
      // filtered by parent_id; index by position to find neighbors.
      const siblings = pages.filter((p) => (p.parent_id ?? null) === newParentId);
      const targetIdx = siblings.findIndex((p) => p.id === targetId);
      if (targetIdx === -1) return;
      if (dropMode === 'top') {
        nextSiblingId = target.id;
        prevSiblingId = targetIdx > 0 ? siblings[targetIdx - 1].id : null;
      } else {
        prevSiblingId = target.id;
        nextSiblingId = targetIdx < siblings.length - 1 ? siblings[targetIdx + 1].id : null;
      }
      // A sibling pointer that names the dragged page itself is
      // meaningless (it's about to move). Drop it so the server picks an
      // open-ended neighbor and the move still places correctly.
      if (prevSiblingId === draggedId) prevSiblingId = null;
      if (nextSiblingId === draggedId) nextSiblingId = null;
    } else {
      // Drop on the row body's middle band: make the dragged page a child
      // of the target. Position is "end of list" — server
      // computes a frac_index after the last existing child.
      newParentId = targetId;
    }

    try {
      await pagesApi.movePage(workspaceId, draggedId, newParentId, {
        prevSiblingId,
        nextSiblingId,
      });
      await loadTree();
    } catch (err) {
      errorToast(err?.message || t('pages.errorMove'));
    }
  }
</script>

{#snippet sidebarHeader()}
  <header class="header">
    <div class="title-row">
      <h2>{heading}</h2>
      <div class="title-actions">
        <Tooltip content={t('pages.searchAria')} placement="bottom" class="inline-flex">
          <button
            id="pages-search-button"
            class="header-button"
            class:header-button--active={searchOpen}
            type="button"
            onclick={toggleSearch}
            aria-label={t('pages.searchAria')}
            aria-pressed={searchOpen}
            data-testid="pages-search-toggle"
          >
            <Search size={16} />
          </button>
        </Tooltip>
        <Tooltip content={t('pages.expandAllAria')} placement="bottom" class="inline-flex">
          <button
            class="header-button"
            type="button"
            onclick={expandAll}
            aria-label={t('pages.expandAllAria')}
            data-testid="pages-expand-all"
          >
            <ChevronsDown size={16} />
          </button>
        </Tooltip>
        <Tooltip content={t('pages.collapseAllAria')} placement="bottom" class="inline-flex">
          <button
            class="header-button"
            type="button"
            onclick={collapseAll}
            aria-label={t('pages.collapseAllAria')}
            data-testid="pages-collapse-all"
          >
            <ChevronsUp size={16} />
          </button>
        </Tooltip>
        {#if !requirementsOnly && workspacePermissions.canAdminWorkspace(workspaceId)}
          <Tooltip content={t('pages.archivedOpenAria')} placement="bottom" class="inline-flex">
            <button
              class="header-button"
              class:header-button--active={$currentRoute.view === 'workspace-pages-archived'}
              type="button"
              onclick={() => navigate(`/workspaces/${workspaceId}/pages/archived`)}
              aria-label={t('pages.archivedOpenAria')}
              data-testid="pages-archived-open"
            >
              <Archive size={16} />
            </button>
          </Tooltip>
        {/if}
        {#if workspacePermissions.canCreatePages(workspaceId)}
          <Tooltip content={addLabel} placement="bottom" class="inline-flex">
            <button
              id="pages-add-button"
              class="header-button"
              type="button"
              onclick={() => createPage(null)}
              disabled={creating}
              aria-label={addLabel}
            >
              <Plus size={16} />
            </button>
          </Tooltip>
        {/if}
      </div>
    </div>
  </header>
  {#if requirementsOnly}
    <Button variant="ghost" size="sm" dataTestid="requirements-register" onclick={() => navigate(`/workspaces/${workspaceId}/requirements?view=register`)}>
      {t('requirements.register')}
    </Button>
  {/if}

  {#if searchOpen}
    <div class="search-row" data-testid="pages-search-row">
      <Search size={14} class="search-row__icon" aria-hidden="true" />
      <Input
        bind:inputRef={searchInputEl}
        bind:value={searchQuery}
        onkeydown={onSearchKeydown}
        type="text"
        class="search-input"
        placeholder={t('pages.searchPlaceholder')}
        dataTestid="pages-search-input"
        size="small"
      />
      {#if searchQuery}
        <button
          type="button"
          class="search-row__clear"
          onclick={clearSearch}
          aria-label={t('pages.searchClear')}
        >
          <X size={12} />
        </button>
      {/if}
    </div>
  {/if}

  <div class="filter-row" data-testid="pages-filter-row">
    {#each activeFilterLabels as label (label.id)}
      <span
        class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-xs"
        style="background-color: {safeCssColor(label.color, '#3B82F6')}1A; color: var(--ds-text); border: 1px solid {safeCssColor(label.color, '#3B82F6')};"
        data-testid="pages-filter-chip"
        data-label-id={label.id}
      >
        <span
          class="inline-block w-2 h-2 rounded-full"
          style="background-color: {safeCssColor(label.color, '#3B82F6')};"
          aria-hidden="true"
        ></span>
        {label.name}
        <button
          type="button"
          class="filter-chip__remove"
          onclick={() => removeFilter(label.id)}
          aria-label={t('pages.labelsRemoveAria', { name: label.name })}
        >
          <X size={12} />
        </button>
      </span>
    {/each}
    <PageLabelPicker
      {workspaceId}
      selectedIds={filterLabelIds}
      allowCreate={false}
      onToggle={onFilterToggle}
      triggerLabel={t('pages.labelsFilterTitle')}
      triggerTestid="pages-filter-trigger"
    />
    {#if activeFilterLabels.length > 0}
      <button
        type="button"
        class="filter-clear"
        onclick={clearFilters}
        data-testid="pages-filter-clear"
      >
        {t('pages.labelsFilterClear')}
      </button>
    {/if}
  </div>
{/snippet}

<ScrollableSidebar
  as="aside"
  class="pages-sidebar {embedded ? 'pages-sidebar--embedded' : ''}"
  data-testid="pages-nav-sidebar"
  aria-label={heading}
  header={sidebarHeader}
  scrollTestid="pages-navigation-scroll"
>
  {#if loading}
    <p class="status">{t('pages.treeLoading')}</p>
  {:else if treePages.length === 0}
    <div class="tree-empty">
      <EmptyState
        icon={Book}
        title={t(requirementsOnly ? 'requirements.emptyTitle' : 'pages.treeEmptyTitle')}
        description={t(requirementsOnly ? 'requirements.emptyDescription' : 'pages.treeEmptyDescription')}
      />
    </div>
  {:else}
    <TreeView
      nodes={treeNodes}
      expandedIds={effectiveExpanded}
      selectedId={activePageId}
      testId="page-tree"
      baseIndent={1}
      indentStep={0.75}
      rowTestid={(ctx) => `page-tree-item-${ctx.key}`}
      rowClass={pageRowClass}
      rowAttrs={pageRowAttrs}
      rowAction={wirePageDnd}
      rowActionParams={(ctx) => ctx.key}
      toggleLabel={(ctx) => t('pages.toggleSubtreeAria', { title: ctx.node.title })}
      toggleTooltip={(ctx) => t('pages.toggleSubtreeAria', { title: ctx.node.title })}
      toggleTestid="page-tree-chevron"
      onToggle={(ctx) => toggleNode(ctx.key)}
    >
      {#snippet content(ctx)}
        {@const page = ctx.node}
        {@const key = documents.get(page.id)?.key}
        {@const PageIcon = page.metadata?.icon ? workspaceIconMap[page.metadata.icon] : null}
        {@const pageColor = safeCssColor(page.metadata?.color, 'var(--ds-text-subtle)')}
        <button
          class="page-button"
          class:active={ctx.active}
          class:dimmed={isAncestorOnly(page)}
          type="button"
          title={key ? `${key} · ${page.title}` : page.title}
          onclick={() => selectPage(page.id)}
          data-testid="page-tree-page"
        >
          {#if key}
            <Lozenge color="blue" class="page-button__requirement-key">
              {key.split('-').slice(-2).join('-')}
            </Lozenge>
          {:else if PageIcon}
            <PageIcon size={14} class="page-button__icon" style="color: {pageColor};" aria-hidden="true" />
          {/if}
          <span class="page-button__title">{page.title}</span>
        </button>
      {/snippet}
      {#snippet actions(ctx)}
        {@const page = ctx.node}
        <span class="kebab-slot">
          {#if kebabItems(page).length > 0}
            <Tooltip content={t('common.actions')} placement="bottom" class="inline-flex">
              <DropdownMenu
                triggerIcon={Dots}
                triggerIconClass="w-4 h-4"
                items={kebabItems(page)}
                showChevron={false}
                iconOnly={true}
                placement="bottom-end"
                triggerClass="kebab-trigger"
                triggerTestid="page-kebab"
              />
            </Tooltip>
          {/if}
        </span>
      {/snippet}
    </TreeView>
  {/if}
</ScrollableSidebar>

{#if moveDialogPage}
  <PageMoveDialog
    bind:isOpen={moveDialogOpen}
    {workspaceId}
    page={moveDialogPage}
    onMoved={loadTree}
  />
{/if}

{#if permsDialogPage}
  <PagePermissionsDialog
    bind:isOpen={permsDialogOpen}
    {workspaceId}
    pageId={permsDialogPage.id}
    onUpdated={loadTree}
  />
{/if}

<style>
  :global(.pages-sidebar) {
    height: 100%;
    background: var(--ds-surface);
    border-right: 1px solid var(--ds-border);
    --scrollable-sidebar-fade-color: var(--ds-surface);
  }

  :global(.pages-sidebar--embedded) {
    height: 100%;
    min-height: 0;
    flex: 1;
    border-right: none;
  }

  .header {
    padding: 0.75rem 0.75rem 0.5rem;
    border-bottom: 1px solid var(--ds-border);
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .title-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 0.25rem;
  }

  .title-row h2 {
    margin: 0;
    font-size: 0.75rem;
    font-weight: var(--ds-weight-medium);
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--ds-text-subtle);
  }

  .title-actions {
    display: inline-flex;
    align-items: center;
    gap: 0.125rem;
  }

  .header-button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 1.5rem;
    height: 1.5rem;
    border-radius: 0.25rem;
    border: none;
    background: transparent;
    color: var(--ds-text-subtle);
    cursor: pointer;
  }

  .header-button:hover:not(:disabled) {
    background: var(--ds-background-neutral-hovered);
    color: var(--ds-text);
  }

  .header-button:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }

  .header-button--active {
    background: color-mix(in srgb, var(--ds-interactive) 12%, transparent);
    color: var(--ds-text);
  }

  .search-row {
    display: flex;
    align-items: center;
    gap: 0.375rem;
    padding: 0.5rem 1rem;
    border-bottom: 1px solid var(--ds-border);
  }

  :global(.search-row__icon) {
    color: var(--ds-text-subtle);
    flex-shrink: 0;
  }

  .search-row__clear {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    background: transparent;
    border: none;
    color: var(--ds-text-subtle);
    cursor: pointer;
    padding: 0.125rem;
    border-radius: 0.25rem;
    flex-shrink: 0;
  }

  .search-row__clear:hover {
    color: var(--ds-text);
    background: var(--ds-background-neutral-hovered);
  }

  .filter-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.375rem;
    padding: 0.5rem 1rem;
    border-bottom: 1px solid var(--ds-border);
  }

  .filter-chip__remove {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    background: transparent;
    border: none;
    color: inherit;
    cursor: pointer;
    padding: 0;
    opacity: 0.7;
    transition: opacity 120ms;
  }

  .filter-chip__remove:hover {
    opacity: 1;
  }

  .filter-clear {
    background: transparent;
    border: none;
    color: var(--ds-text-subtle);
    font-size: 0.75rem;
    cursor: pointer;
    padding: 0.125rem 0.25rem;
  }

  .filter-clear:hover {
    color: var(--ds-text);
    text-decoration: underline;
  }

  .page-button.dimmed {
    color: var(--ds-text-subtle);
    opacity: 0.7;
  }

  .page-button.active {
    background: var(--ds-surface-selected);
    font-weight: var(--ds-weight-medium);
  }

  .page-button {
    flex: 1;
    min-width: 0;
    display: inline-flex;
    align-items: center;
    gap: 0.375rem;
    text-align: left;
    background: transparent;
    border: none;
    padding: 0.375rem 0.375rem;
    font-size: 0.875rem;
    color: var(--ds-text);
    cursor: pointer;
    border-radius: 0.25rem;
    white-space: nowrap;
    overflow: hidden;
  }

  :global(.page-button__icon) {
    flex-shrink: 0;
  }

  .page-button__title {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  :global(.page-button__requirement-key) {
    flex-shrink: 0;
    padding-inline: 0.25rem;
    font-size: 0.6875rem;
    font-variant-numeric: tabular-nums;
    direction: ltr;
  }

  .page-button:hover {
    background: var(--ds-background-neutral-hovered);
  }

  .kebab-slot {
    opacity: 0;
    transition: opacity var(--duration-fast, 100ms) ease;
  }

  :global(.tree-item:hover) .kebab-slot,
  :global(.tree-item:focus-within) .kebab-slot {
    opacity: 1;
  }

  :global(.kebab-trigger) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 1.5rem;
    height: 1.5rem;
    border-radius: 0.25rem;
    border: none;
    background: transparent;
    color: var(--ds-text-subtle);
    cursor: pointer;
  }

  :global(.kebab-trigger:hover) {
    background: var(--ds-background-neutral-hovered);
    color: var(--ds-text);
  }

  .status {
    color: var(--ds-text-subtle);
    font-size: 0.875rem;
    padding: 1rem;
  }

  .tree-empty {
    padding: 0.5rem;
  }
</style>
