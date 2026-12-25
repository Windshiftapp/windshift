<script>
  let {
    title,
    ariaLabel = title,
    testId,
    disabled = false,
    pressed = undefined,
    onclick,
    children,
  } = $props();
</script>

<button
  type="button"
  class="rounded p-1 text-ds-text-subtle opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 pointer-coarse:opacity-100"
  {title}
  aria-label={ariaLabel}
  aria-pressed={pressed}
  {disabled}
  data-testid={testId}
  {onclick}
>
  {@render children()}
</button>
