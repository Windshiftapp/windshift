<script>
  import Text from '../../components/Text.svelte';

  let { label, rightClass = 'flex min-w-0 flex-1 items-center justify-end gap-2', children } = $props();
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="hover-bg w-full min-w-0 flex items-center justify-between gap-2 px-2 py-1.5 text-sm transition-colors rounded group"
>
  <Text variant="subtle" size="sm" class="max-w-[45%] shrink-0 truncate">{label}</Text>
  <div class={rightClass}>
    {@render children()}
  </div>
</div>
