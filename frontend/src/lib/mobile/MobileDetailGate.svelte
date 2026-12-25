<script>
  import Loader from '@lucide/svelte/icons/loader';
  import { t } from '../stores/i18n.svelte.js';

  let {
    loading = false,
    errored = false,
    loadingTestId,
    errorTestId,
    errorMessage,
    onretry = null,
    retryDisabled = false,
    children,
  } = $props();
</script>

{#if loading}
  <div class="center" data-testid={loadingTestId}><Loader class="spin" size={22} /></div>
{:else if errored}
  <div class="msg" data-testid={errorTestId}>
    <p>{errorMessage}</p>
    {#if onretry}
      <button class="retry" onclick={onretry} disabled={retryDisabled} type="button">
        {t('common.retry')}
      </button>
    {/if}
  </div>
{:else}
  {@render children()}
{/if}

<style>
  .center { display: flex; justify-content: center; padding: 3rem; color: var(--ds-text-subtle); }
  :global(.spin) { animation: spin 1s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }

  .msg { padding: 3rem 1.25rem; text-align: center; color: var(--ds-text-subtle); }
  .msg p { margin: 0; }
  .retry {
    min-height: 40px;
    margin-top: 0.75rem;
    padding: 0.45rem 1rem;
    border: 1px solid var(--ds-interactive);
    border-radius: var(--radius-md, 6px);
    background: var(--ds-interactive);
    color: var(--ds-text-inverse, #fff);
    font: inherit;
    font-weight: var(--ds-weight-semibold);
    cursor: pointer;
  }
  .retry:disabled { opacity: 0.6; }
</style>
