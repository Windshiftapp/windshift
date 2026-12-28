import { groupRows } from '../aggregate.js';
import { groupSearchLinks } from '../drilldown.js';
import { useChartSource } from './chartSource.svelte.js';

/**
 * Shared grouped-bucket source for bar, pie, and progress chart components.
 * Reads props through the getter so Svelte keeps tracking them.
 *
 * @param {() => any} getProps
 * @param {{ defaultLimit?: number }} [options]
 */
export function useGroupedChart(getProps, options = {}) {
  const { defaultLimit = 10 } = options;
  const chart = useChartSource(getProps);

  const buckets = $derived.by(() => {
    const props = getProps();
    const rows = chart.source?.rows ?? [];
    if (rows.length === 0) return [];
    return groupRows(rows, {
      groupBy: props.group_by,
      metric: props.metric ?? 'count',
      field: props.field,
      mode: props.link_mode ?? 'fanout',
      limit: props.group_limit ?? defaultLimit,
    });
  });

  const bucketLinks = $derived.by(() => {
    const props = getProps();
    return groupSearchLinks(buckets, {
      query: props.query,
      groupBy: props.group_by,
      groupLinks: props.group_links,
      rows: chart.source?.rows ?? [],
      entity: chart.entity,
      searchHref: chart.context?.searchHref,
    });
  });

  return {
    get chart() {
      return chart;
    },
    get buckets() {
      return buckets;
    },
    get bucketLinks() {
      return bucketLinks;
    },
  };
}
