<script>
  import { t } from '../../../stores/i18n.svelte.js';
  import MilkdownEditor from '../../../editors/LazyMilkdownEditor.svelte';
  import CopyButton from '../../../components/CopyButton.svelte';

  let { briefing = '', itemKey = '' } = $props();
</script>

<div class="space-y-3">
  <div class="flex items-center justify-between">
    <span class="text-xs px-2 py-1 rounded" style="background-color: var(--ds-background-neutral); color: var(--ds-text-subtle);">
      {itemKey}
    </span>
    <CopyButton getText={() => briefing} label={t('common.copy')} copiedLabel={t('toast.copied')} size="sm" title={t('migratedCopy.catchMeUpBriefing.copyBriefing')} />
  </div>

  <div class="prose-sm max-w-none text-sm leading-relaxed" style="color: var(--ds-text);">
    <MilkdownEditor content={briefing} readonly={true} showToolbar={false} compact={true} />
  </div>
</div>
