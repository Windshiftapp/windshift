<script>
  import ExternalLink from '@lucide/svelte/icons/external-link';

  let { testId, title, linkTestId, linkLabel, onlink, children } = $props();
</script>

<div class="detail" data-testid={testId}>
  <h2 class="title">{title}</h2>
  {@render children()}
  <button class="desktop-link" onclick={onlink} data-testid={linkTestId} type="button">
    <ExternalLink size={16} />
    {linkLabel}
  </button>
</div>

<style>
  .detail { padding: 0.875rem 0.875rem 2rem; }
  .title { margin: 0 0 0.75rem; font-size: 1.125rem; font-weight: var(--ds-weight-semibold); }
  .detail :global(.meta) { margin: 0.5rem 0 0; font-size: 0.875rem; color: var(--ds-text-subtle); }

  .desktop-link {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    margin-top: 1.25rem;
    padding: 0;
    border: none;
    background: transparent;
    color: var(--ds-text-link, var(--ds-interactive));
    font-size: 0.875rem;
    cursor: pointer;
  }
</style>
