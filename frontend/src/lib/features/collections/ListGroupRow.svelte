<script>
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ColorDot from '../../components/ColorDot.svelte';
  import { t } from '../../stores/i18n.svelte.js';

  let {
    label = '',
    count = 0,
    color = null,
    noValue = false,
    variant = 'group',
    collapsed = false,
    collapsible = true,
    ontoggle = null,
    aggregateCells = [],
    columns = [],
    gridTemplateColumns = '',
    gridMinWidth = '',
    selectionMode = false,
    virtualRow = null,
    testId = 'list-group-header',
  } = $props();

  const rowStart = $derived(selectionMode ? 2 : 1);
  const firstAggregateIndex = $derived(
    aggregateCells.length > 0 ? aggregateCells[0].index : columns.length,
  );
  const labelStyle = $derived(
    aggregateCells.length > 0
      ? `grid-column: ${rowStart} / span ${Math.max(1, firstAggregateIndex)};`
      : `grid-column: ${rowStart} / -1;`,
  );

  function virtualAttachment(node) {
    return virtualRow?.attach(node);
  }

  function toggle(event) {
    event.preventDefault();
    event.stopPropagation();
    ontoggle?.();
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  use:virtualAttachment
  class="px-4 py-2.5 list-summary-row"
  data-list-group-header={variant === 'group' ? '' : undefined}
  data-list-total-row={variant === 'total' ? '' : undefined}
  data-group-label={variant === 'group' ? label : undefined}
  data-testid={testId}
>
  <div
    class="grid gap-4 items-center"
    style="grid-template-columns: {gridTemplateColumns}; min-width: {gridMinWidth};"
  >
    {#if selectionMode}
      <div></div>
    {/if}
    <div class="min-w-0" style={labelStyle}>
      {#if variant === 'group' && collapsible}
        <button
          type="button"
          class="group-text inline-flex min-w-0 max-w-full items-center gap-1.5 rounded px-1 -mx-1 text-sm font-medium transition-colors hover:bg-black/5 dark:hover:bg-white/10"
          aria-expanded={!collapsed}
          aria-label={collapsed ? t('common.expand') : t('common.collapse')}
          title={collapsed ? t('common.expand') : t('common.collapse')}
          data-testid={`${testId}-toggle`}
          onclick={toggle}
          onkeydown={(event) => event.stopPropagation()}
        >
          {#if collapsed}
            <ChevronRight class="h-4 w-4 flex-shrink-0" />
          {:else}
            <ChevronDown class="h-4 w-4 flex-shrink-0" />
          {/if}
          {#if color}
            <ColorDot {color} />
          {/if}
          <span class="truncate {noValue ? 'italic' : ''}">{label}</span>
          <span class="group-subtle tabular-nums flex-shrink-0 font-normal">
            {count}
          </span>
        </button>
      {:else}
        <div
          class="group-text inline-flex min-w-0 max-w-full items-center gap-1.5 px-1 -mx-1 text-sm font-semibold"
        >
          {#if color}
            <ColorDot {color} />
          {/if}
          <span class="truncate {noValue ? 'italic' : ''}">{label}</span>
          <span class="group-subtle tabular-nums flex-shrink-0 font-normal">
            {count}
          </span>
        </div>
      {/if}
    </div>

    {#each aggregateCells as cell (cell.column.field_identifier)}
      <div
        class="group-sum min-w-0 overflow-hidden text-right text-sm tabular-nums"
        class:group-sum-empty={cell.empty}
        style="grid-column: {cell.index + rowStart};"
        data-testid={`${testId}-sum-${cell.column.field_identifier}`}
        title={cell.text}
      >
        <span class="block truncate">{cell.text}</span>
      </div>
    {/each}
  </div>
</div>

<style>
  .list-summary-row {
    border-top: 1px solid var(--ds-border);
    background-color: var(--ctx-surface, var(--ds-background-neutral));
  }

  .group-text {
    color: var(--ctx-text, var(--ds-text));
  }

  .group-subtle,
  .group-sum-empty {
    color: var(--ctx-text-subtle, var(--ds-text-subtle));
  }
</style>
