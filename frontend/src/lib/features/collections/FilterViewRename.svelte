<script>
  import Check from '@lucide/svelte/icons/check';
  import X from '@lucide/svelte/icons/x';
  import { t } from '../../stores/i18n.svelte.js';

  let {
    value = $bindable(''),
    testIdPrefix,
    id,
    maxlength,
    onsave,
    oncancel,
  } = $props();
</script>

<input
  data-testid={`${testIdPrefix}-rename-input-${id}`}
  type="text"
  bind:value
  {maxlength}
  class="min-w-0 flex-1 rounded border border-ds-border bg-ds-background-input px-2 py-1 text-sm text-ds-text"
/>
<button
  type="button"
  class="rounded p-1 text-ds-text-link"
  title={t('common.save')}
  aria-label={t('common.save')}
  data-testid={`${testIdPrefix}-rename-save-${id}`}
  onclick={onsave}
>
  <Check class="h-3.5 w-3.5" />
</button>
<button
  type="button"
  class="rounded p-1 text-ds-text-subtle"
  title={t('common.cancel')}
  aria-label={t('common.cancel')}
  onclick={oncancel}
>
  <X class="h-3.5 w-3.5" />
</button>
