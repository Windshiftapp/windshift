<script>
  import IconChevronDown from '@tabler/icons-svelte-runes/icons/chevron-down';
  import IconChevronRight from '@tabler/icons-svelte-runes/icons/chevron-right';
  import EmptyState from '../../components/EmptyState.svelte';
  import WorkItemRow from '../items/WorkItemRow.svelte';
  import { t } from '../../stores/i18n.svelte.js';
  import { itemModalStore } from '../../stores/itemModalStore.svelte.js';
  import { objectDisplayName } from '../../utils/systemLabels.js';

  let {
    statusBreakdown = [],
    itemsByCategory = {},
    expandedCategories = {},
    title = '',
    emptyIcon,
    emptyTitle = '',
    emptyDescription = '',
    ontoggle,
  } = $props();

  function openItem(event, item) {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    itemModalStore.open(item.id, item.workspace_id);
  }
</script>

<div class="space-y-4">
  <h2 class="text-lg font-medium text-ds-text">{title}</h2>

  {#if statusBreakdown && statusBreakdown.length > 0}
    {#each statusBreakdown as category}
      {@const items = itemsByCategory[category.category_name] || []}
      {@const expanded = expandedCategories[category.category_name]}
      <div class="rounded-xl border border-ds-border bg-ds-surface-raised overflow-hidden">
        <button
          type="button"
          onclick={() => ontoggle(category.category_name)}
          class="w-full flex items-center gap-2 px-4 py-3 bg-ds-background-neutral transition-colors hover:bg-ds-background-neutral-hovered"
          aria-expanded={!!expanded}
        >
          {#if expanded}
            <IconChevronDown class="w-4 h-4 text-ds-text-subtle" />
          {:else}
            <IconChevronRight class="w-4 h-4 text-ds-text-subtle" />
          {/if}
          <span
            class="w-3 h-3 rounded-full"
            style="background-color: {category.category_color || '#9ca3af'};"
          ></span>
          <span class="text-sm font-medium text-ds-text">
            {objectDisplayName({
              name: category.category_name,
              builtin_key: category.category_builtin_key,
            }, 'status_category')}
          </span>
          <span class="ml-auto text-xs tabular-nums text-ds-text-subtle">
            {t('collections.columnItems', { count: category.item_count })}
          </span>
        </button>

        {#if expanded && items.length > 0}
          <div class="flex flex-col gap-0.5 p-2">
            {#each items as item (item.id)}
              <WorkItemRow
                item={{ ...item, workspace_item_number: item.item_number }}
                href={`/workspaces/${item.workspace_id}/items/${item.id}`}
                onclick={(event) => openItem(event, item)}
                showPriority
                showAssignee
                showStatus
                dataTestid={`progress-item-${item.id}`}
              />
            {/each}
          </div>
        {/if}
      </div>
    {/each}
  {:else}
    <div class="rounded-xl border border-ds-border bg-ds-surface-raised p-8">
      <EmptyState
        icon={emptyIcon}
        title={emptyTitle}
        description={emptyDescription}
      />
    </div>
  {/if}
</div>
