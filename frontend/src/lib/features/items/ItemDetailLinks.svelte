<script>
  import Link2 from '@lucide/svelte/icons/link-2';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import Plus from '@lucide/svelte/icons/plus';
  import GripVertical from '@lucide/svelte/icons/grip-vertical';
  import FileText from '@lucide/svelte/icons/file-text';
  import ClipboardList from '@lucide/svelte/icons/clipboard-list';
  import ItemTypeIcon from '../../components/ItemTypeIcon.svelte';
  import Button from '../../components/Button.svelte';
  import LinkComponent from '../../components/Link.svelte';
  import { onDestroy } from 'svelte';
  import { draggable, dropTargetForElements } from '@atlaskit/pragmatic-drag-and-drop/element/adapter';
  import { attachClosestEdge, extractClosestEdge } from '@atlaskit/pragmatic-drag-and-drop-hitbox/closest-edge';
  import DropIndicator from '../../layout/DropIndicator.svelte';
  import { items } from '../../api/items.js';
  import { t } from '../../stores/i18n.svelte.js';
  import ItemKey from '../../components/ItemKey.svelte';
  import StatusBadge from '../../components/StatusBadge.svelte';
  import Lozenge from '../../components/Lozenge.svelte';
  import { buildRequirementKeyByPageId, pageHref } from '../requirements/requirementKeyMap.js';
  import { useRequirementTypes } from '../requirements/useRequirementTypes.svelte.js';
  import { requirementTypeLabel } from '../requirements/requirementTypes.js';
  import { viewSettingsStore } from '../../stores/viewSettings.svelte.js';
  import { linkTypeDisplayValue } from '../../utils/systemLabels.js';
  import ItemStatusPicker from '../../pickers/ItemStatusPicker.svelte';
  import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
  import { errorToast } from '../../stores/toasts.svelte.js';

  let {
    item,
    workspace,
    workspaceId,
    itemId,
    itemLinks = [],
    linkTypes = [],
    loadingLinks = false,
    availableSubIssueTypes = [],
    childItems = [],
    loadingChildItems = false,
    itemTypes = [],
    isModal = false,
    isLowestLevel = false,
    onviewtestcase = undefined,
    onnavigate = undefined,
    oncreatesubissue = undefined,
    onremovelink = undefined,
    onshowlinkmodal = undefined,
    onreorderchildren = undefined,
    onstatuschanged = undefined,
  } = $props();

  const TEST_LINK_TYPE_ID = 1;

  let currentItemId = $derived(parseInt(itemId));
  const canAddLink = $derived(workspacePermissions.canEdit(item?.workspace_id ?? workspaceId));

  function canRemoveLink(link) {
    if (link.source_type !== 'item') return link.can_edit_source === true;
    if (link.source_id === currentItemId) return canAddLink;
    return workspacePermissions.canEdit(link.source_workspace_id);
  }

  let workItemLinks = $derived(
    itemLinks.filter((l) => l.source_type !== 'page' && l.target_type !== 'page')
  );
  let pageLinks = $derived(
    itemLinks.filter((l) => l.source_type === 'page' || l.target_type === 'page')
  );
  // ID of the seeded "Page" link type, looked up by name so we don't pin a
  // numeric id that varies between fresh installs and retroactive migration.
  let pageLinkTypeId = $derived(
    linkTypes.find((lt) => lt?.name === 'Page')?.id ?? null
  );
  let requirementLinkTypeId = $derived(
    linkTypes.find((lt) => lt?.builtin_key === 'implements')?.id ?? pageLinkTypeId
  );
  let requirementKeyByPageId = $state(new Map());
  const catalog = useRequirementTypes(() => requirementKeyByPageId.size ? workspaceId : null);
  let pageLinkGroups = $derived([
    {
      id: 'requirements',
      title: t('requirements.navTitle'),
      icon: ClipboardList,
      linkTypeId: requirementLinkTypeId,
      links: pageLinks.filter((link) => requirementKeyByPageId.has(link.source_type === 'page' ? link.source_id : link.target_id)),
    },
    {
      id: 'pages',
      title: t('items.linkedPages'),
      icon: FileText,
      linkTypeId: pageLinkTypeId,
      links: pageLinks.filter((link) => !requirementKeyByPageId.has(link.source_type === 'page' ? link.source_id : link.target_id)),
    },
  ].filter((group) => group.links.length > 0));

  $effect(() => {
    requirementKeyByPageId = new Map();
    if (!workspaceId || !pageLinks.length) return;
    void viewSettingsStore.load(workspaceId);
    if (!viewSettingsStore.requirementsEnabled(workspaceId)) return;
    let cancelled = false;
    void buildRequirementKeyByPageId(workspaceId).then((keys) => {
      if (!cancelled) requirementKeyByPageId = keys;
    });
    return () => { cancelled = true; };
  });

  function getLinkLabel(link) {
    const isCurrentSource = link.source_type === 'item' && currentItemId === link.source_id;
    if (link.link_type_id === TEST_LINK_TYPE_ID && isCurrentSource && link.source_type === 'item' && link.target_type === 'test_case') {
      return linkTypeDisplayValue(link, linkTypes, 'reverse_label');
    }
    return linkTypeDisplayValue(link, linkTypes, isCurrentSource ? 'forward_label' : 'reverse_label');
  }

  function handleLinkClick(event, linkedItemType, linkedItemId, linkedItemWorkspaceId, linkedItemHref) {
    if (linkedItemType === 'test_case') {
      event.preventDefault();
      onviewtestcase?.({ testCaseId: linkedItemId, workspaceId: linkedItemWorkspaceId });
      return;
    }

    if (isModal) {
      event.preventDefault();
      const targetWorkspaceId = linkedItemWorkspaceId || workspaceId;
      const destination = linkedItemHref || `/workspaces/${targetWorkspaceId}/items/${linkedItemId}`;
      onnavigate?.(destination);
    }
  }

  function startCreateSubIssue() {
    oncreatesubissue?.();
  }

  function removeLink(linkId) {
    onremovelink?.({ linkId });
  }

  function handleShowLinkModal(preselectLinkTypeId = null) {
    onshowlinkmodal?.({ preselectLinkTypeId });
  }

  // Rows with a status transition in flight; their picker stays locked until
  // the refreshed list arrives.
  let pendingStatusItemIds = $state(new Set());

  async function changeStatus(rowItemId, statusId, kind, fields = null) {
    if (pendingStatusItemIds.has(rowItemId)) return;
    pendingStatusItemIds = new Set(pendingStatusItemIds).add(rowItemId);
    try {
      await items.transition(rowItemId, statusId, fields);
      await onstatuschanged?.({ itemId: rowItemId, kind });
    } catch (error) {
      // A screen modal owns its errors so it can render screen_required fields
      // inline; direct moves surface a toast.
      if (fields) throw error;
      errorToast(t('dialogs.alerts.failedToUpdate', { error: `status: ${error.message || error}` }));
    } finally {
      const next = new Set(pendingStatusItemIds);
      next.delete(rowItemId);
      pendingStatusItemIds = next;
    }
  }

  // Drag and drop state for child items
  let dragState = $state(new Map());
  let setupElements = new Map();
  let pendingDrops = new Set();
  let setupTimeout;
  const childRowGap = 8; // space-y-2 = 8px

  $effect(() => {
    if (isLowestLevel && childItems.length > 0 && typeof document !== 'undefined') {
      if (setupTimeout) clearTimeout(setupTimeout);
      setupTimeout = setTimeout(() => {
        setupDragAndDrop();
      }, 100);
    }
  });

  function setupDragAndDrop() {
    if (setupTimeout) clearTimeout(setupTimeout);

    // Clean up existing registrations
    setupElements.forEach((cleanup) => {
      if (typeof cleanup === 'function') cleanup();
    });
    setupElements.clear();
    dragState = new Map();

    const itemCards = /** @type {NodeListOf<HTMLElement>} */ (document.querySelectorAll('[data-child-item-card]'));

    itemCards.forEach(element => {
      const childItemId = parseInt(element.dataset.itemId);
      const elementId = `child-${childItemId}`;

      const childItem = childItems.find(i => i.id === childItemId);
      if (!childItem) return;

      dragState.set(childItemId, { isDragging: false, closestEdge: null });

      const draggableCleanup = draggable({
        element,
        canDrag: () => workspacePermissions.canEdit(childItem.workspace_id ?? workspaceId),
        getInitialData: () => ({
          item: childItem,
          type: 'child-item'
        }),
        onDragStart: () => {
          element.style.opacity = '0.5';
          document.body.classList.add('is-dragging');
          const newMap = new Map(dragState);
          newMap.set(childItemId, { ...(dragState.get(childItemId) || {}), isDragging: true });
          dragState = newMap;
        },
        onDrop: () => {
          element.style.opacity = '';
          document.body.classList.remove('is-dragging');
          const newMap = new Map();
          dragState.forEach((state, id) => {
            newMap.set(id, { isDragging: false, closestEdge: null });
          });
          dragState = newMap;
        }
      });

      const dropTargetCleanup = dropTargetForElements({
        element,
        canDrop: ({ source }) => {
          return (/** @type {any} */ (source.data)).type === 'child-item' && (/** @type {any} */ (source.data)).item.id !== childItemId;
        },
        getData: ({ input, element }) => {
          return attachClosestEdge({}, {
            input,
            element,
            allowedEdges: ['top', 'bottom']
          });
        },
        onDragEnter: ({ self, source }) => {
          if ((/** @type {any} */ (source.data)).type === 'child-item' && (/** @type {any} */ (source.data)).item.id !== childItemId) {
            const closestEdge = extractClosestEdge(self.data);
            const newMap = new Map(dragState);
            newMap.set(childItemId, { ...(dragState.get(childItemId) || {}), closestEdge });
            dragState = newMap;
          }
        },
        onDragLeave: () => {
          const newMap = new Map(dragState);
          newMap.set(childItemId, { ...(dragState.get(childItemId) || {}), closestEdge: null });
          dragState = newMap;
        },
        onDrop: ({ self, source }) => {
          const closestEdge = extractClosestEdge(self.data);
          if ((/** @type {any} */ (source.data)).type === 'child-item' && closestEdge) {
            handleEdgeBasedDrop((/** @type {any} */ (source.data)).item, childItem, closestEdge);
          }
        }
      });

      setupElements.set(elementId, () => {
        draggableCleanup();
        dropTargetCleanup();
      });
    });
  }

  async function handleEdgeBasedDrop(draggedItem, targetItem, closestEdge) {
    if (!workspacePermissions.canEdit(draggedItem.workspace_id ?? workspaceId)) return;
    const dropId = `${draggedItem.id}-edge-${targetItem.id}-${closestEdge}`;

    try {
      if (pendingDrops.has(dropId)) return;
      pendingDrops.add(dropId);

      const targetIndex = childItems.findIndex(i => i.id === targetItem.id);
      const draggedIndex = childItems.findIndex(i => i.id === draggedItem.id);

      const otherItems = childItems.filter(i => i.id !== draggedItem.id);
      const adjustedTargetIndex = otherItems.findIndex(i => i.id === targetItem.id);

      const isDroppingSamePosition = (
        (closestEdge === 'top' && draggedIndex === targetIndex - 1) ||
        (closestEdge === 'bottom' && draggedIndex === targetIndex + 1)
      );

      if (isDroppingSamePosition) return;

      let prevItemId = null;
      let nextItemId = null;

      if (closestEdge === 'top') {
        if (adjustedTargetIndex > 0) {
          const prevItem = otherItems[adjustedTargetIndex - 1];
          if (prevItem) prevItemId = prevItem.id;
        }
        if (targetItem) nextItemId = targetItem.id;
      } else if (closestEdge === 'bottom') {
        if (targetItem) prevItemId = targetItem.id;
        if (adjustedTargetIndex < otherItems.length - 1) {
          const nextItem = otherItems[adjustedTargetIndex + 1];
          if (nextItem) nextItemId = nextItem.id;
        }
      }

      await items.updateFracIndex(draggedItem.id, {
        previous_item_id: prevItemId,
        next_item_id: nextItemId
      });

      onreorderchildren?.();
    } catch (error) {
      console.error('Failed to reorder child item:', error);
      onreorderchildren?.();
    } finally {
      setTimeout(() => pendingDrops.delete(dropId), 500);
    }
  }

  onDestroy(() => {
    if (setupTimeout) clearTimeout(setupTimeout);
    setupElements.forEach((cleanup) => {
      if (typeof cleanup === 'function') cleanup();
    });
    setupElements.clear();
  });
