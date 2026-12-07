<script>
  import { t } from '../stores/i18n.svelte.js';

  /**
   * Clamps tall, free-form content (rich text, long Markdown) to a fixed height
   * and offers an Expand/Collapse toggle. The toggle only appears when the
   * content actually overflows, so short fields keep their natural height.
   *
   * `enabled` lets a caller turn the clamp off (e.g. while the block is being
   * edited) without unmounting the children.
   */
  let {
    /** Collapsed height in px. */
    maxHeight = 220,
    enabled = true,
    testId = undefined,
    children,
  } = $props();

  /** @type {DOMRectReadOnly | undefined} */
  let contentRect = $state();
  let expanded = $state(false);
  let overflows = $derived(enabled && (contentRect?.height ?? 0) > maxHeight + 1);
</script>

<div class="relative min-w-0">
  <div
    class="overflow-hidden"
    class:clamped={overflows && !expanded}
    style:max-height={enabled && !expanded ? `${maxHeight}px` : 'none'}
  >
    <div class="flow-root" bind:contentRect>{@render children()}</div>
  </div>
</div>
{#if overflows}
  <button
    type="button"
    data-testid={testId}
    aria-expanded={expanded}
    onclick={() => (expanded = !expanded)}
    class="mt-1 rounded-sm text-xs font-medium text-ds-text-link hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ds-border-focused"
  >
    {expanded ? t('common.collapse') : t('common.expand')}
  </button>
{/if}

<style>
  /* Mask rather than a background gradient so the fade works on any surface. */
  .clamped {
    -webkit-mask-image: linear-gradient(to bottom, #000 calc(100% - 2rem), transparent);
    mask-image: linear-gradient(to bottom, #000 calc(100% - 2rem), transparent);
  }
</style>
