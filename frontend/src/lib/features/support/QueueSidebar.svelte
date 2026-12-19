<script>
  import { dropTargetForElements } from '@atlaskit/pragmatic-drag-and-drop/element/adapter';
  import ArrowDown from '@lucide/svelte/icons/arrow-down';
  import ArrowUp from '@lucide/svelte/icons/arrow-up';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import EyeOff from '@lucide/svelte/icons/eye-off';
  import FolderInput from '@lucide/svelte/icons/folder-input';
  import FolderPlus from '@lucide/svelte/icons/folder-plus';
  import Lock from '@lucide/svelte/icons/lock';
  import MoreHorizontal from '@lucide/svelte/icons/more-horizontal';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Plus from '@lucide/svelte/icons/plus';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import Star from '@lucide/svelte/icons/star';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import Badge from '../../components/Badge.svelte';
  import Button from '../../components/Button.svelte';
  import DragHandleDots from '../../components/DragHandleDots.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import DropIndicator from '../../layout/DropIndicator.svelte';
  import DropdownMenu from '../../layout/DropdownMenu.svelte';
  import { appendFragmentMenu } from '../../services/fragments.js';
  import { registerReorderable } from '../../composables/reorderableDrag.js';
  import { t } from '../../stores/i18n.svelte.js';
  import { SURFACE_CONTEXT_VARS } from '../../stores/workspaceGradient.svelte.js';
  import {
    BUILTIN_SECTION,
    UNGROUPED_SECTION,
    buildSections,
    canPlace,
    favoriteKey,
    groupSectionKey,
    moveGroup,
    moveQueue,
    moveQueueToGroup,
    queueRef,
    shiftGroup,
    shiftQueue,
  } from './queueLayout.js';

  // The support queue panel: favorites, then the ungrouped built-in presets,
  // the groups, and the ungrouped custom queues. Managers rearrange it by
  // drag and drop or through each row's menu; every change is reported as a
  // whole new arrangement through onlayoutchange.
  let {
    workspaceId = null,
    groups = [],
    queues = [],
    hiddenBuiltins = [],
    activeRef = '',
    canManage = false,
    favorites = [],
    collapsed = [],
    onselect = () => {},
    ontogglefavorite = () => {},
    ontogglecollapsed = () => {},
    onlayoutchange = () => {},
    oncreatequeue = () => {},
    oncreategroup = () => {},
    oneditqueue = () => {},
    ondeletequeue = () => {},
    onhidebuiltin = () => {},
    onrestorebuiltin = () => {},
    oneditgroup = () => {},
    ondeletegroup = () => {},
  } = $props();

  const QUEUE_DRAG = 'support-queue';
  const GROUP_DRAG = 'support-queue-group';

  let filter = $state('');
  let dropHint = $state({ key: null, edge: null });

  let sections = $derived(buildSections(groups, queues));
  let needle = $derived(filter.trim().toLocaleLowerCase());
  let dragEnabled = $derived(canManage && !needle);
  let favoriteEntries = $derived(
    favorites
      .map((key) => queues.find((entry) => favoriteKey(entry) === key))
      .filter((entry) => entry && matches(entry))
  );
  let hasGroupedBuiltins = $derived(queues.some((entry) => entry.builtin && entry.group_id != null));
  let hasGroupedCustom = $derived(queues.some((entry) => !entry.builtin && entry.group_id != null));

  function matches(entry) {
    return !needle || entry.name.toLocaleLowerCase().includes(needle);
  }

  function visibleQueues(section) {
    return section.queues.filter(matches);
  }

  function isCollapsed(section) {
    return !needle && collapsed.includes(section.key);
  }

  // Built-in and ungrouped sections only show when they hold queues, or when
  // a manager could drag a queue back into them.
  function showSection(section) {
    const shown = visibleQueues(section).length;
    if (needle) return shown > 0;
    if (section.kind === 'group') return true;
    if (shown > 0) return true;
    if (!canManage) return false;
    return section.kind === BUILTIN_SECTION ? hasGroupedBuiltins : hasGroupedCustom;
  }

  function sectionTitle(section) {
    if (section.kind === 'group') return section.group.name;
    return section.kind === BUILTIN_SECTION ? t('supportQueue.sectionBuiltin') : t('supportQueue.sectionUngrouped');
  }

  function entryByRef(ref) {
    return queues.find((entry) => queueRef(entry) === ref) ?? null;
  }

  function sectionByKey(key) {
    return sections.find((section) => section.key === key) ?? null;
  }

  function emit(next) {
    if (next) onlayoutchange(next);
  }

  function clearHint() {
    dropHint = { key: null, edge: null };
  }

  function isFavorite(entry) {
    return favorites.includes(favoriteKey(entry));
  }

  function restrictedTitle(entry) {
    return entry.visible_group_ids?.length ? t('supportQueue.restrictedHint') : '';
  }

  // ===== Drag and drop =====

  function queueDraggable(entry, sectionKey) {
    return (element) => {
      if (!canManage) return;
      const ref = queueRef(entry);
      const hintKey = `queue:${ref}`;
      return registerReorderable({
        element,
        dragHandle: element.querySelector('[data-queue-drag-handle]'),
        getDragData: () => ({ type: QUEUE_DRAG, ref }),
        canDrag: () => dragEnabled,
        canDrop: ({ source }) => {
          if (source.data.type !== QUEUE_DRAG || source.data.ref === ref) return false;
          const moving = entryByRef(source.data.ref);
          const section = sectionByKey(sectionKey);
          return Boolean(moving && section && canPlace(moving, section));
        },
        onEnter: (edge) => {
          dropHint = { key: hintKey, edge };
        },
        onLeave: () => {
          if (dropHint.key === hintKey) clearHint();
        },
        onDragEnd: clearHint,
        onDrop: ({ source, closestEdge }) => {
          clearHint();
          const section = sectionByKey(sectionKey);
          if (!section) return;
          const index = section.queues.findIndex((candidate) => queueRef(candidate) === ref);
          emit(moveQueue(sections, source.data.ref, sectionKey, index + (closestEdge === 'bottom' ? 1 : 0)));
        },
      });
    };
  }

  // A group header reorders groups and also takes a queue dropped on it,
  // which joins the group at its end.
  function groupDraggable(group) {
    return (element) => {
      if (!canManage) return;
      const hintKey = groupSectionKey(group.id);
      return registerReorderable({
        element,
        dragHandle: element.querySelector('[data-group-drag-handle]'),
        getDragData: () => ({ type: GROUP_DRAG, id: group.id }),
        canDrag: () => dragEnabled,
        canDrop: ({ source }) =>
          (source.data.type === GROUP_DRAG && source.data.id !== group.id) || source.data.type === QUEUE_DRAG,
        onEnter: (edge, source) => {
          dropHint = { key: hintKey, edge: source.data.type === GROUP_DRAG ? edge : 'into' };
        },
        onLeave: () => {
          if (dropHint.key === hintKey) clearHint();
        },
        onDragEnd: clearHint,
        onDrop: ({ source, closestEdge }) => {
          clearHint();
          if (source.data.type === GROUP_DRAG) {
            emit(moveGroup(sections, source.data.id, group.id, closestEdge));
            return;
          }
          const moving = entryByRef(source.data.ref);
          if (moving) emit(moveQueueToGroup(sections, moving, group.id));
        },
      });
    };
  }

  // Section headers and empty-section placeholders take a queue at the end.
  function sectionDropTarget(sectionKey) {
    return (element) => {
      if (!canManage) return;
      const hintKey = `drop:${sectionKey}`;
      return dropTargetForElements({
        element,
        canDrop: ({ source }) => {
          if (source.data.type !== QUEUE_DRAG) return false;
          const moving = entryByRef(source.data.ref);
          const section = sectionByKey(sectionKey);
          return Boolean(moving && section && canPlace(moving, section));
        },
        onDragEnter: () => {
          dropHint = { key: hintKey, edge: 'into' };
        },
        onDragLeave: () => {
          if (dropHint.key === hintKey) clearHint();
        },
        onDrop: ({ source }) => {
          clearHint();
          const section = sectionByKey(sectionKey);
          if (section) emit(moveQueue(sections, source.data.ref, sectionKey, section.queues.length));
        },
      });
    };
  }

  // ===== Menus (keyboard alternative to drag and drop) =====

  function moveToGroupItem(entry) {
    const targets = [
      ...groups.map((group) => ({
        id: `group-${group.id}`,
        title: group.name,
        selected: entry.group_id === group.id,
        onClick: () => emit(moveQueueToGroup(sections, entry, group.id)),
      })),
      {
        id: 'no-group',
        title: t('supportQueue.noGroup'),
        selected: entry.group_id == null,
        onClick: () => emit(moveQueueToGroup(sections, entry, null)),
      },
    ];
    return {
      id: 'move-to-group',
      type: 'accordion',
      icon: FolderInput,
      title: t('supportQueue.moveToGroup'),
      testid: `support-queue-move-to-group-${queueRef(entry)}`,
      subItems: targets,
    };
  }

  function queueMenuItems(entry) {
    const ref = queueRef(entry);
    const section = sections.find((candidate) => candidate.queues.includes(entry));
    const index = section ? section.queues.indexOf(entry) : -1;
    /** @type {Array<Record<string, any>>} */
    const items = [
      {
        id: 'edit',
        type: 'regular',
        icon: Pencil,
        title: entry.builtin ? t('supportQueue.editBuiltin') : t('supportQueue.edit'),
        testid: `support-queue-edit-${ref}`,
        onClick: () => oneditqueue(entry),
      },
      {
        id: 'move-up',
        type: 'regular',
        icon: ArrowUp,
        title: t('supportQueue.moveUp'),
        disabled: index <= 0,
        testid: `support-queue-move-up-${ref}`,
        onClick: () => emit(shiftQueue(sections, ref, -1)),
      },
      {
        id: 'move-down',
        type: 'regular',
        icon: ArrowDown,
        title: t('supportQueue.moveDown'),
        disabled: !section || index >= section.queues.length - 1,
        testid: `support-queue-move-down-${ref}`,
        onClick: () => emit(shiftQueue(sections, ref, 1)),
      },
      moveToGroupItem(entry),
      { type: 'divider' },
    ];
    if (entry.builtin) {
      items.push({
        id: 'remove-builtin',
        type: 'regular',
        icon: EyeOff,
        title: t('supportQueue.removeBuiltin'),
        testid: `support-queue-remove-builtin-${entry.key}`,
        onClick: () => onhidebuiltin(entry),
      });
    } else {
      items.push({
        id: 'delete',
        type: 'regular',
        icon: Trash2,
        title: t('supportQueue.delete'),
        color: 'var(--ds-text-danger)',
        hoverClass: 'hover-danger',
        testid: `support-queue-delete-${ref}`,
        onClick: () => ondeletequeue(entry),
      });
    }
    return items;
  }

  function groupMenuItems(group) {
    const groupSections = sections.filter((section) => section.kind === 'group');
    const index = groupSections.findIndex((section) => section.group.id === group.id);
    return [
      {
        id: 'edit-group',
        type: 'regular',
        icon: Pencil,
        title: t('supportQueue.editGroup'),
        testid: `support-queue-group-edit-${group.id}`,
        onClick: () => oneditgroup(group),
      },
      {
        id: 'move-group-up',
        type: 'regular',
        icon: ArrowUp,
        title: t('supportQueue.moveUp'),
        disabled: index <= 0,
        testid: `support-queue-group-move-up-${group.id}`,
        onClick: () => emit(shiftGroup(sections, group.id, -1)),
      },
      {
        id: 'move-group-down',
        type: 'regular',
        icon: ArrowDown,
        title: t('supportQueue.moveDown'),
        disabled: index < 0 || index >= groupSections.length - 1,
        testid: `support-queue-group-move-down-${group.id}`,
        onClick: () => emit(shiftGroup(sections, group.id, 1)),
      },
      { type: 'divider' },
      {
        id: 'delete-group',
        type: 'regular',
        icon: Trash2,
        title: t('supportQueue.deleteGroup'),
        color: 'var(--ds-text-danger)',
        hoverClass: 'hover-danger',
        testid: `support-queue-group-delete-${group.id}`,
        onClick: () => ondeletegroup(group),
      },
    ];
  }

  // Built-ins cannot be deleted, only hidden from everyone; this menu brings them back.
  let panelMenuItems = $derived([
    { id: 'hidden-builtins-hint', type: 'text', text: t('supportQueue.hiddenBuiltinsHint') },
    { id: 'hidden-builtins-divider', type: 'divider' },
    ...hiddenBuiltins.map((builtin) => ({
      id: `restore-${builtin.key}`,
      type: 'regular',
      icon: RotateCcw,
      title: t('supportQueue.restoreBuiltin', { name: builtin.name }),
      testid: `support-queue-restore-${builtin.key}`,
      onClick: () => onrestorebuiltin(builtin),
    })),
  ]);
