<script>
  import Button from '../../components/Button.svelte';
  import MilkdownEditor from '../../editors/LazyMilkdownEditor.svelte';
  import { getDisplayString } from '../../utils/keyboardShortcuts.js';
  import { t } from '../../stores/i18n.svelte.js';

  let {
    content = $bindable(''),
    editor = $bindable(null),
    saving = false,
    shortcut,
    workspaceId = null,
    itemId = undefined,
    isPersonalWorkspace = false,
    allowImageUpload = true,
    uploadInternal = false,
    onkeydown,
    oncancel,
    onsave,
  } = $props();
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div onkeydown={onkeydown}>
  <MilkdownEditor
    bind:this={editor}
    bind:content
    placeholder={t('comments.editPlaceholder')}
    showToolbar={true}
    compact={true}
    {allowImageUpload}
    {uploadInternal}
    {workspaceId}
    {itemId}
    {isPersonalWorkspace}
  />
  <div class="flex items-center justify-between mt-3">
    <div class="text-xs text-ds-text-subtle">
      {t('common.pressEscapeToCancel')}
    </div>
    <div class="flex items-center space-x-2">
      <Button variant="secondary" size="small" onclick={oncancel} disabled={saving}>
        {t('common.cancel')}
      </Button>
      <Button
        variant="primary"
        size="small"
        onclick={onsave}
        disabled={saving || !content.trim()}
        keyboardHint={getDisplayString(shortcut)}
      >
        {saving ? t('common.saving') : t('common.save')}
      </Button>
    </div>
  </div>
</div>
