<script>
  import { onMount, untrack } from 'svelte';
  import { useEventListener } from 'runed';
  import { items } from '../../api/items.js';
  import { t } from '../../stores/i18n.svelte.js';
  import { resolveCreatedItemMembership } from './collectionService.js';
  import {
    collectionStore,
    reloadCollection,
    scheduleCollectionReconciliation,
  } from '../../stores/collectionContext.js';
  import { workspaceDataStore } from '../../stores/workspaceDataStore.svelte.js';
  import { collectionPreferences } from '../../stores/collectionPreferences.svelte.js';
  import { workspacesStore } from '../../stores/workspaces.svelte.js';
  import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
  import { capabilitiesStore } from '../../stores/capabilities.svelte.js';
  import { itemModalStore } from '../../stores/itemModalStore.svelte.js';
  import { useGradientStyles, loadWorkspaceGradient } from '../../stores/workspaceGradient.svelte.js';
  import Plus from '@lucide/svelte/icons/plus';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import Home from '@lucide/svelte/icons/home';
  import MapPin from '@lucide/svelte/icons/map-pin';
  import Settings from '@lucide/svelte/icons/settings';
  import ItemTypeIcon from '../../components/ItemTypeIcon.svelte';
  import EmptyState from '../../components/EmptyState.svelte';
  import Textarea from '../../components/Textarea.svelte';
  import EditableField from '../../editors/EditableField.svelte';
  import { draggable, dropTargetForElements, monitorForElements } from '@atlaskit/pragmatic-drag-and-drop/element/adapter';
  import { autoScrollForElements } from '@atlaskit/pragmatic-drag-and-drop-auto-scroll/element';
  import Tooltip from '../../components/Tooltip.svelte';
  import ViewHeader from '../../layout/ViewHeader.svelte';
  import Select from '../../components/Select.svelte';
  import StaticViewBackground from '../../layout/StaticViewBackground.svelte';
  import SubFilterBar from './SubFilterBar.svelte';
  import { errorToast } from '../../stores/toasts.svelte.js';
  import ItemKey from '../../components/ItemKey.svelte';
  import ItemCard from '../items/ItemCard.svelte';
  import Lozenge from '../../components/Lozenge.svelte';
  import { getStatusCategory } from '../../utils/statusColors.js';
  import { objectDisplayName } from '../../utils/systemLabels.js';
  import CollectionViewSwitcher from './CollectionViewSwitcher.svelte';
  import CollectionLevelFilter from './CollectionLevelFilter.svelte';
  import CollectionHierarchyLoadMore from './CollectionHierarchyLoadMore.svelte';
  import QuickAddForm from './QuickAddForm.svelte';
  import { childItemTypesForLevel } from '../../utils/hierarchy.js';
  import { showCreatedItemOutsideViewToast } from '../../utils/createdItemToast.js';
  import { useCollectionHierarchy } from '../../composables/useCollectionHierarchy.svelte.js';
  import {
    buildSwimlanes,
    childrenForLane,
    laneDropUpdate,
    mapSwimlaneStorageKey,
    SWIMLANE_DIMENSIONS,
  } from './swimlanes.js';

  let { workspaceId, collectionId = null } = $props();

  let workspace = $derived(workspaceDataStore.workspace);
  let loading = $state(true);
  // Level-scoped base page plus lazily loaded subtrees.
  const hierarchy = useCollectionHierarchy({
    getWorkspaceId: () => workspaceId ?? null,
    getCollectionId: () => collectionId ?? null,
    getMaxDepth: () => 0,
    getSubFilterQL: () => collectionStore.effectiveSubFilterQL,
  });
  let backboneItems = $state([]); // Current backbone items (horizontal)
  let childItemsByParent = $state({}); // Child items grouped by parent ID
  let itemTypes = $derived(workspaceDataStore.itemTypes);
  let statuses = $derived(workspaceDataStore.statuses);
  let statusCategories = $derived(workspaceDataStore.statusCategories);
  const workspaces = $derived(
    ($workspacesStore.regularWorkspaces || []).filter(w => workspacePermissions.canCreate(w.id))
  );
  let directoryReady = $derived($workspacesStore.loaded);
  let currentParentId = $state(null); // null = root level, otherwise parent ID for current backbone
  let hierarchyBreadcrumbs = $state([]); // Navigation breadcrumbs for hierarchy levels

  let currentCollectionName = $state('Default');

  // Quick-add state per parent
  let quickAddState = $state({}); // { [parentId]: { show: boolean, workspace: null, itemType: null, title: '', error: null } }

  // Inline editing state
  let titleEditors = $state({});

  let mapScrollElement = $state(null);
  let backboneHeight = $state(0);

  // Swimlane mode (Pro capability: map.swimlanes)
  let swimlaneSettingsOpen = $state(false);
  let swimlaneSettingsButton = $state(null);
  let swimlaneSettingsPanel = $state(null);
  let swimlaneDimension = $state(null);
  let swimlaneCollapsed = $state({});

  const swimlanesAvailable = $derived(capabilitiesStore.has('map.swimlanes'));

  function mapPreferenceScope() {
    return collectionId ? `collection-${collectionId}` : `workspace-${workspaceId || 'global'}`;
  }

  function loadSwimlanePreference() {
    const stored = collectionPreferences.viewStateValue(
      workspaceId,
      collectionId,
      'map',
      'swimlane_dimension'
    );
    if (stored !== undefined) {
      if (stored && SWIMLANE_DIMENSIONS.includes(stored)) swimlaneDimension = stored;
      return;
    }
    const saved = localStorage.getItem(mapSwimlaneStorageKey(mapPreferenceScope()));
    if (saved && SWIMLANE_DIMENSIONS.includes(saved)) {
      swimlaneDimension = saved;
    }
  }

  function setSwimlaneDimension(value) {
    swimlaneDimension = SWIMLANE_DIMENSIONS.includes(value) ? value : null;
    swimlaneCollapsed = {};
    collectionPreferences.patchViewState(workspaceId, collectionId, 'map', {
      swimlane_dimension: swimlaneDimension,
    });
  }

  function toggleSwimlaneCollapsed(laneKey) {
    swimlaneCollapsed = { ...swimlaneCollapsed, [laneKey]: swimlaneCollapsed[laneKey] !== true };
  }

  function onSwimlaneSettingsClickOutside(e) {
    if (!swimlaneSettingsOpen) return;
    if (
      swimlaneSettingsPanel &&
      !swimlaneSettingsPanel.contains(e.target) &&
      swimlaneSettingsButton &&
      !swimlaneSettingsButton.contains(e.target)
    ) {
      swimlaneSettingsOpen = false;
    }
  }

  useEventListener(() => (swimlaneSettingsOpen ? document : null), 'click', onSwimlaneSettingsClickOutside);

  const swimlaneDimensionOptions = $derived([
    { value: '', label: t('collections.mapSwimlaneOff') },
    { value: 'status', label: t('collections.mapSwimlaneStatus') },
    { value: 'status_category', label: t('collections.mapSwimlaneStatusCategory') },
    { value: 'assignee', label: t('collections.mapSwimlaneAssignee') },
    { value: 'priority', label: t('collections.mapSwimlanePriority') },
    { value: 'iteration', label: t('collections.mapSwimlaneIteration') },
    { value: 'milestone', label: t('collections.mapSwimlaneMilestone') },
  ]);

  const swimlaneNoneTitles = $derived({
    assignee: t('collections.mapSwimlaneNoAssignee'),
    priority: t('collections.mapSwimlaneNoPriority'),
    iteration: t('collections.mapSwimlaneNoIteration'),
    milestone: t('collections.mapSwimlaneNoMilestone'),
  });

  const swimlanes = $derived.by(() => {
    if (!swimlanesAvailable || !swimlaneDimension) return null;
    return buildSwimlanes({
      dimension: swimlaneDimension,
      items: Object.values(childItemsByParent).flat(),
      statuses,
      statusCategories,
      users: workspaceDataStore.users,
      priorities: workspaceDataStore.priorities,
      iterations: workspaceDataStore.iterations,
      milestones: workspaceDataStore.milestones,
      noneTitle: swimlaneNoneTitles[swimlaneDimension] || t('collections.roadmapNone'),
    });
  });


  // Hydrate only the assignees the visible swimlanes reference; the full
  // directory is never enumerated for the map.
  $effect(() => {
    const ids = Object.values(childItemsByParent)
      .flat()
      .map((item) => item.assignee_id)
      .filter(Boolean);
    if (ids.length > 0) void workspaceDataStore.hydrateUsers(ids);
  });

  // Centralized gradient styling
  const styles = useGradientStyles();

  // Listen for browser back/forward navigation
  function handlePopState() {
    loadStoryMapDataFromURL();
  }

  useEventListener(() => window, 'popstate', handlePopState);

  $effect(() => {
    if (!mapScrollElement) return;
    return autoScrollForElements({ element: mapScrollElement });
  });

  onMount(async () => {
    if (workspaceId) {
      await loadWorkspaceGradient(workspaceId);
    }
    await loadAllData();
  });

  // Sync the backbone and child row from the shared hierarchy loader.
  $effect(() => {
    if (!collectionStore.loading) {
      currentCollectionName = collectionStore.collectionName;
      hierarchy.allItems;
      untrack(() => processMapItems());
    }
  });

  async function loadAllData() {
    loading = true;
    // The directory only feeds quick-add workspace choices, so it warms
    // independently instead of gating the map paint.
    void workspacesStore.load();
    await Promise.all([
      workspaceId
        ? workspaceDataStore.initialize(workspaceId)
        : workspaceDataStore.initializeGlobal(),
    ]);
    loadStoryMapDataFromURL();
    loadSwimlanePreference();
    loading = false;
  }

  function loadStoryMapDataFromURL() {
    // Get parent ID from URL parameters
    const urlParams = new URLSearchParams(window.location.search);
    const parentParam = urlParams.get('parent');
    const parentId = parentParam ? parseInt(parentParam) : null;
    
    return loadStoryMapData(parentId);
  }

  async function updateHierarchyBreadcrumbs() {
    const newBreadcrumbs = [];

    if (currentParentId === null) {
      // At root level
      newBreadcrumbs.push({
        id: null,
        title: t('collections.rootLevel'),
        level: 'root',
        itemType: null
      });
    } else {
      try {
        // Build the path from root down to the current parent. /items/{id}/ancestors
        // returns the chain root→direct-parent (excluding the item itself) in one
        // request; append the current parent to complete the path. Two requests
        // total instead of one GET /items/{id} per ancestor level.
        const [ancestors, currentItem] = await Promise.all([
          items.getAncestors(currentParentId),
          items.get(currentParentId),
        ]);
        const pathItems = [...(ancestors || []), currentItem];

        // Add root level first
        newBreadcrumbs.push({
          id: null,
          title: t('collections.rootLevel'),
          level: 'root',
          itemType: null
        });

        // Add each level in the path
        pathItems.forEach((item, index) => {
          const isLast = index === pathItems.length - 1;
          const itemType = getItemTypeInfo(item.item_type_id);
          newBreadcrumbs.push({
            id: item.id,
            title: item.title,
            level: isLast ? 'current' : 'intermediate',
            itemType: itemType,
            isCurrent: isLast
          });
        });

      } catch (error) {
        if (error?.name === 'AbortError') {
          return;
        }
        console.error('Failed to build hierarchy path:', error);
        // Fallback to simple breadcrumb
        newBreadcrumbs.push({
          id: null,
          title: t('collections.rootLevel'),
          level: 'root',
          itemType: null
        });
        newBreadcrumbs.push({
          id: currentParentId,
          title: t('collections.currentLevel'),
          level: 'current',
          itemType: null,
          isCurrent: true
        });
      }
    }

    // Force reactive update by reassigning
    hierarchyBreadcrumbs = newBreadcrumbs;
  }

  function processMapItems() {
    const parentId = currentParentId;
    const index = hierarchy.hierarchyIndex;
    const newBackbone = parentId === null
      ? [...index.roots]
      : [...hierarchy.getChildren(parentId)];

    // Group child items by their parent ID (children of current backbone items)
    const newChildren = {};
    for (const backbone of newBackbone) {
      const children = hierarchy.getChildren(backbone.id);
      if (children?.length) newChildren[backbone.id] = [...children];
    }

    // Batch-assign to $state at the end
    backboneItems = newBackbone;
    childItemsByParent = newChildren;

    // Update breadcrumbs
    updateHierarchyBreadcrumbs();
  }

  function loadStoryMapData(parentId = null) {
    currentParentId = parentId;
    processMapItems();
  }

  function updateURL(parentId) {
    const url = new URL(window.location.href);
    if (parentId === null) {
      url.searchParams.delete('parent');
    } else {
      url.searchParams.set('parent', parentId.toString());
    }
    window.history.pushState({}, '', url);
  }

  function navigateToLevel(parentId) {
    updateURL(parentId);
    loadStoryMapData(parentId);
  }

  function drillDown(backboneItemId) {
    // Navigate to show the children of this backbone item as the new backbone
    updateURL(backboneItemId);
    loadStoryMapData(backboneItemId);
  }

  $effect(() => {
    return monitorForElements({
      onDrop({ source, location }) {
        const draggedItemId = parseInt(String(source.data.itemId));
        const target = location.current.dropTargets.length > 0
          ? location.current.dropTargets[0].data
          : {};
        const targetParentId = target.parentId != null
          ? parseInt(String(target.parentId))
          : null;
        if (targetParentId && draggedItemId) {
          moveItemToParent(draggedItemId, targetParentId, target.laneKey ?? null);
        }
      }
    });
  });

  function canEditItem(item) {
    return item && workspacePermissions.canEdit(item.workspace_id ?? workspaceId);
  }

  function registerMapDropZone(element, target) {
    const options = typeof target === 'object' && target !== null
      ? target
      : { parentId: target, laneKey: null };
    const reset = () => {
      element.style.borderColor = 'var(--ctx-border, var(--ds-border))';
      element.style.boxShadow = '';
    };
    const cleanup = dropTargetForElements({
      element,
      getData: () => ({ parentId: options.parentId, laneKey: options.laneKey ?? null }),
      onDragEnter: () => {
        element.style.borderColor = 'var(--ds-border-focused)';
        element.style.boxShadow = 'inset 0 0 0 2px var(--ds-border-focused)';
      },
      onDragLeave: reset,
      onDrop: reset,
    });
    return {
      destroy() {
        reset();
        cleanup();
      }
    };
  }

  // Apply the attribute a swimlane drop implies (e.g. iteration, milestone set).
  // Status moves go through the transition endpoint so workflow rules hold.
  async function applySwimlaneDrop(itemId, laneKey) {
    const lane = swimlanes?.find((l) => l.key === laneKey);
    if (!lane) return;

    const update = laneDropUpdate(lane, swimlaneDimension, statuses);
    if (update.transitionToStatusId != null) {
      const item = collectionStore.items.find((i) => i.id === itemId);
      const currentStatusId = item?.status_id ?? null;
      if (currentStatusId !== update.transitionToStatusId) {
        await items.transition(itemId, update.transitionToStatusId);
      }
      return;
    }
    if (Object.keys(update).length > 0) {
      await items.update(itemId, update);
    }
  }

  async function moveItemToParent(itemId, newParentId, laneKey = null) {
    if (!canEditItem(hierarchy.allItems.find(item => item.id === itemId))) return;
    try {

      // Update the item's parent_id
      const result = await items.update(itemId, { parent_id: newParentId });

      if (laneKey) {
        try {
          await applySwimlaneDrop(itemId, laneKey);
        } catch (laneError) {
          console.error('Failed to apply swimlane move:', laneError);
          errorToast(laneError.message || 'Failed to move the item to that lane', 'Cannot move item');
        }
      }

      // Reload data from central store
      reloadCollection();
    } catch (error) {
      console.error('Failed to move item:', error);

      // Show user-friendly error toast
      errorToast(error.message || 'Failed to move item due to hierarchy constraints', 'Cannot move item');
    }
  }

  function getItemTypeInfo(itemTypeId) {
    return itemTypes.find(type => type.id === itemTypeId);
  }

  function getStatusDisplayName(item) {
    const name = item?.status_name || item?.status || '';
    if (!name) return 'Status';
    return (objectDisplayName({ id: item?.status_id, name }, 'status') || name).replace('_', ' ');
  }

  function openItem(item) {
    itemModalStore.open(item.id, item.workspace_id ?? workspaceId);
  }

  function getPriorityColor(priority) {
    switch (priority?.toLowerCase()) {
      case 'critical': return 'bg-ds-status-danger-bg text-ds-text-danger';
      case 'high': return 'bg-ds-accent-orange-subtle text-ds-text-accent-orange';
      case 'medium': return 'bg-ds-status-warning-bg text-ds-text-warning';
      case 'low': return 'bg-ds-status-success-bg text-ds-text-success';
      default: return 'bg-ds-background-neutral text-ds-text-subtle';
    }
  }

  // Quick-add functions
  // Child types the workspace offers below a backbone item. A backbone item's
  // own type is normally workspace-bound, but a level-0 item can carry a type
  // the configuration set excludes (imports, API). Its level then comes from
  // the selected hierarchy level so the add card stays usable.
  function availableChildTypes(parentId) {
    const parentItem = backboneItems.find(item => item.id === parentId);
    if (!parentItem) return [];

    const parentType = getItemTypeInfo(parentItem.item_type_id);
    const parentLevel = parentType
      ? Number(parentType.hierarchy_level)
      : collectionStore.hierarchyLevel;

    return childItemTypesForLevel(itemTypes, parentLevel)
      .sort((a, b) => (a.sort_order ?? 0) - (b.sort_order ?? 0));
  }

  function canAddChildren(parentId) {
    return workspaces.length > 0 && availableChildTypes(parentId).length > 0;
  }

  function quickAddKey(parentId, laneKey) {
    return laneKey ? `${parentId}::${laneKey}` : `${parentId}`;
  }

  function initQuickAdd(parentId, laneKey = null) {
    const stateKey = quickAddKey(parentId, laneKey);
    const availableTypes = availableChildTypes(parentId);

    if (!workspaces.length || !availableTypes.length) return;

    const preselectedWorkspaceId = workspaces.find(w => w.id === Number(workspaceId))?.id
      ?? (workspaces.length === 1 ? workspaces[0].id : null);

    quickAddState[stateKey] = {
      show: true,
      parentId,
      laneKey,
      workspaceId: preselectedWorkspaceId,
      itemTypeId: availableTypes[0].id,
      availableTypes: availableTypes,
      title: '',
      saving: false,
      error: null
    };

    // Focus the textarea after it's rendered
    setTimeout(() => {
      const textarea = /** @type {HTMLTextAreaElement | null} */ (document.querySelector(`textarea[data-quick-add-parent="${stateKey}"]`));
      if (textarea) {
        textarea.focus();
      }
    }, 0);
  }

  function cancelQuickAdd(stateKey) {
    delete quickAddState[stateKey];
  }

  async function createChildItem(stateKey) {
    const state = quickAddState[stateKey];
    if (!state || state.saving) return;
    const parentId = state.parentId;

    // Validate
    if (!state.workspaceId || !workspacePermissions.canCreate(state.workspaceId)) {
      quickAddState[stateKey].error = 'Please select a workspace';
      return;
    }
    if (!state.itemTypeId) {
      quickAddState[stateKey].error = 'Please select an item type';
      return;
    }
    if (!state.title?.trim()) {
      quickAddState[stateKey].error = 'Please enter a title';
      return;
    }

    state.saving = true;
    let newItem;
    try {
      const lane = swimlanes?.find(l => l.key === state.laneKey);
      const { transitionToStatusId, ...fields } = lane
        ? laneDropUpdate(lane, swimlaneDimension, statuses)
        : {};
      newItem = await items.create({
        workspace_id: state.workspaceId,
        item_type_id: state.itemTypeId,
        title: state.title.trim(),
        description: '',
        parent_id: parentId,
        ...fields,
        ...(transitionToStatusId != null ? { status_id: transitionToStatusId } : {})
      });
    } catch (error) {
      console.error('Failed to create child item:', error);
      state.saving = false;
      state.error = 'Failed to create item: ' + (error.message || error);
      return;
    }
    if (quickAddState[stateKey] === state) cancelQuickAdd(stateKey);
    try {
      const membership = await resolveCreatedItemMembership(newItem, {
        workspaceId, collectionId, subFilterQL: collectionStore.effectiveSubFilterQL
      });

      if (membership === 'unknown') {
        // Never guess membership after a failed verification; reconcile instead.
        scheduleCollectionReconciliation();
      } else if (membership === 'nonmember') {
        // Show toast notification if item won't be visible
        const selectedWorkspace = workspaces.find(w => w.id === state.workspaceId);
        const workspaceName = selectedWorkspace?.name || t('collections.anotherWorkspace');
        const reason = collectionId
          ? t('collections.collectionFiltersReason')
          : t('collections.workspaceFilterReason');
        showCreatedItemOutsideViewToast(newItem, {
          message: t('collections.cardCreatedOutsideView', { workspace: workspaceName, reason }),
          onOpen: () => openItem(newItem),
        });
      }
    } catch (error) {
      console.error('Failed to check created card visibility:', error);
      scheduleCollectionReconciliation();
    }
    reloadCollection();
  }

  function updateQuickAddField(stateKey, field, value) {
    if (quickAddState[stateKey]) {
      quickAddState[stateKey][field] = value;
      quickAddState[stateKey].error = null;
    }
  }

  // Inline editing functions
  function startEditingItem(item, event) {
    event.stopPropagation();
    event.preventDefault(); // Prevent default double-click behavior
    titleEditors[item.id]?.startEditing();
  }

  async function saveEditingItem(item, draft) {
    if (!canEditItem(item)) return;
    const title = String(draft ?? '').trim();
    if (!title || title === item.title) return;

    try {
      await items.update(item.id, { title });

      // Update the local item
      item.title = title;

      // Force reactivity
      backboneItems = [...backboneItems];
      childItemsByParent = { ...childItemsByParent };
    } catch (error) {
      console.error('Failed to update item title:', error);
      throw error;
    }
  }

