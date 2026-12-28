<script>
  import FragmentLinks from '../components/FragmentLinks.svelte';
  import { getContext, onMount, untrack } from 'svelte';
  import Plus from '@tabler/icons-svelte-runes/icons/plus';
  import ArrowLeft from '@tabler/icons-svelte-runes/icons/arrow-left';
  import CheckSquare from '@tabler/icons-svelte-runes/icons/square-check';
  import Calendar from '@tabler/icons-svelte-runes/icons/calendar';
  import Home from '@tabler/icons-svelte-runes/icons/home';
  import Settings from '@tabler/icons-svelte-runes/icons/settings';
  import BookOpen from '@tabler/icons-svelte-runes/icons/book';
  import ChevronDown from '@tabler/icons-svelte-runes/icons/chevron-down';
  import IconChevronRight from '@tabler/icons-svelte-runes/icons/chevron-right';
  import Palette from '@tabler/icons-svelte-runes/icons/palette';
  import IconMessageChatbot from '@tabler/icons-svelte-runes/icons/message-chatbot';
  import Pencil from '@tabler/icons-svelte-runes/icons/pencil';
  import { workspaceViewItems, workspaceOnlyViews, testNavigationItems, visibleWorkspaceSettingsItems, workspaceSettingsViews, workspaceSettingsRoute, collectionSwitchUrl } from '../navigation/workspaceNavigation.js';
  import { viewSettingsStore } from '../stores/viewSettings.svelte.js';
  import { useLastSettled } from '../composables/useLastSettled.svelte.js';
  import { navigate, currentRoute } from '../router.js';
  import { canConfigureBoard } from '../features/collections/boardPermissions.js';
  import { workspacePermissions } from '../stores/workspacePermissions.svelte.js';
  import { moduleSettings } from '../stores/moduleSettings.js';
  import { workspaceCollectionCatalog } from '../stores/workspaceCollectionCatalog.svelte.js';
  import DropdownMenu from '../layout/DropdownMenu.svelte';
  import ScrollableSidebar from '../layout/ScrollableSidebar.svelte';
  import SidebarResizeHandle from '../layout/SidebarResizeHandle.svelte';
  import Tooltip from '../components/Tooltip.svelte';
  import BackButton from '../components/BackButton.svelte';
  import PagesNavSidebar from '../features/pages/PagesNavSidebar.svelte';
  import { TEST_CASE_NAVIGATION } from '../features/testing/testCaseNavigation.js';
  import WorkspaceAdminNav from './WorkspaceAdminNav.svelte';
  import { i18n, t } from '../stores/i18n.svelte.js';
  import { workspaceGradientIndex, applyToAllViews, loadWorkspaceGradient, getGradientStyle } from '../stores/workspaceGradient.svelte.js';
  import {
    uiStore,
    WS_SIDEBAR_DEFAULT_WIDTH,
    WS_SIDEBAR_MAX_WIDTH,
    WS_SIDEBAR_MIN_WIDTH,
  } from '../stores/ui.svelte.js';

  const MAX_WIDTH = WS_SIDEBAR_MAX_WIDTH;
  const COLLAPSE_THRESHOLD = 100;
  const COLLAPSED_WIDTH = 48;

  const PERSONAL_NAV_ITEMS = [
    { icon: CheckSquare, labelKey: 'personal.myTasks', route: '/personal', view: 'personal-workspace' },
    { icon: BookOpen, labelKey: 'personal.reviews', route: '/personal/reviews', view: 'workspace-reviews' },
    { icon: Calendar, labelKey: 'personal.weeklyCalendar', route: '/personal/calendar', view: 'workspace-calendar' },
    { icon: IconMessageChatbot, labelKey: 'settings.aiFeatures.features.plan_my_day.name', route: '/personal/plan', view: 'personal-plan' },
  ];

  // Full list of workspace admin route views (registry-driven).
  const SETTINGS_VIEWS = workspaceSettingsViews;

  let isCollapsed = $derived($uiStore.wsSidebarCollapsed);

  let { workspaceId = null, workspace = null, pending = false } = $props();
  let collectionMenuOpen = $state(false);

  let collections = $state([]);
  let currentCollectionId = $state(null); // Track by ID instead of name
  let currentCollectionName = $state(''); // For display
  let collectionDisplayName = $derived(currentCollectionId ? currentCollectionName : t('collections.allItems'));
  let collectionDropdownItems = $state([]);
  let testsExpanded = $state(true);
  let workspaceToolsExpanded = $state(true);
  let lastCollectionId = undefined; // Plain variable to prevent infinite loop in $effect

  // Workspace view registries live in navigation/workspaceNavigation.js
  const workspaceOnlyViewIds = new Set(
    workspaceOnlyViews.map(view => view.id)
  );
  const activeTestNavId = $derived.by(() => getActiveTestNavId($currentRoute));
  const isSettingsView = $derived(SETTINGS_VIEWS.includes($currentRoute.view) || $currentRoute.view==='workspace-settings-extension');
  const isPagesView = $derived(['workspace-pages', 'workspace-pages-archived'].includes($currentRoute.view));
  const freshViewSet = $derived(new Set(viewSettingsStore.enabledViewIds(workspaceId, currentCollectionId)));
  const enabledViewSet = useLastSettled(
    () => freshViewSet,
    () => viewSettingsStore.entryFor(workspaceId, currentCollectionId) !== null
  );
  // Collection-scoped views filtered by the scope's enabled-views setting.
  const visibleWorkspaceViews = $derived.by(() => {
    const enabled = enabledViewSet.current;
    return workspaceViewItems.filter((view) => enabled.has(view.id));
  });
  // First enabled view — workspace-only views cannot be collection-scoped.
  const defaultCollectionView = $derived.by(() => {
    return workspaceViewItems.find((view) => freshViewSet.has(view.id))?.id || 'backlog';
  });

  // Workspace-scope nav visibility (views plus tools/test entries). Tools
  // render in collection contexts too, so keep the workspace entry warm.
  const workspaceSettingsLoaded = () => viewSettingsStore.entryFor(workspaceId) !== null;
  const enabledNavSet = useLastSettled(
    () => new Set(viewSettingsStore.enabledNavIds(workspaceId)),
    workspaceSettingsLoaded
  );
  const testsEnabled = useLastSettled(
    () => viewSettingsStore.testsVisible(workspaceId, null, $moduleSettings),
    workspaceSettingsLoaded
  );
  const requirementsOnly = $derived(['workspace-requirements', 'workspace-requirement-create'].includes($currentRoute.view) && enabledNavSet.current.has('requirements'));
  const documentTree = $derived(requirementsOnly || (isPagesView && enabledNavSet.current.has('requirements')));
  const minWidth = $derived(documentTree ? 264 : WS_SIDEBAR_MIN_WIDTH);
  const defaultWidth = $derived(documentTree ? 320 : WS_SIDEBAR_DEFAULT_WIDTH);
  const sidebarWidth = $derived($uiStore.wsSidebarWidth === WS_SIDEBAR_DEFAULT_WIDTH
    ? defaultWidth : Math.max(minWidth, $uiStore.wsSidebarWidth));

  // Permission-based visibility
  const canViewTests = $derived.by(() => workspacePermissions.canViewTests(workspaceId));
  const testCaseNavigation = getContext(TEST_CASE_NAVIGATION);
  const showTests = $derived(
    canViewTests && !workspace?.is_personal && !currentCollectionId && testsEnabled.current
  );
  const inTests = $derived(showTests && (activeTestNavId !== null || $currentRoute.view==='workspace-testing-extension'));
  const canManageActions = $derived.by(() => workspacePermissions.canManageActions(workspaceId));
  const canAdmin = $derived.by(() => workspacePermissions.canAdminWorkspace(workspaceId));
  const visibleSettingsItems = $derived.by(() =>
    visibleWorkspaceSettingsItems(workspaceId, (wsId, permission) =>
      workspacePermissions.hasPermission(wsId, permission)
    )
  );
  const canViewPages = $derived.by(() => workspacePermissions.hasPermission(workspaceId, 'page.view'));

  // Filter workspace-only views based on nav visibility and permissions.
  const filteredWorkspaceOnlyViews = $derived.by(() => {
    return workspaceOnlyViews.filter(view => {
      if (!enabledNavSet.current.has(view.id)) return false;
      if (view.id === 'agents') return canAdmin;
      if (view.id === 'actions') return canManageActions;
      if (view.id === 'pages' || view.id === 'requirements') return canViewPages;
      return true;
    });
  });
  const canConfigureWorkspaceNav = $derived.by(() =>
    workspacePermissions.canAdminWorkspace(workspaceId)
  );
  const currentCollectionObject = $derived.by(() =>
    collections.find((c) => String(c.id) === String(currentCollectionId)) ?? null
  );
  const canConfigureCollectionNav = $derived(
    canConfigureBoard(null, currentCollectionId, currentCollectionObject)
  );

  // Gradient detection
  const gradientStyle = $derived.by(() => ($applyToAllViews && $workspaceGradientIndex > 0) ? getGradientStyle($workspaceGradientIndex) : null);
  const hasGradient = $derived.by(() => gradientStyle !== null);
  const sidebarBgClass = $derived.by(() => hasGradient ? 'backdrop-blur-sm' : '');
  const sidebarBgStyle = $derived.by(() => hasGradient
    ? 'background-color: color-mix(in srgb, var(--ds-surface) 95%, transparent); border-color: var(--ds-border); --scrollable-sidebar-fade-color: var(--ds-surface);'
    : 'background-color: var(--ds-surface); border-color: var(--ds-border); --scrollable-sidebar-fade-color: var(--ds-surface);');

  onMount(async () => {
    if (workspaceId) {
      await loadWorkspaceGradient(workspaceId);
    }
  });

  // Writes invalidate the active catalog; teardown only cancels this consumer.
  $effect(() => {
    const targetWorkspace = workspaceId;
    void workspaceCollectionCatalog.revision;
    if (pending) return;
    let active = true;
    untrack(() => {
      syncCollectionWithRoute($currentRoute.params.collectionId);
      if (targetWorkspace) void loadCollections(targetWorkspace, () => active);
    });
    return () => { active = false; };
  });

  // Keep the enabled-views lookup warm for the current scope, plus the
  // workspace scope so tools entries filter correctly inside collections.
  $effect(() => {
    if (workspaceId && !pending) {
      viewSettingsStore.load(workspaceId, currentCollectionId);
      viewSettingsStore.load(workspaceId, null);
    }
  });

  $effect(() => {
    $currentRoute.path;
    collectionMenuOpen = false;
  });

  // Reactive statement to sync collection with route changes
  $effect(() => {
    syncCollectionWithRoute($currentRoute.params.collectionId);
  });
  $effect(() => {
    i18n.locale;
    buildCollectionDropdownItems();
  });
  $effect(() => {
    if (currentCollectionId !== lastCollectionId) {
      lastCollectionId = currentCollectionId;
      workspaceToolsExpanded = currentCollectionId === null;
    }
  });

  function syncCollectionWithRoute(routeCollectionId) {
    if (routeCollectionId) {
      currentCollectionId = routeCollectionId;
      // Update the display name based on ID
      const collection = collections.find(c => c.id == routeCollectionId);
      currentCollectionName = collection?.name || '';
    } else {
      currentCollectionId = null;
      currentCollectionName = '';
    }
    buildCollectionDropdownItems();
  }

  async function loadCollections(targetWorkspace, isActive) {
    try {
      const result = await workspaceCollectionCatalog.load(targetWorkspace);
      if (!isActive()) return;
      collections = filterCollectionsForWorkspace(result, targetWorkspace);

      // Sync with current route (reactive statement will handle this, but we need to rebuild dropdown)
      syncCollectionWithRoute($currentRoute.params.collectionId);
    } catch (error) {
      if (!isActive() || error?.name === 'AbortError') return;
      console.error('Failed to load collections:', error);
      collections = [];
      currentCollectionId = null;
      currentCollectionName = '';
      buildCollectionDropdownItems();
    }
  }

  // Helper function to determine if a collection is associated with a workspace
  // Only checks direct workspace_id association - QL query content does not affect where a collection appears
  function isCollectionAssociatedWithWorkspace(collection, targetWorkspaceId) {
    const collectionWorkspaceId = collection.workspace_id ?? collection.workspaceId;
    return collectionWorkspaceId && Number(collectionWorkspaceId) === Number(targetWorkspaceId);
  }

  // Filter collections to show only those relevant to the current workspace
  function filterCollectionsForWorkspace(allCollections, targetWorkspaceId) {
    return allCollections.filter(collection =>
      isCollectionAssociatedWithWorkspace(collection, targetWorkspaceId)
    );
  }

  // Helper function to truncate long workspace names
  function truncateWorkspaceName(name) {
    if (!name) return t('common.workspace');
    // Truncate to ~20 characters to fit in 2 lines max
    if (name.length <= 20) return name;
    return name.substring(0, 17) + '...';
  }

  function buildCollectionDropdownItems() {
    // Build the items array first, then assign once to avoid multiple state updates
    const items = [];

    // Always add the unfiltered workspace view first (shows all items)
    const workspaceName = truncateWorkspaceName(workspace?.name);
    items.push({
      id: 'default',
      type: 'regular',
      testid: 'workspace-collection-option-default',
      title: `${workspaceName} — ${t('collections.allItems')}`,
      badge: currentCollectionId === null ? '✓' : null,
      badgeStyle: currentCollectionId === null ? 'color: var(--ds-text-link);' : 'color: var(--ds-text-subtlest);',
      style: currentCollectionId === null ? 'background-color: var(--ds-background-selected); color: var(--ds-text); font-weight: var(--ds-weight-medium);' : '',
      onClick: () => selectCollection(null)
    });

    // Add workspace-specific collections if any exist
    if (collections.length > 0) {
      const collectionItems = collections.map(collection => ({
        id: `collection-${collection.id}`,
        type: 'regular',
        testid: `workspace-collection-option-${collection.id}`,
        title: collection.name,
        subtitle: collection.description || undefined,
        badge: currentCollectionId == collection.id ? '✓' : null,
        badgeStyle: currentCollectionId == collection.id ? 'color: var(--ds-text-link);' : 'color: var(--ds-text-subtlest);',
        style: currentCollectionId == collection.id ? 'background-color: var(--ds-background-selected); color: var(--ds-text); font-weight: var(--ds-weight-medium);' : '',
        onClick: () => selectCollection(collection)
      }));

      items.push(...collectionItems);
    }

    // Add divider and collections management link
    items.push(
      { id: 'divider-1', type: 'divider' },
      {
        id: 'add-collection',
        type: 'regular',
        icon: Plus,
        title: t('collections.createCollection'),
        color: 'var(--ds-text-link)',
        onClick: () => {
          window.dispatchEvent(new CustomEvent('show-create-modal', {
            detail: {
              type: 'collection',
              workspaceId: workspaceId
            }
          }));
        }
      }
    );

    // Single assignment to state
    collectionDropdownItems = items;
  }

  function toggleWorkspaceToolsSection() {
    workspaceToolsExpanded = !workspaceToolsExpanded;
  }

  function toggleTestsSection() {
    testsExpanded = !testsExpanded;
  }

  function viewLabel(view) {
    return t(view.labelKey);
  }

  function viewTooltip(view) {
    return t(view.tooltipKey || view.labelKey);
  }

  function selectCollection(collection) {
    if (collection === null) {
      currentCollectionId = null;
      currentCollectionName = '';
    } else {
      currentCollectionId = collection.id;
      currentCollectionName = collection.name;
    }
    buildCollectionDropdownItems();

    // Re-scope the current view from the route path so compound paths
    // (board/configure, settings/general, …) and detail params survive the
    // switch. Views without a collection-scoped route fall back to the
    // collection's default view; "All items" drops the collection segment.
    navigate(collectionSwitchUrl($currentRoute, workspaceId, currentCollectionId, defaultCollectionView));
  }

  function getNavigationUrl(view) {
    if (workspaceOnlyViewIds.has(view) || !currentCollectionId) {
      return `/workspaces/${workspaceId}/${view}`;
    }
    return `/workspaces/${workspaceId}/collections/${currentCollectionId}/${view}`;
  }

  function getTestNavigationUrl(viewId) {
    switch (viewId) {
      case 'test-cases':
        return `/workspaces/${workspaceId}/tests`;
      case 'test-sets':
        return `/workspaces/${workspaceId}/tests/sets`;
      case 'test-templates':
        return `/workspaces/${workspaceId}/tests/templates`;
      case 'test-runs':
        return `/workspaces/${workspaceId}/tests/runs`;
      case 'test-reports':
        return `/workspaces/${workspaceId}/tests/reports`;
      default:
        return `/workspaces/${workspaceId}/tests`;
    }
  }

  function getActiveTestNavId(route) {
    const view = route?.view;
    const path = route?.path || '';

    for (const item of testNavigationItems) {
      if (item.activeViews.includes(view)) return item.id;
    }

    if (path.includes('/tests/sets')) return 'test-sets';
    if (path.includes('/tests/templates')) return 'test-templates';
    if (path.includes('/tests/runs')) return 'test-runs';
    if (path.includes('/tests/reports')) return 'test-reports';
    if (path.includes('/tests')) return 'test-cases';
    return null;
  }

  function isSettingsActive() {
    return SETTINGS_VIEWS.includes($currentRoute.view);
  }

  function isWorkspaceViewActive(view) {
    return view.activeViews?.includes($currentRoute.view)
      || $currentRoute.view === `workspace-${view.id}`;
  }
