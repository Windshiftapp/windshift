<script>
  import { groupRows } from '../aggregate.js';
  import { groupSearchLinks } from '../drilldown.js';
  import SourceBoundary from './SourceBoundary.svelte';
  import { useChartSource } from './chartSource.svelte.js';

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

  const chart = useChartSource(() => props);

  const buckets = $derived.by(() => {
    const rows = chart.source?.rows ?? [];
    if (rows.length === 0) return [];
    return groupRows(rows, {
      groupBy: props.group_by,
      metric: props.metric ?? 'count',
      field: props.field,
      mode: props.link_mode ?? 'fanout',
      limit: props.group_limit ?? 8,
    });
  });

  const total = $derived(buckets.reduce((sum, bucket) => sum + bucket.value, 0));

  const bucketLinks = $derived(
    groupSearchLinks(buckets, {
      query: props.query,
      groupBy: props.group_by,
      groupLinks: props.group_links,
      rows: chart.source?.rows ?? [],
      entity: chart.entity,
      searchHref: chart.context?.searchHref,
    })
  );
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

<SourceBoundary source={chart.source}>
  {#snippet ready()}
    <ul class="space-y-2" data-testid="openui-progress-list">
      {#each buckets as bucket, index (bucket.label)}
        <li>
          {#if bucketLinks[index]}
            <a
              class="block no-underline transition-opacity hover:opacity-90"
              href={bucketLinks[index]}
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
