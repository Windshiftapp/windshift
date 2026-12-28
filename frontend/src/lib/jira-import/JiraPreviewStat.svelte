<script>
  const TONE_CLASSES = {
    blue: ['bg-ds-accent-blue-subtler', 'text-ds-text-accent-blue'],
    green: ['bg-ds-accent-green-subtler', 'text-ds-text-accent-green'],
    orange: ['bg-ds-accent-orange-subtler', 'text-ds-text-accent-orange'],
    purple: ['bg-ds-accent-purple-subtler', 'text-ds-text-accent-purple'],
    teal: ['bg-ds-accent-teal-subtler', 'text-ds-text-accent-teal'],
    yellow: ['bg-ds-accent-yellow-subtler', 'text-ds-text-accent-yellow'],
  };

  let {
    icon: Icon,
    color,
    value,
    label = '',
    testId = undefined,
    importEnabled = undefined,
    assetCount = undefined,
    children = undefined,
  } = $props();
</script>

<div
  data-testid={testId}
  data-import-enabled={importEnabled}
  data-asset-count={assetCount}
  class="p-4 rounded-lg border border-ds-border bg-ds-surface-raised"
>
  <div class="flex items-center gap-3">
    <div
      class="w-10 h-10 rounded-lg flex items-center justify-center {TONE_CLASSES[color]?.[0] ?? TONE_CLASSES.blue[0]}"
    >
      <Icon class="w-5 h-5 {TONE_CLASSES[color]?.[1] ?? TONE_CLASSES.blue[1]}" />
    </div>
    <div>
      <p class="text-2xl font-medium text-ds-text">
        {value}
      </p>
      <p class="text-sm text-ds-text-subtle">
        {#if children}
          {@render children()}
        {:else}
          {label}
        {/if}
      </p>
    </div>
  </div>
</div>
