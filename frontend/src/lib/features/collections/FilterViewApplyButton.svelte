<script>
  import Check from '@lucide/svelte/icons/check';

  let { name, testIdPrefix, id, applied = false, onclick } = $props();
</script>

<button
  type="button"
  class="min-w-0 flex-1 truncate rounded px-1 py-1 text-left text-sm text-ds-text"
  title={name}
  data-testid={`${testIdPrefix}-apply-${id}`}
  {onclick}
>
  {name}
</button>
{#if applied}
  <Check
    class="h-3.5 w-3.5 flex-shrink-0 text-ds-interactive"
    data-testid={`${testIdPrefix}-applied-${id}`}
  />
{/if}
