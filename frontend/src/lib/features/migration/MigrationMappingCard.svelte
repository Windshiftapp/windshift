<script>
  import ArrowRight from '@lucide/svelte/icons/arrow-right';
  import Badge from '../../components/Badge.svelte';
  import { t } from '../../stores/i18n.svelte.js';

  let {
    sourceLabel,
    itemCount,
    requiresMigration = false,
    dataTestId = undefined,
    note = '',
    children,
  } = $props();
</script>

<div class="rounded bg-ds-surface-raised p-4" data-testid={dataTestId}>
  <div class="flex items-center justify-between">
    <div class="flex-1">
      {#if note}
        <span class="text-xs mb-2 block text-ds-text-subtle">
          {note}
        </span>
      {/if}
      <div class="flex items-center space-x-3">
        <Badge variant="neutral" size="sm">
          {sourceLabel}
        </Badge>
        <ArrowRight size={16} class="text-ds-text-subtle" />
        {@render children()}
      </div>
      <p class="text-sm mt-2 text-ds-text-subtle">
        {itemCount} item{itemCount !== 1 ? 's' : ''}
        {#if requiresMigration}
          <span class="text-ds-text-warning"> - {t('migrationAssistant.requiresMigration')}</span>
        {/if}
      </p>
    </div>
  </div>
</div>