</script>

<!-- Linked and child items can live in another workspace, so the edit
     permission and status options follow the row's own workspace. -->
{#snippet statusControl(rowItemId, rowWorkspaceId, statusId, statusName, statusBuiltinKey, statusColor, kind)}
  {#if statusId && rowWorkspaceId}
    <span data-testid="{kind}-status">
      <ItemStatusPicker
        itemId={rowItemId}
        workspaceId={rowWorkspaceId}
        {statusId}
        {statusName}
        {statusBuiltinKey}
        {statusColor}
        canEdit={workspacePermissions.canEdit(rowWorkspaceId) && !pendingStatusItemIds.has(rowItemId)}
        onselect={(nextStatusId, fields) => changeStatus(rowItemId, nextStatusId, kind, fields)}
      />
    </span>
  {/if}
{/snippet}

<!-- Links Section (work items, test cases, assets) -->
{#if workItemLinks.length > 0}
  <div class="mt-6">
    <div class="pt-2">
      <!-- Header with icon, label, and add button -->
      <div class="flex items-center justify-between mb-4">
        <div class="flex items-center gap-2">
          <Link2 class="w-4 h-4" style="color: var(--ds-text-subtle);" />
          <h3 class="ds-text-metadata font-medium uppercase tracking-wider" style="color: var(--ds-text-subtle);">{t('items.linkedItems')}</h3>
        </div>
        {#if canAddLink}
        <button
          type="button"
          data-testid="add-link-button"
          class="add-link-btn inline-flex items-center gap-1 px-2 py-1 text-xs rounded transition-colors cursor-pointer"
          onclick={() => handleShowLinkModal()}
        >
          <Plus class="w-3 h-3" />
          {t('common.add')}
        </button>
        {/if}
      </div>

      {#if loadingLinks}
        <div class="text-center py-4">
          <div class="text-sm text-ds-text-subtle">{t('items.loadingLinks')}</div>
        </div>
      {:else}
      <div class="@container space-y-2">
        {#each workItemLinks as link}
          {@const isCurrentSource = link.source_type === 'item' && link.source_id === currentItemId}
          {@const linkedItemType = isCurrentSource ? link.target_type : link.source_type}
          {@const linkedItemId = isCurrentSource ? link.target_id : link.source_id}
          {@const linkedItemWorkspaceId = isCurrentSource ? link.target_workspace_id : link.source_workspace_id}
          {@const linkedItemNumber = isCurrentSource ? link.target_item_number : link.source_item_number}
          {@const linkedItemKeyPrefix = linkedItemType === 'test_case'
            ? 'TC'
            : (isCurrentSource
              ? (link.target_workspace_key || workspace?.key || 'WORK')
              : (link.source_workspace_key || workspace?.key || 'WORK'))}
          {@const linkedItemKey = `${linkedItemKeyPrefix}-${linkedItemNumber ?? linkedItemId}`}
          {@const linkedItemTitle = isCurrentSource ? link.target_title : link.source_title}
          {@const linkedItemHref = linkedItemType === 'test_case'
            ? '#view-test-case'
            : `/workspaces/${linkedItemWorkspaceId || workspaceId}/items/${linkedItemId}`}
          {@const isLinkedTestCase = linkedItemType === 'test_case'}
          {@const linkedItemTypeIcon = isCurrentSource ? link.target_item_type_icon : link.source_item_type_icon}
          {@const linkedItemTypeColor = isCurrentSource ? link.target_item_type_color : link.source_item_type_color}
          {@const linkedItemStatusName = isCurrentSource ? link.target_status_name : link.source_status_name}
          {@const linkedItemStatusColor = isCurrentSource ? link.target_status_color : link.source_status_color}
          {@const linkedItemStatusId = isCurrentSource ? link.target_status_id : link.source_status_id}
          {@const linkTypeName = linkTypeDisplayValue(link, linkTypes)}
          {@const linkTypeLabel = getLinkLabel(link)}
          {@const linkTypeColor = link.link_type_color || 'var(--ds-text-subtle)'}
          <!-- Item row with card styling and hover-reveal delete -->
          <div
            class="group flex items-center justify-between gap-x-3 gap-y-2 px-4 py-3 rounded-lg border transition-colors @max-md:flex-wrap"
            style="background-color: var(--ds-surface-raised); border-color: var(--ds-border);"
            data-testid="linked-item-row"
            data-link-id={link.id}
          >
            <div class="flex items-center gap-3 flex-1 min-w-0 @max-md:basis-full">
              <!-- Item type icon -->
              <ItemTypeIcon
                icon={linkedItemTypeIcon}
                color={linkedItemTypeColor || '#6b7280'}
              />
              <!-- Item key -->
              <LinkComponent
                href={linkedItemHref}
                class="text-xs font-mono flex-shrink-0 whitespace-nowrap transition-colors cursor-pointer"
                style="color: var(--ds-text-subtle);"
                onClick={(event) => handleLinkClick(event, linkedItemType, linkedItemId, linkedItemWorkspaceId, linkedItemHref)}
              >
                {linkedItemKey}
              </LinkComponent>
              <!-- Item title -->
              <LinkComponent
                href={linkedItemHref}
                data-testid="linked-item-title"
                class="text-sm hover:text-ds-text-link cursor-pointer truncate"
                onClick={(event) => handleLinkClick(event, linkedItemType, linkedItemId, linkedItemWorkspaceId, linkedItemHref)}
                style="color: var(--ds-text);"
              >
                {linkedItemTitle}
              </LinkComponent>
              {#if link.custom_field_name}
                <span class="text-xs flex-shrink-0 px-1.5 py-0.5 rounded" style="color: var(--ds-text-subtle); background: var(--ds-background-neutral);">
                  via {link.custom_field_name}
                </span>
              {/if}
            </div>
            <!-- Right side: link type + status badge + delete button -->
            <div class="flex items-center gap-2 flex-shrink-0 max-w-full">
              {#if linkTypeLabel}
                <span
                  data-testid="linked-item-link-type"
                  class="text-xs min-w-0 truncate px-2 py-0.5 rounded-full border"
                  style="color: {linkTypeColor}; background-color: color-mix(in srgb, {linkTypeColor} 8%, transparent); border-color: color-mix(in srgb, {linkTypeColor} 20%, transparent);"
                  title={linkTypeName || linkTypeLabel}
                >
                  {linkTypeLabel}
                </span>
              {/if}
              {#if linkedItemType === 'item'}
                {@render statusControl(linkedItemId, linkedItemWorkspaceId, linkedItemStatusId, linkedItemStatusName, '', linkedItemStatusColor, 'linked-item')}
              {:else if linkedItemStatusName}
                <StatusBadge
                  status={{ label: linkedItemStatusName, categoryColor: linkedItemStatusColor }}
                  uppercase={false}
                  showDot={false}
                />
              {/if}
              {#if canRemoveLink(link)}
              <button
                data-testid="linked-item-delete"
                class="delete-button p-1 rounded hidden group-hover:flex cursor-pointer"
                onclick={() => removeLink(link.id)}
                title={t('items.removeLink')}
              >
                <Trash2 class="w-4 h-4" />
              </button>
              {/if}
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</div>
{/if}

{#each pageLinkGroups as group (group.id)}
  {@const GroupIcon = group.icon}
  <section class="mt-6" aria-label={group.title} data-testid={`linked-${group.id}-section`}>
    <div class="pt-2">
      <div class="flex items-center justify-between mb-4">
        <div class="flex items-center gap-2">
          <GroupIcon class="w-4 h-4" style="color: var(--ds-text-subtle);" />
          <h3 class="ds-text-metadata font-semibold uppercase tracking-wider" style="color: var(--ds-text-subtle);">{group.title}</h3>
        </div>
        {#if canAddLink && group.linkTypeId != null}
          <button
            type="button"
            data-testid={group.id === 'requirements' ? 'add-requirement-link-button' : 'add-page-link-button'}
            class="add-link-btn inline-flex items-center gap-1 px-2 py-1 text-xs font-medium rounded transition-colors cursor-pointer"
            onclick={() => handleShowLinkModal(group.linkTypeId)}
          >
            <Plus class="w-3 h-3" />
            {t('common.add')}
          </button>
        {/if}
      </div>

      <div class="@container space-y-2">
        {#each group.links as link (link.id)}
          {@const isCurrentSource = link.source_id === currentItemId && link.source_type === 'item'}
          {@const linkedPageId = isCurrentSource ? link.target_id : link.source_id}
          {@const linkedPageWorkspaceId = isCurrentSource ? link.target_workspace_id : link.source_workspace_id}
          {@const linkedPageTitle = isCurrentSource ? link.target_title : link.source_title}
          {@const linkedPageReqMeta = requirementKeyByPageId.get(linkedPageId)}
          {@const linkedPageHref = pageHref(linkedPageWorkspaceId || workspaceId, linkedPageId, linkedPageReqMeta)}
          {@const pageLinkTypeLabel = getLinkLabel(link)}
          {@const pageLinkTypeColor = link.link_type_color || 'var(--ds-text-subtle)'}
          <div
            class="group flex items-center justify-between gap-x-3 gap-y-2 px-4 py-3 rounded-lg border transition-colors @max-md:flex-wrap"
            style="background-color: var(--ds-surface-raised); border-color: var(--ds-border);"
            data-testid="linked-page-row"
            data-link-id={link.id}
            data-page-id={linkedPageId}
          >
            <div class="flex items-center gap-3 flex-1 min-w-0 @max-md:basis-full">
              <div
                class="w-6 h-6 rounded-full flex items-center justify-center flex-shrink-0"
                style="background-color: var(--ds-background-neutral); color: var(--ds-text-subtle);"
              >
                <GroupIcon class="w-3.5 h-3.5" />
              </div>
              <div class="flex flex-col gap-1 min-w-0">
                <div class="flex items-center gap-2 min-w-0">
                  {#if linkedPageReqMeta?.key}
                    <Lozenge color="blue">{linkedPageReqMeta.key}</Lozenge>
                  {/if}
                  <LinkComponent
                    href={linkedPageHref}
                    class="text-sm hover:text-ds-text-link cursor-pointer truncate"
                    onClick={(event) => handleLinkClick(event, 'page', linkedPageId, linkedPageWorkspaceId, linkedPageHref)}
                    style="color: var(--ds-text);"
                  >
                    {linkedPageTitle}
                  </LinkComponent>
                </div>
                {#if linkedPageReqMeta?.requirement_type}
                  <span class="text-xs text-ds-text-subtle" data-testid="linked-requirement-type">
                    {requirementTypeLabel(t, linkedPageReqMeta.requirement_type, catalog.types)}
                  </span>
                {/if}
              </div>
            </div>
            <div class="flex items-center gap-2 flex-shrink-0 max-w-full">
              {#if pageLinkTypeLabel}
                <span
                  data-testid="linked-page-link-type"
                  class="text-xs min-w-0 truncate px-2 py-0.5 rounded-full border"
                  style="color: {pageLinkTypeColor}; background-color: color-mix(in srgb, {pageLinkTypeColor} 8%, transparent); border-color: color-mix(in srgb, {pageLinkTypeColor} 20%, transparent);"
                  title={linkTypeDisplayValue(link, linkTypes) || pageLinkTypeLabel}
                >
                  {pageLinkTypeLabel}
                </span>
              {/if}
              {#if canRemoveLink(link)}
              <button
                data-testid="linked-page-delete"
                class="delete-button p-1 rounded hidden group-hover:flex cursor-pointer"
                onclick={() => removeLink(link.id)}
                title={t('items.removeLink')}
              >
                <Trash2 class="w-4 h-4" />
              </button>
              {/if}
            </div>
          </div>
        {/each}
      </div>
    </div>
  </section>
{/each}

<!-- Child Work Items Section -->
{#if childItems.length > 0}
  <div class="mt-4">
    <div class="pt-2">
      <div class="flex items-center gap-2 mb-4">
        <FileText class="w-4 h-4" style="color: var(--ds-text-subtle);" />
        <h3 class="ds-text-metadata font-medium uppercase tracking-wider" style="color: var(--ds-text-subtle);">{t('items.childWorkItems')}</h3>
      </div>

      {#if loadingChildItems}
        <div class="text-center py-4">
          <div class="text-sm" style="color: var(--ds-text-subtle);">{t('items.loadingChildItems')}</div>
        </div>
      {:else}
        <div class="@container space-y-2">
          {#each childItems as childItem}
            {@const childItemType = itemTypes.find(type => type.id === childItem.item_type_id)}
            <div
              data-testid={`item-child-card-${childItem.id}`}
              class="group flex items-center justify-between gap-x-3 gap-y-2 px-4 py-3 rounded-lg border transition-colors relative @max-md:flex-wrap"
              style="background-color: var(--ds-surface-raised); border-color: var(--ds-border);"
              data-child-item-card
              data-item-id={childItem.id}
            >
              {#if isLowestLevel && dragState.get(childItem.id)?.closestEdge}
                <DropIndicator edge={dragState.get(childItem.id)?.closestEdge} gap={childRowGap} />
              {/if}
              <div class="flex items-center gap-3 flex-1 min-w-0 @max-md:basis-full">
                {#if isLowestLevel && workspacePermissions.canEdit(childItem.workspace_id ?? workspaceId)}
                  <div class="cursor-grab active:cursor-grabbing flex-shrink-0" style="color: var(--ds-text-subtle);">
                    <GripVertical class="w-4 h-4" />
                  </div>
                {/if}
                <!-- Item type icon -->
                {#if childItemType}
                  <ItemTypeIcon itemType={childItemType} />
                {:else}
                  <ItemTypeIcon />
                {/if}
                <!-- Item key -->
                <ItemKey item={childItem} {workspace}
                  href={`/workspaces/${childItem.workspace_id || workspaceId}/items/${childItem.id}`} />
                <!-- Item title -->
                <LinkComponent
                  href={`/workspaces/${childItem.workspace_id || workspaceId}/items/${childItem.id}`}
                  class="text-sm hover:text-ds-text-link cursor-pointer truncate"
                  style="color: var(--ds-text);"
                >
                  {childItem.title}
                </LinkComponent>
              </div>
              <!-- Right side: status picker -->
              <div class="flex items-center gap-2 flex-shrink-0">
                {@render statusControl(childItem.id, childItem.workspace_id || workspaceId, childItem.status_id, childItem.status_name, childItem.status_builtin_key, childItem.status_color, 'child-item')}
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .delete-button {
    animation: fadeIn 150ms ease-out;
    color: var(--ds-text-subtle);
  }

  .delete-button:hover {
    color: var(--ds-text-danger);
  }

  .add-link-btn {
    color: var(--ds-text-subtle);
  }

  .add-link-btn:hover {
    background-color: var(--ds-background-neutral-hovered);
    color: var(--ds-text);
  }

  @keyframes fadeIn {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }
</style>
