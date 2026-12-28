<script>
  import GraphCanvas from './GraphCanvas.svelte';
  import { useGraphSource } from './graphSource.svelte.js';
  import { splitGraphNodes } from './graphCanvas.js';

  /**
   * Item-by-asset matrix. Cells are links. The canvas is required because a
   * 1000 x 1000 DOM grid is not renderable, so the component reports when a
   * canvas is unavailable instead of degrading into something unusable.
   *
   * @type {{
   *   props: {
   *     item_query?: string, item_sort?: string, item_limit?: number,
   *     asset_query?: string, asset_sort?: string, asset_limit?: number,
   *     max_edges?: number, rendered_nodes?: number
   *   }
   * }}
   */
  let { props } = $props();

  const { source, graph } = useGraphSource(() => props);

  const CELL = 10;

  const { items, assets, renderedItems, renderedAssets, rendered } = $derived(
    splitGraphNodes(graph, props.rendered_nodes)
  );

  const width = $derived(renderedItems.length * CELL);
  const height = $derived(renderedAssets.length * CELL);

  function draw(context) {
    const itemIndex = new Map(renderedItems.map((node, index) => [node.id, index]));
    const assetIndex = new Map(renderedAssets.map((node, index) => [node.id, index]));

    context.fillStyle = 'rgba(99, 102, 241, 0.9)';
    for (const edge of graph.edges) {
      const column = itemIndex.get(edge.source);
      const row = assetIndex.get(edge.target);
      if (column === undefined || row === undefined) continue;
      context.fillRect(column * CELL + 1, row * CELL + 1, CELL - 2, CELL - 2);
    }
  }
</script>

<GraphCanvas
  {source}
  {graph}
  {items}
  {assets}
  {renderedItems}
  {renderedAssets}
  {rendered}
  {width}
  {height}
  canvasStyle={`width: ${width}px; height: ${height}px;`}
  scrollable
  emptyTestId="openui-matrix-empty"
  unavailableTestId="openui-matrix-unavailable"
  canvasTestId="openui-matrix-canvas"
  {draw}
/>
