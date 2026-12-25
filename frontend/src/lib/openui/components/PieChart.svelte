<script>
  import Chart from '../../widgets/Chart.svelte';
  import SourceBoundary from './SourceBoundary.svelte';
  import { useGroupedChart } from './useGroupedChart.svelte.js';

  /**
   * Share-of-total as a pie: one slice per distinct value of `group_by`.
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
   *     donut?: boolean,
   *     link_mode?: 'fanout'|'primary',
   *     entity?: 'item'|'asset',
   *     group_links?: Array<{ label: string, query?: string }>
   *   }
   * }}
   */
  let { props } = $props();

  const grouped = useGroupedChart(() => props, { defaultLimit: 8 });

  const slices = $derived(
    grouped.buckets.map((bucket, index) => ({
      label: bucket.label,
      value: bucket.value,
      href: grouped.bucketLinks[index],
    }))
  );
</script>

<SourceBoundary source={grouped.chart.source}>
  {#snippet ready()}
    <Chart
      type="pie"
      {slices}
      minHeight={200}
      maxHeight={240}
      maxSlices={props.group_limit ?? 8}
      donut={props.donut === true}
    />
  {/snippet}
</SourceBoundary>
