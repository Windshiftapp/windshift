<script>
  import Pencil from '@lucide/svelte/icons/pencil';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import { t } from '../../stores/i18n.svelte.js';

  let { onedit, ondelete, testIdPrefix, actionsTestId = undefined } = $props();
</script>

<div
  class="flex items-center space-x-1 opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 pointer-coarse:opacity-100 transition-opacity"
  data-testid={actionsTestId}
>
  <button
    type="button"
    onclick={onedit}
    data-testid={`${testIdPrefix}-edit`}
    class="text-[var(--ds-text-subtlest)] hover:text-[var(--ds-interactive)] transition-colors"
    title={t('comments.editComment')}
    aria-label={t('comments.editComment')}
  >
    <Pencil class="w-4 h-4" />
  </button>
  <button
    type="button"
    onclick={ondelete}
    data-testid={`${testIdPrefix}-delete`}
    class="text-[var(--ds-text-subtlest)] hover:text-[var(--ds-danger)] transition-colors"
    title={t('comments.deleteComment')}
    aria-label={t('comments.deleteComment')}
  >
    <Trash2 class="w-4 h-4" />
  </button>
</div>
