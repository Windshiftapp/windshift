<script>
  import CheckSquare from '@lucide/svelte/icons/square-check';
  import { t } from '../../stores/i18n.svelte.js';

  let { segment, selection, testId } = $props();
</script>

<button
  type="button"
  class={segment}
  data-active={selection.selectionMode}
  aria-pressed={selection.selectionMode}
  title={t('collections.selectItems')}
  onclick={selection.toggleSelectionMode}
  data-testid={testId}
>
  <CheckSquare class="w-4 h-4" />
  {t('common.select')}
</button>
