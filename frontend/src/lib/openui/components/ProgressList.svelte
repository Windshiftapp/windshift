<script>
  import SourceBoundary from './SourceBoundary.svelte';
  import { useGroupedChart } from './useGroupedChart.svelte.js';

  /**
   * Share-of-total bars: one row per distinct value of `group_by`.
   *
   * @type {{
   *   props: {
   *     query?: string,
   *     sort?: string,
   *     limit?: number,
   *     group_by: string,
   *     metric?: 'count'|'sum',
   *     field?: string,
   *     group_limit?: number,
   *     link_mode?: 'fanout'|'primary',
   *     entity?: 'item'|'asset',
   *     group_links?: Array<{ label: string, query?: string }>
   *   }
   * }}
   */
  let { props } = $props();

  const grouped = useGroupedChart(() => props, { defaultLimit: 8 });

  const total = $derived(grouped.buckets.reduce((sum, bucket) => sum + bucket.value, 0));
</script>

{#snippet progressRow(bucket)}
  <div class="flex items-center justify-between text-xs" style="color: var(--ds-text-subtle);">
    <span class="truncate">{bucket.label}</span>
    <span>{bucket.value}</span>
  </div>
  <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full" style="background-color: var(--ds-surface-raised);">
    <div
      class="h-full rounded-full"
      style="width: {total > 0 ? Math.round((bucket.value / total) * 100) : 0}%; background-color: var(--ds-accent, #6366f1);"
    ></div>
  </div>
{/snippet}

<SourceBoundary source={grouped.chart.source}>
  {#snippet ready()}
    <ul class="space-y-2" data-testid="openui-progress-list">
      {#each grouped.buckets as bucket, index (bucket.label)}
        <li>
          {#if grouped.bucketLinks[index]}
            <a
              class="block no-underline transition-opacity hover:opacity-90"
              href={grouped.bucketLinks[index]}
              data-testid="openui-progress-link-{index}"
            >
              {@render progressRow(bucket)}
            </a>
          {:else}
            {@render progressRow(bucket)}
          {/if}
        </li>
      {/each}
    </ul>
  {/snippet}
</SourceBoundary>
