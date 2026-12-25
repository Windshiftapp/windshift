<script>
  import { t } from '../../stores/i18n.svelte.js';
  import SourceBoundary from './SourceBoundary.svelte';
  import { prepareCanvas } from './graphCanvas.js';

  let {
    source,
    graph,
    items,
    assets,
    renderedItems,
    renderedAssets,
    rendered,
    width = undefined,
    height,
    canvasStyle,
    scrollable = false,
    emptyTestId,
    unavailableTestId,
    canvasTestId,
    draw,
  } = $props();

  let canvas = $state(null);
  let canvasUnavailable = $state(false);

  $effect(() => {
    void graph;
    void width;
    void height;
    const drawWidth = width ?? (canvas?.clientWidth || 400);
    const context = prepareCanvas(canvas, drawWidth, height);
    if (context === undefined) return;
    if (context === null) {
      canvasUnavailable = true;
      return;
    }
    canvasUnavailable = false;
    draw(context, drawWidth);
  });
</script>

<SourceBoundary {source} loadingRows={4}>
  {#snippet ready()}
    {#if graph.edges.length === 0}
      <p class="text-sm text-ds-text-subtle" data-testid={emptyTestId}>
        {t('dashboard.customWidgets.noLinks')}
      </p>
    {:else if canvasUnavailable}
      <p class="text-sm text-ds-text-subtle" data-testid={unavailableTestId}>
        {t('dashboard.customWidgets.canvasUnavailable')}
      </p>
    {:else if scrollable}
      <div class="overflow-auto">
        <canvas bind:this={canvas} style={canvasStyle} data-testid={canvasTestId}></canvas>
      </div>
    {:else}
      <canvas bind:this={canvas} style={canvasStyle} data-testid={canvasTestId}></canvas>
    {/if}
    {#if rendered}
      <p class="mt-2 text-xs text-ds-text-subtle" data-testid="openui-rendered-nodes-badge">
        {t('dashboard.customWidgets.renderedNodes', {
          shown: Math.max(renderedItems.length, renderedAssets.length),
          total: Math.max(items.length, assets.length),
        })}
      </p>
    {/if}
  {/snippet}
</SourceBoundary>
