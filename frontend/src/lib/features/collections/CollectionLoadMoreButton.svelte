<script>
  import Button from '../../components/Button.svelte';
  import { t } from '../../stores/i18n.svelte.js';

  let { testId, disabled = false, loading = false, remainingCount = 0, onclick } = $props();
</script>

<div class="mt-6 text-center">
  <Button
    variant="context"
    dataTestid={testId}
    {disabled}
    {loading}
    {onclick}
  >
    {loading ? t('common.loading') : t('common.loadMore')}
    {#if !loading && remainingCount > 0}
      ({remainingCount} {t('common.remaining')})
    {/if}
  </Button>
</div>
