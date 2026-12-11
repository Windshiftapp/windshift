<script>
  import VirtualRows from '../../components/VirtualRows.svelte';
  import BacklogItemRow from './BacklogItemRow.svelte';
  import { projectBacklogRows } from './backlogVirtualRows';
  import { claimVirtualDrop, virtualDropAllowed } from '../../virtualization/virtualDragSession';
  import { mount, onDestroy, onMount, unmount, untrack } from 'svelte';
  import { items } from '../../api/items.js';
  import { iterations } from '../../api/planning.js';
  import { t } from '../../stores/i18n.svelte.js';
  import {
    collectionStore,
    reloadCollection,
    scheduleCollectionReconciliation,
  } from '../../stores/collectionContext.js';
  import { resolveCreatedItemMembership } from './collectionService.js';
  import { useGradientStyles, loadWorkspaceGradient } from '../../stores/workspaceGradient.svelte.js';
  import List from '@lucide/svelte/icons/list';
  import Plus from '@lucide/svelte/icons/plus';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import EmptyState from '../../components/EmptyState.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import { dropTargetForElements, monitorForElements } from '@atlaskit/pragmatic-drag-and-drop/element/adapter';
  import { preventUnhandled } from '@atlaskit/pragmatic-drag-and-drop/prevent-unhandled';
  import { setCustomNativeDragPreview } from '@atlaskit/pragmatic-drag-and-drop/element/set-custom-native-drag-preview';
  import { pointerOutsideOfPreview } from '@atlaskit/pragmatic-drag-and-drop/element/pointer-outside-of-preview';
  import { confirm, confirmWithCheckbox } from '../../composables/useConfirm.js';
  import MoveRight from '@lucide/svelte/icons/move-right';
  import { registerReorderable } from '../../composables/reorderableDrag.js';
  import ViewHeader from '../../layout/ViewHeader.svelte';
  import StaticViewBackground from '../../layout/StaticViewBackground.svelte';
  import DropdownMenu from '../../layout/DropdownMenu.svelte';
  import SubFilterBar from './SubFilterBar.svelte';
  import CollectionViewSwitcher from './CollectionViewSwitcher.svelte';
  import BacklogIterationSection from './BacklogIterationSection.svelte';
  import BacklogGroupHeader from './BacklogGroupHeader.svelte';
  import BacklogDragPreview from './BacklogDragPreview.svelte';
  import {
    backlogGroupCollapseKey,
    groupHeaderDragKey,
    groupReorderNeighbors,
    needsGroupAncestors,
    rankGroups,
    resolveBacklogGrouping,
    resolveItemGroups,
  } from './backlogGroups.js';
  import { sortBacklogIterations } from './backlogIterationOrder.js';
  import ItemPicker from '../../pickers/ItemPicker.svelte';
  import { backlogStore } from '../../stores/backlogStore.svelte.js';
  import { onWorkItemRefresh } from '../../stores/workItemRefresh.js';
  import { workspaceDataStore } from '../../stores/workspaceDataStore.svelte.js';
  import { collectionPreferences } from '../../stores/collectionPreferences.svelte.js';
  import { itemModalStore } from '../../stores/itemModalStore.svelte.js';
  import { useCollectionEventStream } from '../../composables/useCollectionEventStream.svelte.js';
  import { useCollectionDragDrop } from '../../composables/useCollectionDragDrop.js';
  import { useItemBulkSelection } from '../../composables/useItemBulkSelection.svelte.js';
  import { provideBacklogSelection } from './backlogSelectionContext.svelte.js';
  import { errorToast, successToast, warningToast } from '../../stores/toasts.svelte.js';
  import { getIncompleteIterationItems } from './iterationCompletion.js';
  import CompleteIterationDialog from '../../dialogs/CompleteIterationDialog.svelte';
  import { formatItemCount } from '../../utils/itemCount.js';
  import { isSystemFieldAvailableInEffectiveConfig } from '../../utils/screenFields.js';
  import BulkActionToolbar from './BulkActionToolbar.svelte';
  import Button from '../../components/Button.svelte';
  import ButtonGroup from '../../components/ButtonGroup.svelte';
  import CheckSquare from '@lucide/svelte/icons/square-check';
  import { useListColumnConfig } from './listColumnConfig.svelte.js';
  import { buildDisplayColumns } from './boardColumns.js';
  import { objectDisplayName } from '../../utils/systemLabels.js';
  import { useEventListener } from 'runed';
  import { useCollectionSearch } from '../../composables/useCollectionSearch.svelte.js';
  import { BACKLOG_FIELD_OPTIONS, DEFAULT_BACKLOG_FIELDS, normalizeBacklogFields } from './backlogFields.js';
  import { formatItemKey } from '../../utils/itemKey.js';

  let { workspaceId, collectionId = null } = $props();
  let backlogListElement = $state(null);

  // Reference data from shared workspace store
  let workspace = $derived(workspaceDataStore.workspace);
  let itemTypes = $derived(workspaceDataStore.itemTypes);
  let statuses = $derived(workspaceDataStore.statuses);
  let statusCategories = $derived(workspaceDataStore.statusCategories);
  let priorities = $derived(workspaceDataStore.priorities);
  let wdsLabels = $derived(workspaceDataStore.labels);

  const search = useCollectionSearch(
    () => `${workspaceId ?? ''}|${collectionId ?? ''}|${collectionStore.effectiveBacklogSubFilterQL}|${showCompletedIterations}`,
    {
      items: () => collectionStore.backlogItems,
      hasMore: () => collectionStore.backlogHasMore,
      loadingMore: () => collectionStore.backlogLoadingMore,
      remainingCount: () => collectionStore.backlogRemaining,
    }
  );
  let backlogItems = $derived(search.items);
  let backlogItemsById = $derived(new Map(backlogItems.map((item) => [item.id, item])));

  // Multi-select mirrors the board and list: the same composable owns the
  // selection set and bulk operations so every view exposes identical actions.
  const selection = useItemBulkSelection({
    items: () => backlogItems,
    anchorScope: () => [
      workspaceId, collectionId, collectionStore.effectiveBacklogSubFilterQL, search.query,
    ],
    rangeItems: () => virtualBacklogRows.flatMap((row) => {
      if (row.kind === 'item') return [row.item];
      if (row.kind === 'group' && backlogItemsById.has(row.group.parent.id)) {
        return [{
          id: row.group.parent.id,
          selectionKey: groupHeaderDragKey(row.sectionId, row.group.parent.id),
        }];
      }
      return [];
    }),
    scopeWorkspaceId: () => workspaceId,
    reload: reloadCollection,
    labelNameLookup: () => wdsLabels,
  });

  const columnConfig = useListColumnConfig(() => ({ workspaceId, collectionId }));
  let backlogBoardConfig = $state(null);
  let backlogViewSettings = $derived(backlogBoardConfig?.view_settings ?? {});
  let bulkMoveTargets = $derived(
    buildDisplayColumns(columnConfig.boardConfig, statuses)
      .filter((column) => column.status_ids?.length > 0)
      .map((column) => ({
        id: column.id,
        statusId: column.status_ids[0],
        title: objectDisplayName(column, 'status'),
        color: column.color,
      }))
  );
  let loading = $state(true);
  let currentCollectionName = $derived(collectionStore.collectionName);

  // Edge-based drag state (must use $state for Svelte 5 reactivity)
  let dragState = $state(new Map()); // Track drag state for each item: { isDragging: boolean, closestEdge: 'top'|'bottom'|null }
  const backlogRowGap = 2; // px gap between rows to keep the list tight and align the drop indicator

  // --- Iteration section state ---
  let allIterations = $state([]);
  let addedGlobalIds = $state(new Set());
  let collapsedSections = $state(new Set());
  // Completed and cancelled iterations are terminal, so their sections stay
  // hidden by default; the toggle mirrors the board's completed-milestone
  // control and is persisted per view.
  let showCompletedIterations = $state(false);
  let ancestorChains = $state(new Map());
  const ancestorTokens = new Map();
  let ancestorErrorShown = false;
  let sectionDropHighlight = $state(new Map()); // iterationId|'unassigned' -> boolean
  let pendingActionItemIds = $state(new Set());
  let pendingStoryPointsItemIds = $state(new Set());
  let visibleFields = $state([...DEFAULT_BACKLOG_FIELDS]);

  // --- Complete Iteration dialog state ---
  let completeIterationShow = $state(false);
  let iterationBeingCompleted = $state(null);
  let iterationIncompleteItems = $state([]);
  let iterationCompleteTargets = $state([]);

  // Legacy localStorage keys, read only as a fallback for settings saved
  // before backlog view state moved into user preferences.
  const globalIdsKey = $derived(`backlog-global-iterations-${workspaceId}`);
  const collapsedKey = $derived(`backlog-collapsed-sections-${workspaceId}`);

  function restorePersistedState() {
    const storedGlobal = collectionPreferences.viewStateValue(
      workspaceId,
      collectionId,
      'backlog',
      'global_iteration_ids'
    );
    if (Array.isArray(storedGlobal)) {
      addedGlobalIds = new Set(storedGlobal);
    } else {
      try {
        const savedGlobal = localStorage.getItem(globalIdsKey);
        if (savedGlobal) addedGlobalIds = new Set(JSON.parse(savedGlobal));
      } catch { /* ignore */ }
    }

    const storedCollapsed = collectionPreferences.viewStateValue(
      workspaceId,
      collectionId,
      'backlog',
      'collapsed_sections'
    );
    if (Array.isArray(storedCollapsed)) {
      collapsedSections = new Set(storedCollapsed);
    } else {
      try {
        const savedCollapsed = localStorage.getItem(collapsedKey);
        if (savedCollapsed) collapsedSections = new Set(JSON.parse(savedCollapsed));
      } catch { /* ignore */ }
    }

    const storedShowCompleted = collectionPreferences.viewStateValue(
      workspaceId,
      collectionId,
      'backlog',
      'show_completed_iterations'
    );
    if (typeof storedShowCompleted === 'boolean') {
      showCompletedIterations = storedShowCompleted;
    }

    const storedVisibleFields = collectionPreferences.viewStateValue(
      workspaceId,
      collectionId,
      'backlog',
      'visible_fields'
    );
    visibleFields = normalizeBacklogFields(storedVisibleFields);
  }

  function setShowCompletedIterations(value) {
    showCompletedIterations = value;
    collectionPreferences.patchViewState(workspaceId, collectionId, 'backlog', {
      show_completed_iterations: value,
    });
  }

  function setVisibleFields(fields) {
    visibleFields = normalizeBacklogFields(fields);
    collectionPreferences.patchViewState(workspaceId, collectionId, 'backlog', {
      visible_fields: visibleFields,
    });
  }

  function toggleVisibleField(fieldId, checked) {
    setVisibleFields(
      checked
        ? [...visibleFields, fieldId]
        : visibleFields.filter((id) => id !== fieldId)
    );
  }

  let backlogFieldMenuItems = $derived([
    ...BACKLOG_FIELD_OPTIONS.map((field) => ({
      id: `backlog-field-${field.id}`,
      testid: `backlog-field-${field.id}`,
      type: 'checkbox',
      title: t(field.labelKey),
      checked: visibleFields.includes(field.id),
      closeOnSelect: false,
      onChange: (checked) => toggleVisibleField(field.id, checked),
    })),
    { id: 'backlog-fields-divider', type: 'divider' },
    {
      id: 'backlog-show-completed-iterations',
      testid: 'backlog-show-completed-iterations',
      type: 'checkbox',
      title: t('iterations.showCompletedIterations'),
      checked: showCompletedIterations,
      closeOnSelect: false,
      onChange: (checked) => setShowCompletedIterations(checked),
    },
  ]);

  let backlogFieldsActive = $derived(
    showCompletedIterations ||
      visibleFields.length !== DEFAULT_BACKLOG_FIELDS.length ||
      visibleFields.some((id) => !DEFAULT_BACKLOG_FIELDS.includes(id))
  );

  function persistGlobalIds() {
    collectionPreferences.patchViewState(workspaceId, collectionId, 'backlog', {
      global_iteration_ids: [...addedGlobalIds],
    });
  }

  /**
   * Group collapse keys accumulate per sprint and parent. Drop keys whose
   * sprint no longer exists and, when the whole backlog is loaded unfiltered
   * with every parent resolved, groups that no longer exist. Partial data never
   * prunes a group key, so filtering or paging cannot lose collapse state.
   *
   * @param {Array<number|string>} keys
   * @returns {Array<number|string>}
   */
  function pruneCollapsedKeys(keys) {
    if (allIterations.length === 0) return keys;
    const sectionIds = new Set(['unassigned', ...allIterations.map((iteration) => String(iteration.id))]);
    const visibleSectionIds = new Set(['unassigned', ...visibleIterations.map((iteration) => String(iteration.id))]);
    const groupKeys = liveGroupCollapseKeys();
    return keys.filter((key) => {
      const text = String(key);
      if (!text.startsWith('backlog-group:')) return sectionIds.has(text);
      const sectionId = text.split(':')[1];
      if (!sectionIds.has(sectionId)) return false;
      return groupKeys === null || !visibleSectionIds.has(sectionId) || groupKeys.has(text);
    });
  }

  /** @returns {Set<string>|null} null when the loaded data cannot prove a group is gone */
  function liveGroupCollapseKeys() {
    if (!groupsByItemId || search.active || collectionStore.backlogHasMore || collectionStore.effectiveBacklogSubFilterQL) return null;
    const unresolved = backlogItems.some((item) =>
      needsGroupAncestors(item, itemTypesById, grouping) && !ancestorChains.has(item.id)
    );
    if (unresolved) return null;
    const keys = new Set();
    for (const section of [...iterationSections, { iteration: null, items: unassignedItems }]) {
      const sectionId = section.iteration?.id ?? 'unassigned';
      for (const item of section.items) {
        const parent = groupsByItemId.get(item.id);
        if (parent) keys.add(backlogGroupCollapseKey(sectionId, parent.id));
      }
    }
    return keys;
  }

  function persistCollapsed() {
    collapsedSections = new Set(pruneCollapsedKeys([...collapsedSections]));
    collectionPreferences.patchViewState(workspaceId, collectionId, 'backlog', {
      collapsed_sections: [...collapsedSections],
    });
  }

  // Derived iteration groupings
  function isClosedIteration(iteration) {
    return iteration?.status === 'completed' || iteration?.status === 'cancelled';
  }

  let closedIterationIds = $derived(
    new Set(allIterations.filter(isClosedIteration).map(i => i.id))
  );

  function isSectionClosed(sectionId) {
    if (sectionId == null || sectionId === 'unassigned') return false;
    const id = typeof sectionId === 'string' ? parseInt(sectionId, 10) : sectionId;
    return closedIterationIds.has(id);
  }

  let localIterations = $derived(
    allIterations.filter(i => !i.is_global && (showCompletedIterations || !isClosedIteration(i)))
  );
  let addedGlobalIterations = $derived(
    allIterations.filter(
      i => i.is_global && addedGlobalIds.has(i.id) && (showCompletedIterations || !isClosedIteration(i))
    )
  );
  let assignableIterations = $derived(
    allIterations.filter(i => i.status === 'planned' || i.status === 'active')
  );

  let visibleIterations = $derived.by(() =>
    sortBacklogIterations([...localIterations, ...addedGlobalIterations])
  );

  let visibleIterationIds = $derived(new Set(visibleIterations.map(i => i.id)));

  // Group items by iteration
  let iterationSections = $derived.by(() => {
    return visibleIterations.map(iteration => ({
      iteration,
      items: backlogItems.filter(i => i.iteration_id === iteration.id),
    }));
  });

  let unassignedItems = $derived(
    backlogItems.filter(i => !i.iteration_id || !visibleIterationIds.has(i.iteration_id))
  );
  let grouping = $derived(
    resolveBacklogGrouping(itemTypes || [], backlogViewSettings.backlog_group_item_type_id)
  );
  let itemTypesById = $derived(new Map((itemTypes || []).map((type) => [type.id, type])));

  $effect(() => {
    if (!grouping) return;
    const generation = collectionStore.dataGeneration;
    const tokenFor = (item) => `${generation}:${item.id}:${item.parent_id}`;
    const liveIds = new Set(
      [...collectionStore.backlogItems, ...collectionStore.searchItems].map((item) => item.id)
    );
    for (const id of ancestorTokens.keys()) if (!liveIds.has(id)) ancestorTokens.delete(id);
    untrack(() => {
      if ([...ancestorChains.keys()].some((id) => !liveIds.has(id))) {
        ancestorChains = new Map([...ancestorChains].filter(([id]) => liveIds.has(id)));
      }
    });
    const missing = backlogItems.filter((item) =>
      needsGroupAncestors(item, itemTypesById, grouping) && ancestorTokens.get(item.id) !== tokenFor(item)
    );
    if (missing.length === 0) return;
    for (const item of missing) ancestorTokens.set(item.id, tokenFor(item));
    const ids = missing.map((item) => item.id);
    items.getManyAncestors(ids)
      .then((entries) => {
        const next = new Map(ancestorChains);
        for (const id of ids) next.set(id, []);
        for (const entry of entries ?? []) next.set(entry.item_id, entry.ancestors ?? []);
        ancestorChains = next;
        ancestorErrorShown = false;
      })
      .catch((error) => {
        for (const id of ids) ancestorTokens.delete(id);
        console.error('Failed to load group ancestors:', error);
        if (!ancestorErrorShown) errorToast(t('collections.epicGroupingFailed'));
        ancestorErrorShown = true;
      });
  });

  let groupsByItemId = $derived(
    grouping ? resolveItemGroups(backlogItems, ancestorChains, grouping) : null
  );

  let rankedGroups = $derived(groupsByItemId ? rankGroups(groupsByItemId) : []);

  const virtualBacklogRows = $derived(projectBacklogRows(
    [...iterationSections, { iteration: null, items: unassignedItems }]
      .filter((section) => !search.active || section.items.length > 0),
    collapsedSections,
    groupsByItemId
      ? {
          groupsByItemId,
          groupOrder: new Map(rankedGroups.map((parent, index) => [parent.id, index])),
          partialSectionIds: partialGroupSectionIds(),
        }
      : null,
  ));

  /**
   * Sections whose group counts may be incomplete. Backlog paging fills the
   * unassigned section last; search pages can cut off any section.
   *
   * @returns {Set<number|string>}
   */
  function partialGroupSectionIds() {
    if (!search.active) return new Set(collectionStore.backlogHasMore ? ['unassigned'] : []);
    if (!search.hasMore) return new Set();
    return new Set([...iterationSections.map((section) => section.iteration.id), 'unassigned']);
  }

  function iterationNameFor(parent) {
    if (!parent?.iteration_id) return '';
    return allIterations.find((iteration) => iteration.id === parent.iteration_id)?.name ?? parent.iteration_name ?? '';
  }

  function setGroupDragEdge(dragKey, closestEdge) {
    if ((dragState.get(dragKey)?.closestEdge ?? null) === closestEdge) return;
    dragState.set(dragKey, { isDragging: false, closestEdge });
    dragState = new Map(dragState);
  }

  async function reorderGroup(draggedId, targetId, edge) {
    const neighbors = groupReorderNeighbors(rankedGroups, draggedId, targetId, edge);
    if (!neighbors || pendingActionItemIds.has(draggedId)) return;
    setItemActionPending(draggedId, true);
    try {
      await items.updateFracIndex(draggedId, neighbors);
      reloadCollection();
    } catch (error) {
      console.error('Failed to reorder group:', error);
      errorToast(t('collections.backlogActionFailed'));
    } finally {
      setItemActionPending(draggedId, false);
    }
  }

  /**
   * How a dragged group lands on a target. Another section takes the
   * group's items ('move'); another group header in the same section reorders
   * the groups ('reorder'); anything else in the same section is not a target.
   * Groups never move or reorder during a search: the results hold only part
   * of each group and of the group ranking.
   *
   * @param {any} data drag payload
   * @param {number|string} targetKey section id
   * @param {number|null} [targetGroupId] group of the header under the pointer
   * @returns {'move'|'reorder'|null}
   */
  function groupDropMode(data, targetKey, targetGroupId = null) {
    if (data?.type !== 'backlog-group' || search.active) return null;
    if (String(data.sectionId) !== String(targetKey)) {
      const canMove = data.itemIds.length > 0 || data.headerInSourceSection;
      return canMove && !isSectionClosed(targetKey) ? 'move' : null;
    }
    return targetGroupId != null && targetGroupId !== data.groupId && data.reorderable ? 'reorder' : null;
  }

  function registerGroupHeader(element, groupId) {
    const sectionKey = () => element.dataset.sectionId || 'unassigned';
    const headerKey = () => groupHeaderDragKey(sectionKey(), groupId);
    const cleanup = registerReorderable({
      element,
      getDragData: () => {
        const sectionId = sectionKey();
        return {
          type: 'backlog-group',
          groupId,
          sectionId,
          itemIds: groupItemsIn(sectionId, groupId).map((item) => item.id),
          headerInSourceSection: sectionHasItem(sectionId, groupId),
          reorderable: backlogItemsById.has(groupId),
        };
      },
      onGenerateDragPreview: ({ nativeSetDragImage }) => {
        const moving = groupItemsIn(sectionKey(), groupId);
        if (moving.length === 0) return;
        setCustomNativeDragPreview({
          nativeSetDragImage,
          getOffset: pointerOutsideOfPreview({ x: '12px', y: '8px' }),
          render: ({ container }) => {
            const preview = mount(BacklogDragPreview, {
              target: container,
              props: {
                parent: groupRecord(groupId),
                items: moving,
                width: element.getBoundingClientRect().width,
                workspace, itemTypes, statuses, priorities, statusCategories, visibleFields,
              },
            });
            return () => unmount(preview);
          },
        });
      },
      canDrop: ({ source }) =>
        virtualDropAllowed(source.data) && groupDropMode(source.data, sectionKey(), groupId) !== null,
      onDragStart: () => {
        document.body.classList.add('is-dragging');
        for (const item of groupItemsIn(sectionKey(), groupId)) {
          dragState.set(item.id, { isDragging: true, closestEdge: null });
        }
        dragState = new Map(dragState);
      },
      onDragEnd: () => {
        document.body.classList.remove('is-dragging');
        dragState = new Map([...dragState].map(([id]) => [id, { isDragging: false, closestEdge: null }]));
        sectionDropHighlight = new Map();
      },
      onEnter: (closestEdge, source) => {
        const mode = groupDropMode(source.data, sectionKey(), groupId);
        if (mode === 'reorder') setGroupDragEdge(headerKey(), closestEdge);
        else if (mode === 'move') setSectionHighlight(sectionKey(), true);
      },
      onLeave: () => {
        setGroupDragEdge(headerKey(), null);
        setSectionHighlight(sectionKey(), false);
      },
      onDrop: ({ source, closestEdge }) => {
        const data = /** @type {any} */ (source.data);
        setGroupDragEdge(headerKey(), null);
        const mode = groupDropMode(data, sectionKey(), groupId);
        if (!mode || !claimVirtualDrop(data)) return;
        if (mode === 'reorder' && closestEdge) void reorderGroup(data.groupId, groupId, closestEdge);
        else if (mode === 'move') void moveGroup(data, sectionKey());
      },
    });
    return {
      destroy() {
        dragState.delete(headerKey());
        cleanup();
      },
    };
  }

  // Rows read this mounted instance directly instead of forwarding selection
  // mode, ids, and callbacks through iteration sections and render paths.
  provideBacklogSelection(selection);

  useEventListener(() => window, 'keydown', (event) => {
    const target = event.target;
    const inEditable =
      target instanceof HTMLElement &&
      (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable);
    if (event.key === 'Escape' && selection.selectionMode && !inEditable) {
      event.preventDefault();
      selection.exitSelectionMode();
    }
  });

  const backlogDragRevision = $derived(backlogItems.map((item) => `${item.id}:${item.iteration_id}:${item.frac_index}`).join('|'));

  // Global iterations available to add (not already visible, not completed/cancelled, deduplicated)
  let availableGlobalIterations = $derived.by(() => {
    const seen = new Set();
    return allIterations.filter(i => {
      if (!i.is_global || addedGlobalIds.has(i.id) || isClosedIteration(i)) return false;
      if (seen.has(i.id)) return false;
      seen.add(i.id);
      return true;
    });
  });

  let addIterationPickerValue = $state(null);

  const iterationPickerConfig = {
    primary: { text: (item) => item.name },
    secondary: { text: (item) => item.status },
    searchFields: ['name'],
    getValue: (item) => item.id,
    getLabel: (item) => item.name,
  };

  function handleIterationPickerSelect(iter) {
    if (iter?.id) {
      addGlobalIteration(iter.id);
    }
    // Reset picker so it can be used again
    addIterationPickerValue = null;
  }

  // Field availability resolves through the shared effective-config cache,
  // keyed by (workspace, item type). Rows render before metadata; a pair that
  // is still unknown leaves its story-points control hidden.
  $effect(() => {
    const pairs = new Map();
    for (const item of backlogItems) {
      if (item.workspace_id == null) continue;
      const key = `${item.workspace_id}:${item.item_type_id ?? 'default'}`;
      if (!pairs.has(key)) pairs.set(key, [item.workspace_id, item.item_type_id ?? null]);
    }
    for (const [workspaceIdForItem, itemTypeId] of pairs.values()) {
      void workspaceDataStore.screenConfigFor(workspaceIdForItem, itemTypeId);
    }
  });

  function storyPointsConfiguredForItem(item) {
    if (item.workspace_id == null) return false;
    const key = `${item.workspace_id}:${item.item_type_id == null ? 'default' : item.item_type_id}`;
    const config = workspaceDataStore.screenConfigs[key];
    return !!config && isSystemFieldAvailableInEffectiveConfig(config, 'story_points');
  }

  function setStoryPointsPending(itemId, pending) {
    const next = new Set(pendingStoryPointsItemIds);
    if (pending) next.add(itemId);
    else next.delete(itemId);
    pendingStoryPointsItemIds = next;
  }

  async function updateStoryPoints(item, value) {
    if (pendingStoryPointsItemIds.has(item.id)) return;
    setStoryPointsPending(item.id, true);

    try {
      await items.update(item.id, { story_points: value });
      collectionStore.patchItem(item.id, { story_points: value });
    } catch (error) {
      console.error('Failed to update story points:', error);
      errorToast(t('collections.backlogActionFailed'));
    } finally {
      setStoryPointsPending(item.id, false);
    }
  }

  let shownItemCount = $derived(virtualBacklogRows.reduce((count, row) =>
    count + Number(row.kind === 'item' || (row.kind === 'group' && row.group.headerInSection)), 0
  ));

  let backlogTotal = $derived(collectionStore.backlogTotal ?? backlogItems.length);
  let backlogShownCount = $derived(
    collectionStore.loading || (search.active && collectionStore.searchLoading) ? null : shownItemCount
  );
  let backlogCountSummary = $derived(formatItemCount(
    search.active ? (collectionStore.searchPagination?.total_items ?? null) : backlogTotal,
    backlogShownCount,
    t,
  ));

  // Centralized gradient styling
  const styles = useGradientStyles();

  // Listen for newly created items
  async function handleRefreshWorkItems(detail) {
    if (!detail?.itemId) return;
    try {
      const newItem = detail.item ?? await items.get(detail.itemId);
      // Collection QL and sub-filters depend on server state, so verify rather
      // than assume membership. Unknown never permits an insert; it reconciles.
      const membership = await resolveCreatedItemMembership(newItem, {
        workspaceId,
        collectionId,
        subFilterQL: collectionStore.effectiveBacklogSubFilterQL,
      });
      if (membership === 'member') {
        // Backlog membership also depends on configured statuses, so let the
        // authoritative backlog request decide whether the new item belongs.
        scheduleCollectionReconciliation();
      } else if (membership === 'unknown') {
        scheduleCollectionReconciliation();
      }
    } catch (error) {
      console.error('Failed to load new item:', error);
    }
  }

  $effect(() => onWorkItemRefresh(handleRefreshWorkItems));

  const initialization = new AbortController();
  onDestroy(() => initialization.abort());

  onMount(async () => {
    const { signal } = initialization;
    if (workspaceId) {
      await loadWorkspaceGradient(workspaceId);
      if (signal.aborted) return;
      await workspaceDataStore.initialize(workspaceId);
      if (signal.aborted) return;

      // Load iterations for this workspace
      try {
        const isPersonal = workspaceDataStore.workspace?.is_personal === true;
        if (workspaceDataStore.planningCompleteness?.iterations === true) {
          // Complete bootstrap data avoids a second full iteration fetch.
          allIterations = (workspaceDataStore.iterations || []).filter(
            (iteration) => !isPersonal || !iteration.is_global
          );
        } else {
          const iters = await iterations.getAll(
            { workspace_id: workspaceId, include_global: !isPersonal },
            { signal }
          );
          if (signal.aborted) return;
          allIterations = iters || [];
        }
      } catch (error) {
        if (signal.aborted) return;
        console.error('Failed to load iterations:', error);
      }
    } else {
      await workspaceDataStore.initializeGlobal();
      if (signal.aborted) return;
    }
    restorePersistedState();
    await collectionStore.loadBacklog(
      workspaceId,
      collectionId,
      visibleIterations.map((iteration) => iteration.id),
      !showCompletedIterations
    );
    if (signal.aborted) return;
    loading = false;
    try {
      const config = await collectionStore.getBoardConfiguration(workspaceId, collectionId);
      if (!signal.aborted) backlogBoardConfig = config;
    } catch (error) {
      if (!signal.aborted) console.error('Failed to load backlog board configuration:', error);
    }
  });

  // Iteration visibility can change without remounting the view (completed
  // toggle or global iteration picker). Keep the server-side split aligned
  // with the sections currently rendered.
  $effect(() => {
    const iterationIds = visibleIterations.map((iteration) => iteration.id);
    const hideClosed = !showCompletedIterations;
    if (!loading) void collectionStore.setBacklogIterationScope(iterationIds, hideClosed);
  });

  // Keep backlog count in sync
  $effect(() => {
    if (!loading) backlogStore.setCount(workspaceId, backlogTotal);
  });

  // Scoped SSE invalidations (WI-1624): any frame runs the existing delta fetch,
  // and a reconnect reconciles. No polling fallback.
  useCollectionEventStream(
    () => (collectionId ? { kind: 'collection', id: collectionId } : { kind: 'workspace', id: workspaceId }),
    { onInvalidate: () => scheduleCollectionReconciliation() }
  );

  function openItem(itemId, event) {
    // Don't open item if we're dragging
    if (document.body.classList.contains('is-dragging')) {
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    itemModalStore.open(itemId, workspaceId);
  }

  // --- Section collapse / expand ---
  function toggleCollapse(sectionId) {
    const next = new Set(collapsedSections);
    if (next.has(sectionId)) {
      next.delete(sectionId);
    } else {
      next.add(sectionId);
    }
    collapsedSections = next;
    persistCollapsed();
  }

  // --- Start / Complete iteration ---
  async function startIteration(iteration) {
    try {
      await iterations.update(iteration.id, {
        status: 'active',
        is_global: iteration.is_global,
        workspace_id: iteration.workspace_id,
      });
      allIterations = allIterations.map(i =>
        i.id === iteration.id ? { ...i, status: 'active' } : i
      );
      successToast(t('iterations.iterationStarted', { name: iteration.name }));
    } catch (error) {
      console.error('Failed to start iteration:', error);
      errorToast(error?.message || t('iterations.failedToSaveIteration'));
    }
  }

  function completeIteration(iteration) {
    // Compute incomplete items for this iteration
    const iterationItems = backlogItems.filter(i => i.iteration_id === iteration.id);
    const incomplete = getIncompleteIterationItems(iterationItems, statuses, statusCategories);

    iterationBeingCompleted = { ...iteration, _totalItems: iterationItems.length };
    iterationIncompleteItems = incomplete;
    iterationCompleteTargets = allIterations.filter(
      i => i.id !== iteration.id && (i.status === 'planned' || i.status === 'active')
    );
    completeIterationShow = true;
  }

  async function handleCompleteIterationConfirm(moveTarget) {
    const iteration = iterationBeingCompleted;
    if (!iteration) return;

    try {
      const targetIterationId = moveTarget.type === 'iteration' ? moveTarget.iterationId : null;
      await iterations.complete(iteration.id, targetIterationId);
      allIterations = allIterations.map(i =>
        i.id === iteration.id ? { ...i, status: 'completed' } : i
      );
      successToast(t('iterations.iterationCompleted', { name: iteration.name }));
      reloadCollection();
    } catch (error) {
      console.error('Failed to complete iteration:', error);
      errorToast(error?.message || t('iterations.failedToSaveIteration'));
    }
  }

  // --- Global iteration add / remove ---
  function addGlobalIteration(iterationId) {
    const next = new Set(addedGlobalIds);
    next.add(iterationId);
    addedGlobalIds = next;
    persistGlobalIds();
  }

  function removeGlobalIteration(iteration) {
    const next = new Set(addedGlobalIds);
    next.delete(iteration.id);
    addedGlobalIds = next;
    persistGlobalIds();
  }

  function setItemActionPending(itemId, pending) {
    const next = new Set(pendingActionItemIds);
    if (pending) next.add(itemId);
    else next.delete(itemId);
    pendingActionItemIds = next;
  }

  async function moveItemToBoundary(item, boundary) {
    if (pendingActionItemIds.has(item.id)) return;
    setItemActionPending(item.id, true);

    try {
      const boundaryItem = await items.getBacklogBoundary(
        workspaceId,
        collectionId,
        collectionStore.effectiveBacklogSubFilterQL,
        boundary,
      );
      if (!boundaryItem || boundaryItem.id === item.id) return;

      await items.updateFracIndex(item.id, boundary === 'start'
        ? { previous_item_id: null, next_item_id: boundaryItem.id }
        : { previous_item_id: boundaryItem.id, next_item_id: null });

      collectionStore.moveBacklogItemToBoundary(item, boundary);
      successToast(t(boundary === 'start'
        ? 'collections.movedToBeginningOfBacklog'
        : 'collections.sentToEndOfBacklog', { title: item.title }));
      reloadCollection();
    } catch (error) {
      console.error(`Failed to move backlog item to ${boundary}:`, error);
      errorToast(t('collections.backlogActionFailed'));
    } finally {
      setItemActionPending(item.id, false);
    }
  }

  async function assignItemToIteration(item, iteration) {
    if (pendingActionItemIds.has(item.id)) return;
    setItemActionPending(item.id, true);

    try {
      if (iteration.status === 'active') {
        warningToast(t('iterations.activeScopeWarning'));
      }
      await items.update(item.id, { iteration_id: iteration.id });
      collectionStore.patchItem(item.id, {
        iteration_id: iteration.id,
        iteration_name: iteration.name,
      });
      successToast(t('collections.assignedToIteration', {
        title: item.title,
        iteration: iteration.name,
      }));
      reloadCollection();
    } catch (error) {
      console.error('Failed to assign backlog item to iteration:', error);
      errorToast(t('collections.backlogActionFailed'));
    } finally {
      setItemActionPending(item.id, false);
    }
  }

  // --- Drag and Drop ---

  // Get items belonging to a specific section
  function getSectionItems(sectionId) {
    if (sectionId === 'unassigned') return unassignedItems;
    const numId = typeof sectionId === 'string' ? parseInt(sectionId) : sectionId;
    return backlogItems.filter(i => i.iteration_id === numId);
  }

  /**
   * @param {number|undefined} itemId
   * @returns {number|null|undefined} parent id, null for ungrouped, undefined when not grouping
   */
  function groupOf(itemId) {
    if (!groupsByItemId || itemId == null) return undefined;
    return groupsByItemId.get(itemId)?.id ?? null;
  }

  function sectionIterationId(sectionId) {
    if (sectionId === 'unassigned') return null;
    return typeof sectionId === 'string' ? parseInt(sectionId, 10) : sectionId;
  }

  function sectionName(sectionId) {
    const iterationId = sectionIterationId(sectionId);
    if (iterationId == null) return t('collections.backlog');
    return allIterations.find((iteration) => iteration.id === iterationId)?.name ?? '';
  }

  function sectionHasItem(sectionId, itemId) {
    return getSectionItems(sectionId).some((item) => item.id === itemId);
  }

  function groupItemsIn(sectionId, groupId) {
    return getSectionItems(sectionId).filter((item) => item.id !== groupId && groupOf(item.id) === groupId);
  }

  function groupRecord(groupId) {
    return backlogItemsById.get(groupId) ?? rankedGroups.find((parent) => parent.id === groupId);
  }

  function groupTitle(groupId) {
    return groupRecord(groupId)?.title ?? '';
  }

  function setSectionHighlight(sectionId, highlighted) {
    const key = String(sectionId);
    if ((sectionDropHighlight.get(key) || false) === highlighted) return;
    const next = new Map(sectionDropHighlight);
    if (highlighted) next.set(key, true);
    else next.delete(key);
    sectionDropHighlight = next;
  }

  /**
   * How a dragged work item lands on an item row. Rows of its own parent group
   * take an edge drop; rows of another group in another section route the item
   * to its own group there ('section'); another group in the same section is
   * not a target because the item already sits in that section.
   *
   * @returns {'edge'|'section'|null}
   */
  function itemDropMode(data, targetItemId, targetKey) {
    if (data?.type !== 'work-item' || !data.item || data.item.id === targetItemId || isSectionClosed(targetKey)) return null;
    if (groupOf(data.item.id) === groupOf(targetItemId)) return 'edge';
    return sectionHasItem(targetKey, data.item.id) ? null : 'section';
  }

  $effect(() => {
    const stopMonitor = monitorForElements({
      canMonitor: ({ source }) => source.data?.type === 'work-item' || source.data?.type === 'backlog-group',
      onDragStart: () => preventUnhandled.start(),
      onDrop: () => preventUnhandled.stop(),
    });
    return () => {
      stopMonitor();
      preventUnhandled.stop();
    };
  });

  function registerBacklogItem(element, itemId) {
    dragState.set(itemId, { isDragging: false, closestEdge: null });
    const sectionKey = () => element.dataset.sectionId || 'unassigned';

    const cleanup = registerReorderable({
      element,
      getDragData: () => {
        const item = backlogItemsById.get(itemId);
        return { item, type: 'work-item', sectionId: item?.iteration_id || 'unassigned' };
      },
      getDropData: () => ({ sectionId: sectionKey() }),
      canDrop: ({ source }) => {
        if (search.active) return false;
        const data = /** @type {any} */ (source.data);
        if (!virtualDropAllowed(data)) return false;
        if (data.type === 'backlog-group') return groupDropMode(data, sectionKey()) === 'move';
        return itemDropMode(data, itemId, sectionKey()) !== null;
      },
      onDragStart: () => {
        document.body.classList.add('is-dragging');
        dragState.set(itemId, { ...(dragState.get(itemId) || {}), isDragging: true });
        dragState = new Map(dragState);
      },
      onDragEnd: () => {
        document.body.classList.remove('is-dragging');
        dragState = new Map([...dragState].map(([id]) => [id, { isDragging: false, closestEdge: null }]));
        sectionDropHighlight = new Map();
      },
      onEnter: (closestEdge, source) => {
        const data = /** @type {any} */ (source.data);
        if (itemDropMode(data, itemId, sectionKey()) === 'edge') {
          dragState.set(itemId, { ...(dragState.get(itemId) || {}), closestEdge });
          dragState = new Map(dragState);
        } else {
          setSectionHighlight(sectionKey(), true);
        }
      },
      onLeave: () => {
        dragState.set(itemId, { ...(dragState.get(itemId) || {}), closestEdge: null });
        dragState = new Map(dragState);
        setSectionHighlight(sectionKey(), false);
      },
      onDrop: ({ source, closestEdge }) => {
        const data = /** @type {any} */ (source.data);
        const key = sectionKey();
        if (data.type === 'backlog-group') {
          if (groupDropMode(data, key) === 'move' && claimVirtualDrop(data)) void moveGroup(data, key);
          return;
        }
        const item = backlogItemsById.get(itemId);
        const mode = itemDropMode(data, itemId, key);
        if (!item || !mode) return;
        if (mode === 'edge' && closestEdge && claimVirtualDrop(data)) {
          handleEdgeBasedDrop(data.item, item, closestEdge, { sectionId: key });
        } else if (mode === 'section' && claimVirtualDrop(data)) {
          void moveItemsToSection([data.item], key);
        }
      },
      onCleanup: () => {
        dragState.delete(itemId);
      },
    });

    return { destroy: cleanup };
  }

  /**
   * @param {HTMLElement} element
   * @param {number|string} sectionId
   */
  function registerBacklogSection(element, sectionId) {
    const key = String(sectionId);
    const cleanup = dropTargetForElements({
      element,
      canDrop: ({ source }) => {
        const data = /** @type {any} */ (source.data);
        if (!virtualDropAllowed(data) || isSectionClosed(key)) return false;
        if (data.type === 'backlog-group') return groupDropMode(data, key) === 'move';
        return data.type === 'work-item' && Boolean(data.item);
      },
      getData: () => ({ type: 'section-drop', iterationId: key }),
      onDragEnter: () => setSectionHighlight(key, true),
      onDragLeave: () => setSectionHighlight(key, false),
      onDrop: ({ source, location }) => {
        const data = /** @type {any} */ (source.data);
        sectionDropHighlight = new Map();
        const itemTarget = location.current.dropTargets.some((target) => target.element.hasAttribute('data-item-card'));
        if (itemTarget || isSectionClosed(key) || !claimVirtualDrop(data)) return;
        if (data.type === 'backlog-group') {
          void moveGroup(data, key);
        } else if (data.type === 'work-item') {
          void moveItemsToSection([data.item], key);
        }
      },
    });
    return {
      destroy() {
        setSectionHighlight(key, false);
        cleanup();
      }
    };
  }

  // Cross-section moves update the iteration first; the shared composable then
  // ranks the item within its target section.
  const { pendingDrops, handleEdgeBasedDrop } = useCollectionDragDrop({
    reload: () => reloadCollection(),
    getSiblingItems: ({ target }) => getSectionItems(target.sectionId),
    beforeReorder: async ({ draggedItem, target }) => {
      const targetIterationId =
        target.sectionId === 'unassigned'
          ? null
          : typeof target.sectionId === 'string'
            ? parseInt(target.sectionId)
            : target.sectionId;
      const sourceSectionId = draggedItem.iteration_id || null;

      const crossSection = sourceSectionId !== targetIterationId;
      if (crossSection) {
        // Warn if target iteration is active
        const targetIteration = allIterations.find(i => i.id === targetIterationId);
        if (targetIteration?.status === 'active') {
          warningToast(t('iterations.activeScopeWarning'));
        }
        await items.update(draggedItem.id, { iteration_id: targetIterationId });
        collectionStore.patchItem(draggedItem.id, { iteration_id: targetIterationId });
      }

      return {
        item: { ...draggedItem, iteration_id: targetIterationId },
        checkSamePosition: !crossSection,
      };
    },
  });

  /**
   * Move items into a section in one atomic update. Items keep their backlog
   * rank, so in a grouped backlog they slot into their parent group by priority.
   * Items already in the section stay put.
   *
   * @param {Array<{ id: number }>} movingItems
   * @param {number|string} targetKey section id
   */
  async function moveItemsToSection(movingItems, targetKey) {
    if (isSectionClosed(targetKey)) return;
    const targetIds = new Set(getSectionItems(targetKey).map((item) => item.id));
    const ids = movingItems.map((item) => item.id).filter((id) => !targetIds.has(id));
    if (ids.length === 0) return;
    const dropId = `${ids.join(',')}-section-${targetKey}`;
    if (pendingDrops.has(dropId)) return;
    pendingDrops.add(dropId);

    const targetIterationId = sectionIterationId(targetKey);
    try {
      if (allIterations.find((iteration) => iteration.id === targetIterationId)?.status === 'active') {
        warningToast(t('iterations.activeScopeWarning'));
      }
      if (ids.length === 1) await items.update(ids[0], { iteration_id: targetIterationId });
      else await items.bulkUpdate(ids, { iteration_id: targetIterationId });
      for (const id of ids) collectionStore.patchItem(id, { iteration_id: targetIterationId });
      if (ids.length > 1) {
        successToast(t('collections.movedEpicGroup', { count: ids.length, target: sectionName(targetKey) }));
      }
    } catch (error) {
      console.error('Failed to move backlog items:', error);
      errorToast(error?.message || t('collections.backlogActionFailed'));
    } finally {
      reloadCollection();
      setTimeout(() => pendingDrops.delete(dropId), 500);
    }
  }

  async function moveGroup(data, targetKey) {
    const parent = backlogItemsById.get(data.groupId);
    const offerParent = Boolean(parent) && sectionHasItem(data.sectionId, data.groupId);
    if (data.itemIds.length === 0) {
      if (data.headerInSourceSection && offerParent) await moveItemsToSection([parent], targetKey);
      return;
    }
    const moving = data.itemIds.map((id) => backlogItemsById.get(id)).filter(Boolean);
    if (moving.length === 0) return;
    const groupTitleText = groupTitle(data.groupId);
    const target = sectionName(targetKey);
    const movingIds = new Set(data.itemIds);
    const filtered = Boolean(collectionStore.effectiveBacklogSubFilterQL);
    const partialSource = filtered || (collectionStore.backlogHasMore && String(data.sectionId) === 'unassigned');
    const wholeGroup = !filtered && !collectionStore.backlogHasMore && backlogItems.every(
      (item) => item.id === data.groupId || groupOf(item.id) !== data.groupId || movingIds.has(item.id)
    );
    const summary = t('collections.moveEpicGroupMessage', { count: moving.length, epic: groupTitleText, target });
    const message = partialSource ? `${summary} ${t('collections.moveGroupPartialWarning')}` : summary;
    const options = {
      title: t('collections.moveEpicGroupTitle'),
      message,
      confirmText: t('collections.moveEpicGroupAction'),
      cancelText: t('common.cancel'),
      variant: 'info',
      icon: MoveRight,
    };
    if (!offerParent) {
      if (await confirm(options)) await moveItemsToSection(moving, targetKey);
      return;
    }
    const result = await confirmWithCheckbox({
      ...options,
      checkboxLabel: t('collections.moveEpicGroupIncludeEpic', { key: formatItemKey(parent) ?? groupTitleText }),
      checkboxChecked: wholeGroup,
    });
    if (result.confirmed) await moveItemsToSection(result.checked ? [parent, ...moving] : moving, targetKey);
  }


</script>

{#if loading}
  <div class="p-6">
    <div class="animate-pulse">{t('common.loading')}</div>
  </div>
{:else if workspace || !workspaceId}
  <StaticViewBackground
    backgroundStyle={styles.stationaryBackgroundStyle}
    contextVars={styles.contextVars}
    testid="backlog-view"
  >
    <!-- Content Container -->
      <!-- Header with view tabs -->
      <div class="mb-8">
        <ViewHeader
          workspaceName={workspace?.name || ''}
          collection={currentCollectionName}
          viewName="Backlog"
          itemCount={backlogTotal}
          shownCount={backlogShownCount}
        >
          {#snippet actions()}
            <div class="flex flex-wrap items-center justify-end gap-3">
              {#if availableGlobalIterations.length > 0}
                <ItemPicker
                  bind:value={addIterationPickerValue}
                  items={availableGlobalIterations}
                  config={iterationPickerConfig}
                  placeholder={t('iterations.addGlobalIteration')}
                  allowClear={false}
                  showSelectedInTrigger={false}
                  onSelect={handleIterationPickerSelect}
                >
                  {#snippet children()}
                    <span
                      class="inline-flex items-center gap-1.5 px-3 py-1.5 text-sm rounded-lg border transition-colors"
                      style="{styles.glassStyle?.(12) ?? ''} {styles.glassTextStyle ?? ''}"
                    >
                      <Plus class="w-4 h-4" />
                      {t('iterations.addGlobalIteration')}
                    </span>
                  {/snippet}
                </ItemPicker>
              {/if}
              <ButtonGroup testid="backlog-controls-group">
                {#snippet children(segment)}
                  <DropdownMenu
                    items={backlogFieldMenuItems}
                    triggerIcon={SlidersHorizontal}
                    triggerText={t('fields.fieldsButton')}
                    placement="bottom-end"
                    maxWidth="max-w-xs"
                    triggerClass={segment}
                    triggerActive={backlogFieldsActive}
                    triggerTestid="backlog-field-selector-trigger"
                  />
                  <button
                    type="button"
                    class={segment}
                    data-active={selection.selectionMode}
                    aria-pressed={selection.selectionMode}
                    title={t('collections.selectItems')}
                    onclick={selection.toggleSelectionMode}
                    data-testid="backlog-select-mode-toggle"
                  >
                    <CheckSquare class="w-4 h-4" />
                    {t('common.select')}
                  </button>
                {/snippet}
              </ButtonGroup>
              <CollectionViewSwitcher
                {workspaceId}
                {collectionId}
                activeView="backlog"
                publicSlug={collectionStore.publicSlug}
              />
            </div>
          {/snippet}
        </ViewHeader>
      </div>

      <!-- Controls Bar -->
      <div class="flex flex-wrap items-center gap-4 mb-6" data-testid="backlog-controls">
        <SearchInput
          bind:value={search.query}
          placeholder={t('common.search')}
          dataTestid="backlog-search-input"
        />
        <SubFilterBar {workspaceId} {collectionId} showCompletionToggle={false} />
      </div>

      {#if search.active && (search.debouncing || collectionStore.searchLoading)}
        <p class="-mt-2 mb-4 text-sm text-[var(--ctx-text-subtle,var(--ds-text-subtle))]" data-testid="backlog-search-status">
          {t('common.searching')}
        </p>
      {:else if search.active && collectionStore.searchError}
        <p class="-mt-2 mb-4 text-sm text-ds-text-danger" data-testid="backlog-search-error">
          {t('common.error')}
        </p>
      {/if}

      {#if search.active && backlogItems.length === 0}
        {#if !search.debouncing && !collectionStore.searchLoading && !collectionStore.searchError}
          <EmptyState
            icon={List}
            title={t('items.noItemsInFilter')}
            description={t('items.noItemsInFilter')}
          />
        {/if}
      {:else if backlogItems.length === 0 && visibleIterations.length === 0}
        <EmptyState
          icon={List}
          title={t('collections.noItemsInBacklog')}
          description={t('collections.noItemsInBacklogDesc')}
        />
      {:else}
        <!-- Backlog items grouped by iteration sections -->
        <div class="w-full" bind:this={backlogListElement} style="overflow-anchor: none;">
          <VirtualRows items={virtualBacklogRows} getKey={(row) => row.key}
            listElement={backlogListElement}
            estimateSize={(row) => row.kind === 'item' ? 56 : row.kind === 'group' ? 60 : row.kind === 'divider' ? 17 : 64}
            identity={`backlog:${workspaceId ?? ''}:${collectionId ?? ''}:${collectionStore.effectiveBacklogSubFilterQL}:${search.query}`}
            layoutRevision={`${visibleFields.join('|')}:${grouping?.typeId ?? ''}`}
            dragSources dragRevision={backlogDragRevision}
          >
            {#snippet row(entry, virtual)}
              {#if entry.kind === 'header'}
                <BacklogIterationSection
                  headerOnly virtualRow={virtual}
                  iteration={entry.section.iteration} items={entry.section.items}
                  collapsed={collapsedSections.has(entry.sectionId)}
                  {workspace} {itemTypes} {statuses} {priorities} {statusCategories} {styles} {dragState}
                  isGlobalAdded={addedGlobalIds.has(entry.sectionId)}
                  sectionHighlight={sectionDropHighlight.get(String(entry.sectionId)) || false}
                  onToggleCollapse={toggleCollapse} onStartIteration={startIteration}
                  onCompleteIteration={completeIteration} onRemoveGlobal={removeGlobalIteration}
                  sectionDndAction={registerBacklogSection}
                />
              {:else if entry.kind === 'group'}
                <BacklogGroupHeader virtualRow={virtual}
                  group={entry.group} sectionId={entry.sectionId} collapseKey={entry.groupCollapseKey}
                  collapsed={collapsedSections.has(entry.groupCollapseKey)} partial={entry.partial}
                  isBacklogItem={backlogItemsById.has(entry.group.parent.id)}
                  iterationName={iterationNameFor(entry.group.parent)}
                  {workspace} {itemTypes} {statuses} {priorities} {statusCategories} {styles} {dragState}
                  {backlogRowGap} {assignableIterations} {pendingActionItemIds} {visibleFields}
                  {storyPointsConfiguredForItem} storyPointsPendingItemIds={pendingStoryPointsItemIds}
                  onUpdateStoryPoints={updateStoryPoints}
                  onToggleCollapse={toggleCollapse} onOpenItem={openItem}
                  onMoveItemToBoundary={moveItemToBoundary} onAssignItemToIteration={assignItemToIteration}
                  sectionDndAction={registerBacklogSection} groupDndAction={registerGroupHeader}
                />
              {:else if entry.kind === 'divider'}
                <div use:virtual.attach class="py-2" data-testid={`backlog-ungrouped-divider-${entry.sectionId}`}>
                  <div class="border-t border-[color:var(--ctx-border,var(--ds-border))]"></div>
                </div>
              {:else if entry.kind === 'empty'}
                <div use:virtual.attach use:registerBacklogSection={entry.sectionId}
                  class="flex items-center justify-center py-6 px-4 rounded-lg border-2 border-dashed text-[color:var(--ctx-text-subtle,var(--ds-text-subtle))] border-[color:var(--ctx-border,var(--ds-border))]"
                  data-section-drop-zone data-iteration-id={entry.sectionId}
                  data-testid={`backlog-empty-section-${entry.sectionId}`}
                >{t('collections.dragItemsHere')}</div>
              {:else}
                <BacklogItemRow virtualRow={virtual} deferred={false} groupId={entry.groupId}
                  item={entry.item} sectionId={entry.sectionId}
                  {workspace} {itemTypes} {statuses} {priorities} {statusCategories} {styles} {dragState}
                  {backlogRowGap} {assignableIterations} {pendingActionItemIds} {visibleFields}
                  onOpenItem={openItem} onMoveItemToBoundary={moveItemToBoundary}
                  onAssignItemToIteration={assignItemToIteration}
                  {storyPointsConfiguredForItem} storyPointsPendingItemIds={pendingStoryPointsItemIds}
                  onUpdateStoryPoints={updateStoryPoints} itemDndAction={registerBacklogItem}
                />
              {/if}
            {/snippet}
          </VirtualRows>

          <!-- Load More -->
          {#if search.hasMore}
            <div class="mt-6 text-center">
              <Button
                variant="context"
                dataTestid={search.active ? 'backlog-search-load-more' : 'backlog-load-more'}
                disabled={collectionStore.loading}
                loading={search.loadingMore}
                onclick={() => (search.active ? search.loadMore() : collectionStore.loadMoreBacklog())}
              >
                {search.loadingMore ? t('common.loading') : t('common.loadMore')}
                {#if !search.loadingMore && search.remainingCount > 0}
                  ({search.remainingCount} {t('common.remaining')})
                {/if}
              </Button>
            </div>
          {/if}

          <!-- Summary -->
          <div class="mt-8 text-center">
            <p data-testid="backlog-count-summary" class="text-sm" style="color: var(--ctx-text-subtle, var(--ds-text-subtle));">
              {backlogCountSummary}
            </p>
          </div>
        </div>
      {/if}
  </StaticViewBackground>

  <BulkActionToolbar
    {selection}
    moveTargets={bulkMoveTargets}
    {priorities}
    testidPrefix="backlog"
  />
{:else}
  <div class="p-6">
    <div class="text-center" style="color: var(--ds-text-subtle);">
      {t('collections.workspaceNotFound')}
    </div>
  </div>
{/if}

<!-- Complete Iteration Dialog -->
<CompleteIterationDialog
  bind:show={completeIterationShow}
  iteration={iterationBeingCompleted}
  incompleteItems={iterationIncompleteItems}
  targetIterations={iterationCompleteTargets}
  onconfirm={handleCompleteIterationConfirm}
/>
