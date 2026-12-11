<script>
  import { brandStore, resolveBrandMark } from '../stores/brand.svelte.js';
  import { themeStore } from '../stores/theme.svelte.js';
  let { label = '', detail = '', fullViewport = true } = $props();
  // This component is also rendered while locale bundles are still loading.
  // Keep its fallback independent from i18n so a translation key never flashes.
  let displayLabel = $derived(label || 'Loading…');
  const markSrc = $derived(resolveBrandMark(themeStore.isDarkMode));
</script>

<div
  class="flex w-full items-center justify-center px-6 {fullViewport ? 'min-h-dvh' : 'h-full'}"
  style="color: var(--ds-text);"
  role="status"
  data-testid="branded-loader"
>
  <div class="text-center">
    <img
      src={markSrc}
      alt={brandStore.siteTitle}
      class="mx-auto mb-4 h-16 w-16 motion-safe:animate-pulse"
      width="64"
      height="64"
      decoding="async"
      data-testid="branded-loader-logo"
    />
    <p class="text-sm" style="color: var(--ds-text-subtle);">{displayLabel}</p>
    {#if detail}
      <p class="mt-1 text-sm" style="color: var(--ds-text-subtlest);">{detail}</p>
    {/if}
  </div>
</div>
