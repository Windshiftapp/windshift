<script>
  import { getContext } from 'svelte';
  import {
    registerPaneBackground,
    VIEW_BACKGROUND_PANE_CONTEXT,
  } from './viewBackgroundPane.svelte.js';
  import './viewBackground.css';

  const paneHost = getContext(VIEW_BACKGROUND_PANE_CONTEXT);
  const paintsLocally = $derived(!paneHost);
  let {
    // Pass the stationary variant (e.g. useGradientStyles().stationaryBackgroundStyle):
    // the shell paints it on a pane that never scrolls, so a viewport-fixed
    // image would only reintroduce the per-frame repaint (WI-2515, WI-2580).
    backgroundStyle = '',
    // Custom background shorthands override the default dots; forms can opt out.
    dotGrid = true,
    contextVars = '',
    override = false,
    class: className = '',
    // min-h-screen suits views that scroll inside main; views that are
    // themselves viewport-height scrollers pass min-h-full instead.
    rootClass = 'min-h-screen',
    // Views whose horizontal scrolling happens in a nested container (fixed
    // toolbar + scrolling canvas) need a viewport-width root instead of a
    // content-width one.
    fullWidth = false,
    contentClass = 'p-6',
    contentStyle = '',
    rootStyle = '',
    testid = undefined,
    children
  } = $props();

  $effect.pre(() => {
    const view = paneHost?.view;
    if (!paneHost || !override) return;
    return registerPaneBackground({
      view,
      style: () => backgroundStyle,
      dotGrid: () => dotGrid,
    });
  });
</script>

<div
  class={`${fullWidth ? 'w-full' : 'w-fit min-w-full'} ${rootClass} ${className}`}
  class:view-dot-grid={paintsLocally && dotGrid}
  style={`${paintsLocally ? backgroundStyle : ''} ${contextVars} ${rootStyle}`}
  data-testid={testid}
>
  <div class={contentClass} style={contentStyle}>
    {#if children}
      {@render children()}
    {/if}
  </div>
</div>
