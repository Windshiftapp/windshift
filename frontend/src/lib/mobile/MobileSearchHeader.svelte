<script>
  import CommandIcon from '@lucide/svelte/icons/command';
  import Plus from '@lucide/svelte/icons/plus';
  import Search from '@lucide/svelte/icons/search';
  import { t } from '../stores/i18n.svelte.js';
  import MobileHeader from './MobileHeader.svelte';
  import { mobilePalette } from './mobilePalette.svelte.js';

  let {
    title,
    filter = $bindable(''),
    placeholder,
    filterTestId,
    canCreate = false,
    createLabel = '',
    createTestId = undefined,
    oncreate = null,
  } = $props();
</script>

<MobileHeader {title}>
  {#snippet right()}
    {#if canCreate}
      <button
        class="hdr-btn"
        onclick={oncreate}
        data-testid={createTestId}
        aria-label={createLabel}
        type="button"
      >
        <Plus size={20} />
      </button>
    {/if}
    <button
      class="hdr-btn"
      onclick={() => mobilePalette.open()}
      data-testid="mobile-palette-open"
      aria-label={t('mobile.palette.title')}
      type="button"
    >
      <CommandIcon size={20} />
    </button>
  {/snippet}
  {#snippet children()}
    <div class="field">
      <Search size={16} class="f-icon" />
      <input
        bind:value={filter}
        data-testid={filterTestId}
        type="search"
        enterkeyhint="search"
        autocomplete="off"
        {placeholder}
      />
    </div>
  {/snippet}
</MobileHeader>

<style>
  .hdr-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 36px;
    height: 36px;
    border: none;
    background: transparent;
    color: var(--ds-text);
    cursor: pointer;
  }

  .field {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    min-height: 38px;
    margin: 0 0.75rem 0.5rem;
    padding: 0 0.625rem;
    border: 1px solid var(--ds-border);
    border-radius: var(--radius-lg, 8px);
    background-color: var(--ds-surface-raised);
  }
  .field :global(.f-icon) {
    color: var(--ds-text-subtle);
    flex-shrink: 0;
  }
  .field input {
    flex: 1;
    min-width: 0;
    border: none;
    outline: none;
    background: transparent;
    font-size: 0.9375rem;
    color: var(--ds-text);
  }
</style>
