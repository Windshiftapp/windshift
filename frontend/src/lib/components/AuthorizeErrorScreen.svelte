<script>
  import AlertTriangle from '@lucide/svelte/icons/alert-triangle';

  let { testId, title, children } = $props();
</script>

<div
  class="min-h-screen flex items-center justify-center px-4 py-10 bg-ds-surface"
  data-testid={testId}
>
  <div
    class="w-full max-w-lg rounded-lg border border-ds-border bg-ds-surface-raised p-6 shadow-sm"
  >
    <div class="flex items-center gap-3 mb-4">
      <AlertTriangle size={22} class="text-ds-text-subtle" />
      <h1 class="text-lg font-medium text-ds-text">
        {title}
      </h1>
    </div>
    {@render children()}
  </div>
</div>