</script>

{#snippet queueRow(entry, sectionKey, draggableRow)}
  {@const ref = queueRef(entry)}
  {@const active = ref === activeRef}
  {@const favorite = isFavorite(entry)}
  {@const testRef = draggableRow ? ref : `favorites-${ref}`}
  <li
    class="queue-row group relative flex items-center gap-1 rounded-md pr-1"
    class:queue-row--active={active}
    data-testid={`support-queue-entry-${testRef}`}
    {@attach draggableRow ? queueDraggable(entry, sectionKey) : () => {}}
  >
    {#if draggableRow && canManage}
      <span
        data-queue-drag-handle
        class="flex-shrink-0 cursor-grab pl-0.5 opacity-0 group-hover:opacity-100 {dragEnabled ? '' : 'invisible'}"
        aria-hidden="true"
      >
        <DragHandleDots class="w-3.5 h-3.5" />
      </span>
    {/if}
    <button
      type="button"
      class="flex min-w-0 flex-1 items-center gap-2 py-1.5 text-left text-sm {draggableRow && canManage ? '' : 'pl-2'}"
      aria-current={active ? 'true' : undefined}
      title={entry.description || undefined}
      data-testid={`support-queue-tab-${testRef}`}
      onclick={() => onselect(ref)}
    >
      <span class="truncate">{entry.name}</span>
      {#if entry.visible_group_ids?.length && canManage}
        <Lock class="w-3 h-3 flex-shrink-0" style="color: var(--ds-text-subtle);" aria-label={restrictedTitle(entry)} />
      {/if}
    </button>
    <button
      type="button"
      class="flex-shrink-0 rounded p-0.5 transition-opacity focus:opacity-100 {favorite ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'}"
      aria-pressed={favorite}
      aria-label={favorite ? t('supportQueue.unfavorite') : t('supportQueue.favorite')}
      title={favorite ? t('supportQueue.unfavorite') : t('supportQueue.favorite')}
      data-testid={`support-queue-favorite-${testRef}`}
      onclick={() => ontogglefavorite(entry)}
    >
      <Star
        class="w-3.5 h-3.5"
        style="color: {favorite ? 'var(--ds-icon-warning, var(--ds-icon-brand))' : 'var(--ds-text-subtle)'}; fill: {favorite ? 'currentColor' : 'none'};"
      />
    </button>
    <Badge
      size="xs"
      variant="neutral"
      class="flex-shrink-0"
      style="background-color: var(--ds-background-neutral); color: var(--ds-text);"
      data-testid={`support-queue-count-${testRef}`}
    >
      {entry.count}
    </Badge>
    {#if canManage && draggableRow}
      <div class="flex-shrink-0 opacity-0 group-hover:opacity-100 focus-within:opacity-100 {active ? 'opacity-100' : ''}">
        <DropdownMenu
          triggerText=""
          triggerIcon={MoreHorizontal}
          iconOnly
          showChevron={false}
          placement="bottom-end"
          triggerClass="p-1 rounded action-btn transition-colors"
          triggerLabel={t('supportQueue.queueActions')}
          triggerTooltip={t('supportQueue.queueActions')}
          triggerTestid={`support-queue-menu-${ref}`}
          items={appendFragmentMenu(queueMenuItems(entry), 'workspace.queue.actions', { workspaceId, queue: ref, canEdit: canManage })}
        />
      </div>
    {/if}
    {#if dropHint.key === `queue:${ref}` && (dropHint.edge === 'top' || dropHint.edge === 'bottom')}
      <DropIndicator edge={dropHint.edge} gap={2} />
    {/if}
  </li>
{/snippet}

<!-- The panel paints its own surface: reset the on-image --ctx-* palette for shared children (buttons, menus, inputs). -->
<nav class="flex h-full min-h-0 flex-col" style={SURFACE_CONTEXT_VARS} aria-label={t('supportQueue.panelLabel')} data-testid="support-queue-panel">
  <div class="flex items-center gap-1 px-3 pt-3 pb-2">
    <h2 class="flex-1 text-sm" style="font-weight: var(--ds-weight-semibold); color: var(--ds-text);">
      {t('supportQueue.panelTitle')}
    </h2>
    {#if canManage && hiddenBuiltins.length > 0}
      <DropdownMenu
        showChevron={false}
        placement="bottom-end"
        triggerClass="gap-1 px-1.5 py-1 rounded action-btn transition-colors"
        triggerLabel={t('supportQueue.hiddenBuiltinsLabel', { count: hiddenBuiltins.length })}
        triggerTooltip={t('supportQueue.hiddenBuiltinsTitle')}
        triggerTestid="support-queue-panel-menu"
        items={panelMenuItems}
      >
        <EyeOff class="w-4 h-4 flex-shrink-0" />
        <span class="text-xs" data-testid="support-queue-hidden-count">{hiddenBuiltins.length}</span>
      </DropdownMenu>
    {/if}
  </div>
  <div class="px-3 pb-2">
    <SearchInput bind:value={filter} placeholder={t('supportQueue.filterQueues')} dataTestid="support-queue-panel-search" />
  </div>

  <div class="min-h-0 flex-1 overflow-y-auto px-2 pb-3" data-testid="support-queue-tabs">
    {#if favoriteEntries.length > 0}
      <section class="mb-2" data-testid="support-queue-section-favorites">
        <h3 class="section-title px-2 py-1.5 text-sm">{t('supportQueue.sectionFavorites')}</h3>
        <ul class="flex flex-col">
          {#each favoriteEntries as entry (queueRef(entry))}
            {@render queueRow(entry, 'favorites', false)}
          {/each}
        </ul>
      </section>
    {/if}

    {#each sections as section (section.key)}
      {#if showSection(section)}
        {@const shown = visibleQueues(section)}
        {@const closed = isCollapsed(section)}
        <section class="mb-1" data-testid={`support-queue-section-${section.key}`}>
          <div
            class="section-header group relative flex items-center gap-1 rounded-md pr-1"
            class:section-header--drop={(dropHint.key === section.key && dropHint.edge === 'into') || dropHint.key === `drop:${section.key}`}
            {@attach section.kind === 'group' ? groupDraggable(section.group) : sectionDropTarget(section.key)}
          >
            {#if section.kind === 'group' && canManage}
              <span
                data-group-drag-handle
                class="flex-shrink-0 cursor-grab pl-0.5 opacity-0 group-hover:opacity-100 {dragEnabled ? '' : 'invisible'}"
                aria-hidden="true"
              >
                <DragHandleDots class="w-3.5 h-3.5" />
              </span>
            {/if}
            <button
              type="button"
              class="flex min-w-0 flex-1 items-center gap-1.5 py-1.5 text-left text-sm {section.kind === 'group' && canManage ? '' : 'pl-1'}"
              aria-expanded={!closed}
              title={section.group?.description || undefined}
              data-testid={`support-queue-section-toggle-${section.key}`}
              onclick={() => ontogglecollapsed(section.key)}
            >
              <ChevronRight
                class="w-3.5 h-3.5 flex-shrink-0 transition-transform {closed ? '' : 'rotate-90'}"
                style="color: var(--ds-text-subtle);"
              />
              {#if section.group?.color}
                <span class="h-3 w-1 flex-shrink-0 rounded-full" style="background-color: {section.group.color};"></span>
              {/if}
              <span class="section-title truncate">{sectionTitle(section)}</span>
            </button>
            {#if section.kind === 'group' && closed}
              <Badge
                size="xs"
                variant="neutral"
                class="flex-shrink-0"
                style="background-color: var(--ds-background-neutral); color: var(--ds-text);"
                data-testid={`support-queue-group-total-${section.group.id}`}
              >
                {section.group.total}
              </Badge>
            {/if}
            {#if section.kind === 'group' && canManage}
              <div class="flex-shrink-0 opacity-0 group-hover:opacity-100 focus-within:opacity-100">
                <DropdownMenu
                  triggerText=""
                  triggerIcon={MoreHorizontal}
                  iconOnly
                  showChevron={false}
                  placement="bottom-end"
                  triggerClass="p-1 rounded action-btn transition-colors"
                  triggerLabel={t('supportQueue.groupActions')}
                  triggerTooltip={t('supportQueue.groupActions')}
                  triggerTestid={`support-queue-group-menu-${section.group.id}`}
                  items={groupMenuItems(section.group)}
                />
              </div>
            {/if}
            {#if dropHint.key === section.key && (dropHint.edge === 'top' || dropHint.edge === 'bottom')}
              <DropIndicator edge={dropHint.edge} gap={2} />
            {/if}
          </div>

          {#if !closed}
            {#if shown.length > 0}
              <ul class="flex flex-col">
                {#each shown as entry (queueRef(entry))}
                  {@render queueRow(entry, section.key, true)}
                {/each}
              </ul>
            {:else if canManage && !needle}
              <div
                class="drop-placeholder mx-2 my-1 rounded-md border border-dashed px-2 py-2 text-xs"
                class:drop-placeholder--active={dropHint.key === `drop:${section.key}`}
                data-testid={`support-queue-section-empty-${section.key}`}
                {@attach sectionDropTarget(section.key)}
              >
                {t('supportQueue.emptyGroup')}
              </div>
            {/if}
          {/if}
        </section>
      {/if}
    {/each}

    {#if needle && favoriteEntries.length === 0 && sections.every((section) => visibleQueues(section).length === 0)}
      <p class="px-2 py-3 text-xs" style="color: var(--ds-text-subtle);" data-testid="support-queue-panel-no-match">
        {t('supportQueue.noMatchingQueues')}
      </p>
    {/if}
  </div>

  {#if canManage}
    <div class="flex items-center justify-center gap-2 border-t px-2 py-2" style="border-color: var(--ds-border);">
      <!-- shortcut-guard-exempt: contextual queue-panel action; no global shortcut. -->
      <Button variant="ghost" size="small" icon={Plus} dataTestid="support-queue-add" onclick={oncreatequeue}>
        {t('supportQueue.addShort')}
      </Button>
      <!-- shortcut-guard-exempt: contextual queue-panel action; no global shortcut. -->
      <Button variant="ghost" size="small" icon={FolderPlus} dataTestid="support-queue-add-group" onclick={oncreategroup}>
        {t('supportQueue.addGroupShort')}
      </Button>
    </div>
  {/if}
</nav>

<style>
  .queue-row,
  .section-header {
    color: var(--ds-text);
  }

  .queue-row:hover,
  .section-header:hover {
    background-color: var(--ds-background-neutral-hovered);
  }

  .queue-row--active,
  .queue-row--active:hover {
    background-color: var(--ds-background-selected);
    font-weight: var(--ds-weight-medium);
  }

  .section-title {
    color: var(--ds-text);
    font-weight: var(--ds-weight-bold);
  }

  .section-header--drop {
    box-shadow: inset 0 0 0 2px var(--ds-border-focused);
  }

  .drop-placeholder {
    border-color: var(--ds-border);
    color: var(--ds-text-subtle);
  }

  .drop-placeholder--active {
    border-color: var(--ds-border-focused);
    background-color: var(--ds-background-selected);
  }
</style>