</script>

{#if loading}
  <div class="p-6">
    <div class="animate-pulse">{t('collections.loadingStoryMap')}</div>
  </div>
{:else if workspace || !workspaceId}
  <StaticViewBackground
    backgroundStyle={styles.stationaryBackgroundStyle}
    contextVars={styles.contextVars}
    fullWidth
    rootClass="h-full min-w-0"
    contentClass="flex h-full flex-col"
    testid="map-view"
  >
    <!-- Header -->
    <div class="shrink-0 p-6 border-b" style="border-color: var(--ctx-border, var(--ds-border));">

      <ViewHeader
        workspaceName={workspace?.name || ''}
        collection={currentCollectionName}
        viewName="Map"
        itemCount={collectionStore.collectionTotal}
          shownCount={collectionStore.loading ? null : backboneItems.length + Object.values(childItemsByParent).flat().length}
      >
        {#snippet actions()}
          {#if swimlanesAvailable}
            <div class="relative">
              <button
                bind:this={swimlaneSettingsButton}
                data-testid="map-swimlanes-button"
                class="flex items-center gap-1.5 px-3 py-1.5 text-sm rounded transition-colors"
                style="background-color: var(--ctx-surface, var(--ds-background-neutral)); color: var(--ds-text); border: 1px solid var(--ctx-border, var(--ds-border));"
                onclick={() => (swimlaneSettingsOpen = !swimlaneSettingsOpen)}
              >
                <Settings class="w-4 h-4" />
                {t('collections.mapSwimlanes')}
              </button>
              {#if swimlaneSettingsOpen}
                <div
                  bind:this={swimlaneSettingsPanel}
                  class="absolute right-0 top-full mt-1 rounded-lg shadow-xl z-[60] p-4"
                  style="background-color: var(--ds-surface-raised); border: 1px solid var(--ds-border); min-width: 240px;"
                  data-testid="map-swimlanes-panel"
                >
                  <div class="block text-xs mb-1" style="color: var(--ds-text-subtle);">{t('collections.mapSwimlaneDimension')}</div>
                  <Select
                    id="map-swimlane-dimension"
                    value={swimlaneDimension || ''}
                    options={swimlaneDimensionOptions}
                    size="small"
                    portalOwner="map-swimlanes"
                    onchange={(value) => setSwimlaneDimension(value)}
                  />
                </div>
              {/if}
            </div>
          {/if}
        {/snippet}
      </ViewHeader>

      <!-- Controls Bar -->
      <div class="flex items-center gap-4 mt-4">
        <SubFilterBar {workspaceId} {collectionId} />
        <CollectionLevelFilter {workspaceId} {collectionId} />
      </div>

      <!-- Hierarchy Breadcrumbs -->
      {#if hierarchyBreadcrumbs.length > 0}
        <div class="mt-4">
          <!-- Breadcrumb Navigation -->
          <div class="flex items-center gap-1 flex-wrap">
            {#each hierarchyBreadcrumbs as breadcrumb, index (breadcrumb.id)}
              <!-- Separator -->
              {#if index > 0}
                <ChevronRight class="w-4 h-4" style="color: var(--ctx-text-subtle, var(--ds-text-subtle));" />
              {/if}

              <!-- Breadcrumb Button -->
              <button
                onclick={() => navigateToLevel(breadcrumb.id)}
                class="flex items-center gap-1.5 px-2.5 py-1.5 rounded-md transition-all {breadcrumb.isCurrent ? 'font-normal' : ''}"
                style="{breadcrumb.isCurrent
                  ? 'color: var(--ctx-text-interactive, var(--ds-interactive)); background-color: var(--ctx-surface-info, var(--ds-surface-information)); border: 1px solid var(--ctx-border-focused, var(--ds-border-focused)); backdrop-filter: var(--ctx-backdrop, none);'
                  : 'color: var(--ctx-text-subtle, var(--ds-text)); background-color: transparent; border: 1px solid transparent;'}"
              >
                <!-- Icon -->
                {#if breadcrumb.level === 'root'}
                  <Home class="w-3.5 h-3.5" />
                {:else if breadcrumb.itemType}
                  <ItemTypeIcon itemType={breadcrumb.itemType} />
                {/if}

                <!-- Text -->
                <span class="text-sm">
                  {#if breadcrumb.itemType && breadcrumb.level !== 'root'}
                    <span>{objectDisplayName(breadcrumb.itemType, 'item_type')}:</span>
                  {/if}
                  {breadcrumb.title}
                </span>
              </button>
            {/each}
          </div>

          <!-- Level Summary (for current level) -->
          {#if hierarchyBreadcrumbs.length > 0}
            {@const currentBreadcrumb = hierarchyBreadcrumbs[hierarchyBreadcrumbs.length - 1]}
            {#if currentBreadcrumb.isCurrent}
              <div class="mt-3 flex items-center gap-3 text-xs" style="color: var(--ctx-text-subtle, var(--ds-text-subtle));">
                <span>
                  Showing <strong>{backboneItems.length}</strong> {objectDisplayName(currentBreadcrumb.itemType, 'item_type') || 'item'}{backboneItems.length !== 1 ? 's' : ''}
                </span>
                <span>•</span>
                <span>
                  <strong>{Object.values(childItemsByParent).flat().length}</strong> child item{Object.values(childItemsByParent).flat().length !== 1 ? 's' : ''}
                </span>
              </div>
            {/if}
          {/if}
        </div>
      {/if}
    </div>

    <!-- Story Map Container -->
    <div
      bind:this={mapScrollElement}
      class="min-h-0 flex-1 overflow-auto px-6 pb-6"
      style:scroll-padding-top="{backboneHeight}px"
      data-testid="map-scroll-container"
    >
      <div class="min-w-max">
        {#snippet backboneCard(backboneItem)}
          {@const itemType = getItemTypeInfo(backboneItem.item_type_id)}
          <ItemCard compact>
            <!-- Title -->
            <button
              data-testid="map-backbone-item-{backboneItem.id}"
              onclick={() => openItem(backboneItem)}
              class="text-sm mb-2 leading-snug text-left w-full line-clamp-2 transition-colors"
              style="{styles.glassTextStyle}"
            >
              {backboneItem.title}
            </button>

            <!-- Bottom row: Key, Icon, Status, Drill Down -->
            <div class="flex items-center justify-between">
              <div class="flex items-center gap-2">
                {#if backboneItem.item_type_icon || itemType}
                  <ItemTypeIcon
                    {itemType}
                    icon={backboneItem.item_type_icon}
                    color={backboneItem.item_type_color}
                    title={objectDisplayName(itemType ?? { id: backboneItem.item_type_id, name: backboneItem.item_type_name }, 'item_type') || undefined}
                    testId={`map-item-type-icon-${backboneItem.id}`}
                  />
                {/if}
                <ItemKey item={backboneItem} {workspace}
                  style={styles.glassSubtleTextStyle}
                />
              </div>

              <div class="flex items-center gap-1.5">
                <Tooltip class="flex items-center" content={getStatusDisplayName(backboneItem)}>
                  {#snippet children()}
                    <Lozenge
                      square
                      customBg={getStatusCategory(backboneItem.status_name || backboneItem.status, statuses, statusCategories)?.color || 'var(--ds-text-subtle)'}
                    />
                  {/snippet}
                </Tooltip>
                <!-- Drill Down Arrow (only show if item has children) -->
                {#if childItemsByParent[backboneItem.id]?.length > 0}
                  <Tooltip content={t('collections.drillDown')}>
                    {#snippet children()}
                      <button
                        data-testid="map-drill-down-{backboneItem.id}"
                        onclick={() => drillDown(backboneItem.id)}
                        class="hover-bg p-1.5 rounded-full transition-colors group"
                        style="color: var(--ds-interactive);"
                      >
                        <ChevronDown class="w-3.5 h-3.5 group-hover:scale-110 transition-transform" />
                      </button>
                    {/snippet}
                  </Tooltip>
                {/if}
              </div>
            </div>
          </ItemCard>
        {/snippet}

        {#snippet childCard(childItem)}
          {@const childItemType = getItemTypeInfo(childItem.item_type_id)}
          {@const editable = canEditItem(childItem)}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div
            {@attach editable ? element => draggable({ element, getInitialData: () => ({ itemId: childItem.id }) }) : undefined}
            class="item-card rounded border p-3"
            class:cursor-move={editable}
            style="box-shadow: var(--ds-shadow-raised); {styles.cardStyle(4)}"
            data-item-id={childItem.id}
            data-testid="draggable-item-{childItem.id}"
            ondblclick={editable ? (e) => startEditingItem(childItem, e) : undefined}
          >
            <!-- Title -->
            <EditableField
              bind:this={titleEditors[childItem.id]}
              headless
              multiline
              value={childItem.title}
              {editable}
              oncommit={(draft) => saveEditingItem(childItem, draft)}
            >
              {#snippet display()}
                <h4 class="text-sm mb-2 leading-snug line-clamp-2" style="{styles.glassTextStyle}">
                  {childItem.title}
                </h4>
              {/snippet}
              {#snippet editor({ draft, setDraft })}
                <Textarea
                  data-item-id={childItem.id}
                  value={draft ?? ''}
                  class="text-sm mb-2 leading-snug w-full resize-none overflow-hidden bg-transparent border-none outline-none p-0 m-0"
                  style="color: var(--ds-text); caret-color: var(--ds-text);"
                  rows={2}
                  oninput={(e) => setDraft(e.currentTarget.value)}
                  onclick={(e) => e.stopPropagation()}
                  autofocus
                />
              {/snippet}
            </EditableField>

            <!-- Bottom row: Key, Icon, Status -->
            <div class="flex items-center justify-between">
              <div class="flex items-center gap-2">
                {#if childItemType}
                  <ItemTypeIcon itemType={childItemType} />
                {/if}
                <ItemKey item={childItem} {workspace}
                  style={styles.glassSubtleTextStyle}
                />
              </div>
              <Tooltip class="flex items-center" content={getStatusDisplayName(childItem)}>
                {#snippet children()}
                  <Lozenge
                    square
                    customBg={getStatusCategory(childItem.status_name || childItem.status, statuses, statusCategories)?.color || 'var(--ds-text-subtle)'}
                  />
                {/snippet}
              </Tooltip>
            </div>
          </div>
        {/snippet}

        {#snippet columnContent(parentId, laneKey, childItems, showChildCountHeader)}
          <div
            use:registerMapDropZone={laneKey ? { parentId, laneKey } : parentId}
            class="{laneKey ? 'min-h-24' : 'min-h-96'} p-3 rounded border-2 border-dashed transition-all"
            style="border-color: var(--ctx-border, var(--ds-border)); background-color: var(--ctx-surface-overlay, var(--ds-surface-overlay)); backdrop-filter: var(--ctx-backdrop, none);"
            data-parent-id={parentId}
            data-testid={laneKey ? `map-lane-cell-${parentId}-${laneKey}` : `drop-zone-${parentId}`}
          >
            {#if showChildCountHeader}
              <h3 class="text-sm mb-3 text-center" style={styles.glassTextStyle}>
                {t('collections.childWorkItems', { count: childItems.length })}
              </h3>
            {/if}

            <div class="space-y-2">
              {#each childItems as childItem}
                {@render childCard(childItem)}
              {/each}

              <!-- Add Card button when there are existing items -->
              {#if !quickAddState[quickAddKey(parentId, laneKey)]?.show && childItems.length > 0 && canAddChildren(parentId)}
                <button
                  data-testid={`map-add-card-${parentId}`}
                  onclick={() => initQuickAdd(parentId, laneKey)}
                  class="map-add-card w-full flex items-center gap-2 px-3 py-2 text-sm rounded border-2 border-dashed transition-colors"
                  style="background-color: transparent; color: var(--ds-text-subtle);"
                >
                  <Plus class="w-4 h-4" />
                  {t('collections.addCard')}
                </button>
              {/if}

              <!-- Quick Add / Empty State -->
              {#if !laneKey && !quickAddState[quickAddKey(parentId, laneKey)]?.show && childItems.length === 0}
                {#if canAddChildren(parentId)}
                  <button
                    data-testid={`map-add-card-${parentId}`}
                    onclick={() => initQuickAdd(parentId, laneKey)}
                    class="map-add-card w-full flex items-center gap-2 px-3 py-2 text-sm rounded border-2 border-dashed transition-colors"
                    style="background-color: transparent; color: var(--ds-text-subtle);"
                  >
                    <Plus class="w-4 h-4" />
                    {t('collections.addCard')}
                  </button>
                {/if}
              {/if}

              <!-- Quick Add Form -->
              {#if quickAddState[quickAddKey(parentId, laneKey)]?.show}
                <QuickAddForm
                  parentId={quickAddKey(parentId, laneKey)}
                  formState={quickAddState[quickAddKey(parentId, laneKey)]}
                  {workspaces}
                  directoryLoading={!directoryReady}
                  compact={true}
                  cardBgStyle={styles.cardStyle(8)}
                  onUpdateField={updateQuickAddField}
                  onCreate={createChildItem}
                  onCancel={cancelQuickAdd}
                />
              {/if}
            </div>
          </div>
        {/snippet}

        <!-- Backbone (Horizontal) -->
        <div
          bind:clientHeight={backboneHeight}
          class="sticky top-0 z-10 -mx-6 grid gap-x-6 px-6 py-4"
          style="grid-template-columns: repeat({backboneItems.length}, 16rem); background-color: var(--ctx-surface); backdrop-filter: var(--ctx-backdrop);"
        >
          {#each backboneItems as backboneItem (backboneItem.id)}
            <div class="self-start">
              {@render backboneCard(backboneItem)}
            </div>
          {/each}
        </div>

        {#if swimlanes}
          <!-- Swimlane bands slicing every column -->
          {#each swimlanes as lane (lane.key)}
            {@const laneExpanded = swimlaneCollapsed[lane.key] !== true}
            <section class="mb-6" data-testid={`map-lane-${lane.key}`}>
              <div class="mb-3 flex items-center">
                <button
                  data-testid={`map-lane-header-${lane.key}`}
                  class="flex items-center gap-2 rounded px-2 py-1 transition-colors"
                  style="background-color: var(--ctx-surface-overlay, var(--ds-surface-overlay)); border: 1px solid var(--ctx-border, var(--ds-border)); backdrop-filter: var(--ctx-backdrop, none);"
                  onclick={() => toggleSwimlaneCollapsed(lane.key)}
                  aria-expanded={laneExpanded}
                >
                  <ChevronDown
                    class="w-3.5 h-3.5 transition-transform"
                    style="color: var(--ds-text-subtle); transform: rotate({laneExpanded ? 0 : -90}deg);"
                  />
                  {#if lane.color}
                    <span class="h-2 w-2 rounded-full shrink-0" style="background-color: {lane.color};"></span>
                  {/if}
                  <span class="text-sm" style={styles.glassTextStyle}>{lane.title}</span>
                  {#if lane.sublabel}
                    <span class="text-xs" style="color: var(--ds-text-subtle);">{lane.sublabel}</span>
                  {/if}
                  <span class="text-xs" data-testid={`map-lane-count-${lane.key}`} style="color: var(--ds-text-subtle);">{lane.count}</span>
                </button>
              </div>
              {#if laneExpanded}
                <div class="grid gap-x-6" style="grid-template-columns: repeat({backboneItems.length}, 16rem);">
                  {#each backboneItems as backboneItem (backboneItem.id)}
                    {@const laneChildren = childrenForLane(childItemsByParent[backboneItem.id], lane, swimlaneDimension, statuses, statusCategories)}
                    {@render columnContent(backboneItem.id, lane.key, laneChildren, false)}
                  {/each}
                </div>
              {/if}
            </section>
          {/each}
        {:else}
          <div class="grid gap-x-6" style="grid-template-columns: repeat({backboneItems.length}, 16rem);">
            {#each backboneItems as backboneItem (backboneItem.id)}
              {@render columnContent(backboneItem.id, null, childItemsByParent[backboneItem.id] || [], true)}
            {/each}
          </div>
        {/if}

        <!-- Empty State for when there are no backbone items -->
        {#if backboneItems.length === 0}
          <div class="flex items-center justify-center w-full min-h-[400px]">
            <EmptyState
              icon={MapPin}
              title={t('collections.noTopLevelItems')}
              description={t('collections.noTopLevelItemsDesc')}
            />
          </div>
        {/if}
      </div>
    </div>

    <CollectionHierarchyLoadMore testid="map-load-more" />
  </StaticViewBackground>
{:else}
  <div class="p-6">
    <EmptyState
      icon={null}
      title={t('collections.workspaceNotFound')}
    />
  </div>
{/if}

<style>
  /* Enhanced drag and drop styles */
  [data-testid^="draggable-item"] {
    transition: background-color 140ms ease-in-out;
  }

  [data-testid^="draggable-item"]:hover {
    background-color: var(--ds-surface-raised-hovered) !important;
  }

  [data-testid^="drop-zone"],
  [data-testid^="map-lane-cell"] {
    transition: border-color 0.2s ease, background-color 0.2s ease;
  }

  [data-testid^="drop-zone"]:hover,
  [data-testid^="map-lane-cell"]:hover {
    border-color: var(--ds-border-focused);
    background-color: var(--ds-background-selected);
  }
  /* Dashed add-card button; resting border follows the row's --ctx-border. */
  .map-add-card {
    border-color: var(--ctx-border, var(--ds-border));
  }

  .map-add-card:hover {
    border-color: var(--ds-border-focused);
    color: var(--ds-interactive);
  }
</style>
