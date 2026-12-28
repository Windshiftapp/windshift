<script>
  import Chart from '../../widgets/Chart.svelte';
  import SourceBoundary from './SourceBoundary.svelte';
  import { useGroupedChart } from './useGroupedChart.svelte.js';

  /**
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

  const grouped = useGroupedChart(() => props);

  const categories = $derived(grouped.buckets.map((bucket) => bucket.label));
  const categoryHrefs = $derived(grouped.bucketLinks);
  const series = $derived([
    {
      key: 'value',
      label: props.metric === 'sum' && props.field ? props.field : 'Count',
      color: '#6366f1',
      values: grouped.buckets.map((bucket) => bucket.value),
    },
  ]);
</script>

<SourceBoundary source={grouped.chart.source}>
  {#snippet ready()}
    <Chart type="bar" {series} {categories} {categoryHrefs} minHeight={160} showYAxis={false} />
  {/snippet}
</SourceBoundary>