</script>

{#snippet resizeHandle()}
  <SidebarResizeHandle
    width={sidebarWidth}
    {minWidth}
    maxWidth={MAX_WIDTH}
    {defaultWidth}
    collapsed={isCollapsed}
    collapsedWidth={COLLAPSED_WIDTH}
    collapseThreshold={COLLAPSE_THRESHOLD}
    label={t('aria.resizeNavigation')}
    title={t('aria.sidebarResizeHint')}
    testId="workspace-sidebar-resize"
    onresize={(width) => uiStore.wsSidebarWidth = width}
    oncollapsechange={(collapsed) => uiStore.wsSidebarCollapsed = collapsed}
    ontoggle={() => uiStore.wsSidebarCollapsed = !isCollapsed}
  />
{/snippet}

{#snippet navLink(item)}
  {@const ItemIcon = item.icon}
  <Tooltip content={item.tooltip || item.label} placement="right">
    <a
      href={item.href}
      data-testid={item.testId}
      aria-current={item.isActive ? 'page' : undefined}
      class="ws-nav-item w-full text-left cursor-pointer px-3 py-2 rounded-lg text-sm flex items-center gap-2 workspace-nav-item no-underline"
      class:active={item.isActive}
    >
      <ItemIcon class="w-4 h-4" />
      {item.label}
    </a>
  </Tooltip>
{/snippet}

{#snippet collapsedNavIcon(item)}
  {@const ItemIcon = item.icon}
  <Tooltip content={item.label} placement="right">
    <a
      href={item.href}
      data-testid={item.testId}
      aria-current={item.isActive ? 'page' : undefined}
      class="ws-nav-item w-10 h-10 rounded flex items-center justify-center transition-colors no-underline"
      class:active={item.isActive}
      aria-label={item.label}
    >
      <ItemIcon size={20} />
    </a>
  </Tooltip>
{/snippet}

{#snippet sectionDivider()}
  <div class="w-8 border-t my-1" style="border-color: var(--ds-border);"></div>
{/snippet}

{#snippet regularSidebarHeader()}
  <!-- Keep the collection selector visible while navigation scrolls. -->
  <div class="px-4 pt-2 mb-6">
    <Tooltip content={t('collections.collection')} placement="right">
      <DropdownMenu
        bind:isOpen={collectionMenuOpen}
        triggerText={collectionDisplayName}
        triggerTestid="workspace-collection-select"
        items={collectionDropdownItems}
        maxWidth="max-w-full"
        matchTriggerWidth={true}
        showChevron={true}
        placement="bottom-start"
        triggerClass="w-full text-left rounded !px-3 !py-2.5 !text-sm transition-colors"
        triggerStyle="background-color: var(--ds-surface); border: 1px solid var(--ds-border); color: var(--ds-text);"
        triggerAlignment="between"
      />
    </Tooltip>
  </div>
{/snippet}

{#snippet sidebarResizeHandle()}
  {@render resizeHandle()}
{/snippet}

{#snippet drilldownSidebarHeader()}
  <div class="flex pb-1 {isPagesView ? 'px-1' : 'px-4'}">
    <BackButton
      href={`/workspaces/${workspaceId}`}
      label={t('workspaceSettings.backToWorkspace')}
      testid="workspace-back-link"
      class="w-full rounded-lg px-3 py-2 hover:bg-ds-background-neutral-hovered [&>svg]:shrink-0 {isPagesView ? 'gap-3' : ''}"
    />
  </div>
{/snippet}

{#snippet testLinks(collapsed)}
  {#each testNavigationItems as view (view.id)}
    {@const link = { href: getTestNavigationUrl(view.id), label: viewLabel(view), tooltip: viewTooltip(view), icon: view.icon, isActive: activeTestNavId === view.id, testId: `workspace-nav-${view.id}` }}
    {#if collapsed}
      {@render collapsedNavIcon(link)}
    {:else}
      {@render navLink(link)}
    {/if}
  {/each}
  <FragmentLinks point="testing.navigation" context={{workspaceId}} {collapsed} />
{/snippet}

{#snippet collapsedSidebarContent()}
  {#if isSettingsView}
    <!-- Collapsed admin rail: back arrow + a module icon per settings page. -->
    <div class="flex flex-col items-center space-y-1 mt-6">
      {@render collapsedNavIcon({ href: `/workspaces/${workspaceId}`, testId: 'workspace-back-link', label: t('workspaceSettings.backToWorkspace'), icon: ArrowLeft, isActive: false })}
      {@render sectionDivider()}
      {#each visibleSettingsItems as item (item.id)}
        {#if canAdmin && item.id==='danger'}
          <FragmentLinks point="workspace.settings.tab" context={{workspaceId}} collapsed />
        {/if}
        {@render collapsedNavIcon({ href: workspaceSettingsRoute(workspaceId, item.id), testId: `workspace-admin-nav-${item.id}`, label: t(item.labelKey), icon: item.icon, isActive: $currentRoute.view === item.view })}
      {/each}
    </div>
  {:else if inTests}
    <div class="flex flex-col items-center space-y-1" data-testid="workspace-tests-navigation">
      {@render collapsedNavIcon({ href: `/workspaces/${workspaceId}`, testId: 'workspace-back-link', label: t('workspaceSettings.backToWorkspace'), icon: ArrowLeft, isActive: false })}
      {@render sectionDivider()}
      {@render testLinks(true)}
    </div>
  {:else if workspace?.is_personal}
    <div class="flex flex-col items-center space-y-1 mt-6">
      {#each PERSONAL_NAV_ITEMS as item (item.route)}
        {@render collapsedNavIcon({ href: item.route, label: t(item.labelKey), icon: item.icon, isActive: $currentRoute.view === item.view })}
      {/each}
    </div>
  {:else}
    <div class="flex flex-col items-center space-y-1 mt-6">
      {@render collapsedNavIcon({ href: getNavigationUrl('overview'), label: t('workspaceSettings.views.overview'), icon: Home, testId: 'workspace-nav-overview', isActive: $currentRoute.view === 'workspace-overview' })}

      {#each visibleWorkspaceViews as view (view.id)}
        {@render collapsedNavIcon({ href: getNavigationUrl(view.id), label: viewLabel(view), icon: view.icon, isActive: $currentRoute.view === `workspace-${view.id}` })}
      {/each}

      {#if workspacePermissions.canView(workspaceId)}
        <FragmentLinks point="collection.view" context={{workspaceId,collectionId:currentCollectionId}} collapsed />
        <FragmentLinks point="workspace.navigation" context={{workspaceId}} collapsed />
      {/if}
      {#if showTests}
        {@render sectionDivider()}
        {@render testLinks(true)}
      {/if}

      {@render sectionDivider()}
      {#each filteredWorkspaceOnlyViews as view (view.id)}
        {@render collapsedNavIcon({ href: getNavigationUrl(view.id), label: viewLabel(view), icon: view.icon, testId: view.testId, isActive: isWorkspaceViewActive(view) })}
      {/each}

      {#if canAdmin}
        {@render collapsedNavIcon({ href: `/workspaces/${workspaceId}/settings/general`, label: t('workspaceSettings.title'), icon: Settings, testId: 'workspace-nav-settings', isActive: isSettingsActive() })}
      {/if}
    </div>
  {/if}
{/snippet}

{#snippet collapsedSidebarFooter()}
  <Tooltip content={t('collections.expandSidebar')} placement="right">
    <button
      type="button"
      onclick={() => uiStore.wsSidebarCollapsed = false}
      class="nav-link w-10 h-10 rounded flex items-center justify-center transition-colors"
    >
      <IconChevronRight size={20} />
    </button>
  </Tooltip>

  {@render resizeHandle()}
{/snippet}

{#if isCollapsed}
  <!-- Collapsed icon-only sidebar -->
  <ScrollableSidebar
    class="workspace-resizable-sidebar relative h-full flex-shrink-0 border-r items-center py-4 {sidebarBgClass}"
    style="width: {COLLAPSED_WIDTH}px; {sidebarBgStyle}"
    aria-label={t('aria.mainNavigation')}
    footer={collapsedSidebarFooter}
    reserveScrollbarSpace={false}
    scrollClass="w-full"
    scrollTestid="workspace-navigation-scroll"
  >
    {@render collapsedSidebarContent()}
  </ScrollableSidebar>
{:else if inTests}
  <ScrollableSidebar
    class="workspace-resizable-sidebar sidebar-mode-panel relative h-full flex-shrink-0 {sidebarBgClass} border-r py-4"
    style="width: {sidebarWidth}px; min-width: {minWidth}px; max-width: {MAX_WIDTH}px; {sidebarBgStyle}"
    data-testid="workspace-tests-sidebar"
    aria-label={t('commandPalette.commands.tests.label')}
    header={drilldownSidebarHeader}
    footer={sidebarResizeHandle}
    scrollTestid="workspace-tests-scroll"
  >
    <nav class="px-4 space-y-1" data-testid="workspace-tests-navigation">
      {@render testLinks(false)}
    </nav>
    {#if $currentRoute.view === 'test-cases' && testCaseNavigation?.folders}
      {@render testCaseNavigation.folders()}
    {/if}
  </ScrollableSidebar>
{:else if isSettingsView}
  <!-- Workspace admin navigation with a link back to the default view. -->
  <ScrollableSidebar
    class="workspace-resizable-sidebar sidebar-mode-panel relative h-full flex-shrink-0 {sidebarBgClass} border-r flex flex-col py-4"
    style="width: {sidebarWidth}px; min-width: {minWidth}px; max-width: {MAX_WIDTH}px; {sidebarBgStyle}"
    data-testid="workspace-admin-sidebar"
    aria-label={t('workspaceSettings.title')}
    header={drilldownSidebarHeader}
    footer={sidebarResizeHandle}
    scrollTestid="workspace-admin-navigation-scroll"
  >
    <WorkspaceAdminNav {workspaceId} />
  </ScrollableSidebar>
{:else if isPagesView || requirementsOnly}
  <!-- Pages drilldown uses the page tree beneath its back link. -->
  <ScrollableSidebar
    class="workspace-resizable-sidebar sidebar-mode-panel relative h-full flex-shrink-0 {sidebarBgClass} border-r flex flex-col py-4"
    style="width: {sidebarWidth}px; min-width: {minWidth}px; max-width: {MAX_WIDTH}px; {sidebarBgStyle}"
    data-testid="workspace-pages-sidebar"
    aria-label={t(requirementsOnly ? 'requirements.navTitle' : 'pages.treeHeading')}
    header={drilldownSidebarHeader}
    footer={sidebarResizeHandle}
    scrollContent={false}
    reserveScrollbarSpace={false}
  >
    <div class="flex h-full min-h-0">
      {#if !pending && (!requirementsOnly || viewSettingsStore.requirementsEnabled(workspaceId))}
        <PagesNavSidebar {workspaceId} {requirementsOnly} embedded />
      {/if}
    </div>
  </ScrollableSidebar>
{:else if workspace?.is_personal}
  <!-- Simplified Personal Workspace Sidebar -->
  <ScrollableSidebar
    class="workspace-resizable-sidebar sidebar-mode-panel relative h-full flex-shrink-0 {sidebarBgClass} border-r py-4"
    style="width: {sidebarWidth}px; min-width: {minWidth}px; max-width: {MAX_WIDTH}px; {sidebarBgStyle}"
    aria-label={t('aria.mainNavigation')}
    footer={sidebarResizeHandle}
    scrollTestid="workspace-navigation-scroll"
  >
    <nav class="px-4 pt-2 space-y-1 pb-2">
      {#each PERSONAL_NAV_ITEMS as item (item.route)}
        {@render navLink({ href: item.route, label: t(item.labelKey), icon: item.icon, isActive: $currentRoute.view === item.view })}
      {/each}
    </nav>
  </ScrollableSidebar>
{:else}
  <!-- Regular Workspace Navigation Sidebar -->
  <ScrollableSidebar
    class="workspace-resizable-sidebar sidebar-mode-panel relative h-full flex-shrink-0 {sidebarBgClass} border-r py-4"
    style="width: {sidebarWidth}px; min-width: {minWidth}px; max-width: {MAX_WIDTH}px; {sidebarBgStyle}"
    aria-label={t('aria.mainNavigation')}
    header={regularSidebarHeader}
    footer={sidebarResizeHandle}
    scrollTestid="workspace-navigation-scroll"
  >
    <nav class="px-4 space-y-1 pb-2">
      {@render navLink({ href: getNavigationUrl('overview'), label: t('workspaceSettings.views.overview'), tooltip: t('commandPalette.commands.workspaceOverview.description'), icon: Home, testId: 'workspace-nav-overview', isActive: $currentRoute.view === 'workspace-overview' })}

      {#each visibleWorkspaceViews as view (view.id)}
        {@render navLink({ href: getNavigationUrl(view.id), label: viewLabel(view), tooltip: viewTooltip(view), icon: view.icon, testId: view.testId, isActive: $currentRoute.view === `workspace-${view.id}` })}
      {/each}

      {#if currentCollectionId}
        <div class="mt-4 pt-4 border-t" style="border-color: var(--ds-border);">
          <div class="text-xs font-medium uppercase tracking-wide mb-2" style="color: var(--ds-text-subtle);">
            {t('collections.collection')}
          </div>
          {@render navLink({ href: `/collections/${currentCollectionId}?workspace=${workspaceId}`, label: t('collections.editCollection'), icon: Pencil, isActive: false })}
          {#if canConfigureCollectionNav}
            {@render navLink({ href: `/workspaces/${workspaceId}/collections/${currentCollectionId}/nav-config`, label: t('navConfig.configureTitle'), icon: Settings, testId: 'workspace-nav-config-collection', isActive: $currentRoute.view === 'workspace-nav-config' })}
          {/if}
        </div>
      {/if}

      {#if workspacePermissions.canView(workspaceId)}
        <FragmentLinks point="collection.view" context={{workspaceId,collectionId:currentCollectionId}} />
      {/if}
      {#if showTests}
        <div class="mt-4 pt-4 border-t space-y-1" style="border-color: var(--ds-border);">
          <button
            type="button"
            class="section-toggle w-full flex items-center justify-between text-xs font-medium uppercase tracking-wide transition-colors"
            aria-controls="workspace-tests-navigation"
            aria-expanded={testsExpanded}
            data-testid="workspace-tests-toggle"
            onclick={toggleTestsSection}
          >
            <span>{t('commandPalette.commands.tests.label')}</span>
            <ChevronDown class={`w-4 h-4 transition-transform ${testsExpanded ? 'rotate-180' : ''}`} />
          </button>

          {#if testsExpanded}
            <div id="workspace-tests-navigation" class="space-y-1" data-testid="workspace-tests-navigation">
              {@render testLinks(false)}
            </div>
          {/if}
        </div>
      {/if}

      <div class="mt-4 pt-4 border-t" style="border-color: var(--ds-border);">
        <div class="flex items-center justify-between gap-1">
          <button
            type="button"
            class="section-toggle flex-1 min-w-0 flex items-center justify-between text-xs font-medium uppercase tracking-wide mb-2 transition-colors"
            onclick={toggleWorkspaceToolsSection}
          >
            <span>{t('actions.config.tools')}</span>
            <ChevronDown class={`w-4 h-4 transition-transform ${workspaceToolsExpanded ? 'rotate-180' : ''}`} />
          </button>
          {#if canConfigureWorkspaceNav && !currentCollectionId}
            <Tooltip content={t('navConfig.configureTitle')} placement="right">
              <a
                href={`/workspaces/${workspaceId}/nav-config`}
                data-testid="workspace-nav-config-button"
                class="shrink-0 inline-flex items-center justify-center w-6 h-6 mb-2 rounded transition-colors hover:bg-[var(--ds-background-neutral)]"
                style="color: var(--ds-text-subtle);"
                aria-label={t('navConfig.configureTitle')}
              >
                <Settings size={14} />
              </a>
            </Tooltip>
          {/if}
        </div>

        {#if workspaceToolsExpanded}
          <div class="space-y-1" data-testid="workspace-tools-navigation">
            {#if workspacePermissions.canView(workspaceId)}
              <FragmentLinks point="workspace.navigation" context={{workspaceId}} />
            {/if}
            {#each filteredWorkspaceOnlyViews as view (view.id)}
              {@render navLink({ href: getNavigationUrl(view.id), label: viewLabel(view), tooltip: viewTooltip(view), icon: view.icon, testId: view.testId, isActive: isWorkspaceViewActive(view) })}
            {/each}

            {#if canAdmin}
              {@render navLink({ href: `/workspaces/${workspaceId}/look-and-feel`, label: t('lookAndFeel.title'), tooltip: t('lookAndFeel.subtitle'), icon: Palette, testId: 'workspace-nav-look-and-feel', isActive: $currentRoute.view === 'workspace-look-and-feel' })}
              {@render navLink({ href: `/workspaces/${workspaceId}/settings/general`, label: t('workspaceSettings.title'), tooltip: t('workspaceSettings.subtitle', { name: workspace?.name || t('common.workspace') }), icon: Settings, testId: 'workspace-nav-settings', isActive: isSettingsActive() })}
            {/if}
          </div>
        {/if}
      </div>
    </nav>
  </ScrollableSidebar>
{/if}

<style>
  :global(.sidebar-mode-panel) {
    animation: sidebar-mode-enter 180ms var(--ease-smooth, ease) both;
  }

  @keyframes sidebar-mode-enter {
    from {
      opacity: 0;
      transform: translateX(10px);
    }

    to {
      opacity: 1;
      transform: translateX(0);
    }
  }

  /* Keep the shared handle's outer half clickable. */
  :global(.workspace-resizable-sidebar.scrollable-sidebar) {
    overflow: visible;
  }

  /* Enhanced navigation item transitions */
  :global(.workspace-nav-item) {
    transition:
      background-color var(--duration-normal, 200ms) var(--ease-smooth, ease),
      color var(--duration-fast, 100ms) var(--ease-smooth, ease),
      transform var(--duration-fast, 100ms) var(--ease-smooth, cubic-bezier(0.16, 1, 0.3, 1));
  }

  :global(.workspace-nav-item:hover) {
    transform: translateX(4px);
  }

  :global(.workspace-nav-item:active) {
    transform: translateX(2px) scale(0.98);
  }

  /* Reduced motion support */
  @media (prefers-reduced-motion: reduce) {
    :global(.workspace-nav-item:hover),
    :global(.workspace-nav-item:active) {
      transform: none;
    }

    :global(.sidebar-mode-panel) {
      animation: none;
    }
  }

  .nav-link {
    color: var(--ds-text-subtle);
  }

  .nav-link:hover {
    background: var(--ds-background-neutral-hovered);
    color: var(--ds-text);
  }

  .section-toggle {
    color: var(--ds-text-subtle);
  }

  .section-toggle:hover {
    color: var(--ds-text);
  }

  .ws-nav-item {
    color: var(--ds-text-subtle);
  }

  .ws-nav-item:hover:not(.active) {
    background: var(--ds-background-neutral-hovered);
    color: var(--ds-text);
  }

  .ws-nav-item.active {
    /* Brand-tinted selected state, matching the main navigation rail
       (.nav-button-selected) so a custom button/brand color applies here too. */
    background: color-mix(in srgb, var(--ds-interactive) 12%, transparent);
    color: var(--ds-text);
    font-weight: var(--ds-weight-medium);
  }
</style>
