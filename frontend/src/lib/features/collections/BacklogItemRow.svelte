<script>
  import GripVertical from '@lucide/svelte/icons/grip-vertical';
  import CheckSquare from '@lucide/svelte/icons/square-check';
  import Square from '@lucide/svelte/icons/square';
  import LazyRender from '../../components/LazyRender.svelte';
  import DropIndicator from '../../layout/DropIndicator.svelte';
  import WorkItemRow from '../items/WorkItemRow.svelte';
  import BacklogItemActions from './BacklogItemActions.svelte';
  import { t } from '../../stores/i18n.svelte.js';
  import { isMenuTriggerEvent } from '../../utils/menuTrigger.js';
  import { isTextEntryEvent, preventRangeTextSelection } from '../../utils/bulkSelectionEvents.js';
  import { isMacPlatform } from '../../utils/keyboardShortcuts.js';
  import { useBacklogSelection } from './backlogSelectionContext.svelte.js';

  let {
    item, sectionId, workspace, itemTypes, statuses, priorities = [], statusCategories, styles, dragState,
    backlogRowGap = 2, assignableIterations = [], pendingActionItemIds = new Set(),
    visibleFields = [], onOpenItem, onMoveItemToBoundary, onAssignItemToIteration,
    storyPointsConfiguredForItem = null, storyPointsPendingItemIds = new Set(),
    onUpdateStoryPoints, itemDndAction = () => {}, deferred = true, virtualRow = null,
    groupId = null, dragKey = undefined, readOnly = false, showDragHandle = !readOnly, growTitle = true, leadingExtra = null, trailingExtra = null,
  } = $props();
  const backlogSelection = useBacklogSelection();
  const selectionMode = $derived(!readOnly && (backlogSelection?.selectionMode ?? false));
  const selected = $derived(backlogSelection?.selectedIdSet.has(item.id) ?? false);
  const visibleFieldSet = $derived(new Set(visibleFields));
  const rowDragState = $derived(dragState.get(dragKey ?? item.id));
  function virtualAttachment(node) { return virtualRow?.attach(node); }

  function handleRowClick(event) {
    if (isMenuTriggerEvent(event) || isTextEntryEvent(event)) return;
    if (backlogSelection && !readOnly && (selectionMode || event.shiftKey)) {
      event.preventDefault();
      backlogSelection.handleSelectionClick(item.id, event, dragKey);
      return;
    }
    onOpenItem?.(item.id, event);
  }
</script>

{#snippet content()}
  {#if rowDragState?.closestEdge}
    <DropIndicator edge={rowDragState.closestEdge} gap={backlogRowGap} />
  {/if}
  <WorkItemRow {item} {workspace} {itemTypes} {statuses} {priorities} {statusCategories}
    dataTestid={`backlog-row-${item.id}`}
    onclick={handleRowClick} {growTitle}
    showStatus={visibleFieldSet.has('status')} showPriority={visibleFieldSet.has('priority')}
    showParent={visibleFieldSet.has('parent') && (groupId == null || item.parent_id !== groupId)} showAssignee={visibleFieldSet.has('assignee')}
    showDueDate={visibleFieldSet.has('due_date')} showMilestones={visibleFieldSet.has('milestone')}
    showStoryPoints={!readOnly && visibleFieldSet.has('story_points') && (storyPointsConfiguredForItem?.(item) ?? false)}
    storyPointsSaving={storyPointsPendingItemIds.has(item.id)}
    onStoryPointsChange={(value) => onUpdateStoryPoints?.(item, value)}
  >
    {#snippet leading()}
      {#if selectionMode}
        <!-- inline-style-guard-exempt: selection checkbox mirrors the board card's dynamic accent. -->
        <button
          type="button"
          class="-ml-0.5 shrink-0 rounded p-0.5"
          style="color: {selected ? 'var(--ds-border-focused)' : 'var(--ds-icon-subtle)'};"
          data-testid={`backlog-row-select-${item.id}`}
          aria-pressed={selected}
          aria-label={t('collections.toggleSelection')}
          title={t('collections.toggleSelection')}
          onclick={(event) => {
            event.stopPropagation();
            backlogSelection?.handleSelectionClick(item.id, event, dragKey);
          }}
          onkeydown={(event) => event.stopPropagation()}
          oncontextmenu={(event) => {
            if (isMacPlatform && event.ctrlKey) event.preventDefault();
          }}
        >
          {#if selected}
            <CheckSquare class="h-4 w-4" />
          {:else}
            <Square class="h-4 w-4" />
          {/if}
        </button>
      {:else if showDragHandle}
        <div data-testid={`backlog-drag-${item.id}`} class="cursor-grab active:cursor-grabbing" style={styles.dragHandleStyle}>
          <GripVertical class="w-4 h-4" />
        </div>
      {/if}
      {#if leadingExtra}{@render leadingExtra()}{/if}
    {/snippet}
    {#snippet trailing()}
      {#if trailingExtra}{@render trailingExtra()}{/if}
      {#if !readOnly}
        <BacklogItemActions {item} iterations={assignableIterations}
          disabled={pendingActionItemIds.has(item.id)}
          onMoveToBoundary={onMoveItemToBoundary} onAssignIteration={onAssignItemToIteration} />
      {/if}
    {/snippet}
  </WorkItemRow>
{/snippet}

<!-- svelte-ignore a11y_no_static_element_interactions (The inner card handles activation.) -->
<div use:virtualAttachment use:itemDndAction={item.id} class="relative backlog-item" class:pl-6={groupId != null}
  class:opacity-50={rowDragState?.isDragging === true}
  style={`padding-bottom: ${backlogRowGap}px;`}
  data-testid="backlog-item" data-item-card data-item-id={item.id} data-section-id={sectionId}
  data-selected={selected ? 'true' : 'false'}
  data-selection-mode={selectionMode ? 'true' : 'false'}
  onmousedown={(event) => {
    if (backlogSelection && !readOnly && !isMenuTriggerEvent(event)) preventRangeTextSelection(event);
  }}
>
  {#if deferred}
    <LazyRender height={36}>{@render content()}</LazyRender>
  {:else}
    {@render content()}
  {/if}
</div>

<style>
  /* Selection mode dims every row so the selected subset stands out. The
     selected row stays fully opaque and carries the focus accent. */
  .backlog-item[data-selection-mode='true']:not([data-selected='true']) :global(.item-card) {
    opacity: 0.5;
  }

  .backlog-item[data-selection-mode='true']:not([data-selected='true']):hover :global(.item-card) {
    opacity: 0.8;
  }

  .backlog-item[data-selected='true'] :global(.item-card) {
    border-color: var(--ds-border-focused) !important;
    box-shadow: 0 0 0 1px var(--ds-border-focused);
  }
</style>
