<script>
  import X from '@lucide/svelte/icons/x';
  import { t } from '../stores/i18n.svelte.js';

  let {
    dialogId,
    title,
    subtitle = '',
    eyebrow = '',
    icon: Icon = null,
    hasVisual = false,
    headerStyle,
    onclose,
  } = $props();
</script>

<div
  class="-mx-6 sm:-mx-7 -mt-6 sm:-mt-7 px-6 sm:px-7 py-5 flex items-start justify-between gap-4 mb-6 border-b"
  style="{headerStyle} border-color: {hasVisual ? 'rgba(255,255,255,0.18)' : 'var(--ds-border)'};"
>
  {#if Icon}
    <div class="flex items-start gap-3">
      <div
        class="w-9 h-9 rounded-md flex items-center justify-center {hasVisual ? 'bg-white/[0.14] text-white' : 'bg-ds-background-neutral text-ds-text'}"
      >
        <Icon class="w-4 h-4" />
      </div>
      <div>
        <h2 id="{dialogId}-title" class="text-xl font-medium {hasVisual ? 'text-white' : 'text-ds-text'}">{title}</h2>
        {#if subtitle}
          <p class="text-sm mt-1 leading-relaxed {hasVisual ? 'text-white/[0.82]' : 'text-ds-text-subtle'}">{subtitle}</p>
        {/if}
      </div>
    </div>
  {:else}
    <div>
      {#if eyebrow}
        <div class="text-xs font-medium uppercase tracking-[0.14em] mb-2 {hasVisual ? 'text-white/[0.72]' : 'text-ds-text-subtle'}">{eyebrow}</div>
      {/if}
      <h2 id="{dialogId}-title" class="text-xl font-medium {hasVisual ? 'text-white' : 'text-ds-text'}">{title}</h2>
      {#if subtitle}
        <p class="text-sm mt-1 leading-relaxed {hasVisual ? 'text-white/[0.82]' : 'text-ds-text-subtle'}">{subtitle}</p>
      {/if}
    </div>
  {/if}
  <button type="button" onclick={onclose} class="modal-close {hasVisual ? 'text-white/[0.88]' : 'text-ds-text-subtle'}" aria-label={t('aria.close')}>
    <X class="w-5 h-5" />
  </button>
</div>

<style>
  .modal-close {
    flex: none;
    padding: 0.375rem;
    border-radius: 0.375rem;
    transition: background-color 120ms ease;
  }

  .modal-close:hover {
    background-color: var(--ds-background-neutral);
  }
</style>
