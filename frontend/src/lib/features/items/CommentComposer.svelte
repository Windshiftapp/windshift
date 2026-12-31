<script>
  import Avatar from '../../components/Avatar.svelte';
  import Button from '../../components/Button.svelte';
  import MilkdownEditor from '../../editors/LazyMilkdownEditor.svelte';
  import { authStore } from '../../stores/auth.svelte.js';
  import { getDisplayString } from '../../utils/keyboardShortcuts.js';
  import { t } from '../../stores/i18n.svelte.js';

  let {
    content = $bindable(''),
    editor = $bindable(null),
    submitting = false,
    shortcut,
    workspaceId = null,
    itemId = undefined,
    isPersonalWorkspace = false,
    allowImageUpload = true,
    uploadInternal = false,
    enablePageLinks = false,
    composerTestId = undefined,
    editorTestId,
    submitTestId,
    wrapperClass = '',
    onkeydown,
    onsubmit,
    leading = undefined,
    trailing = undefined,
  } = $props();
</script>

<div class="flex items-start space-x-3 {wrapperClass}">
  <div class="flex-shrink-0">
    <Avatar
      src={authStore.currentUser?.avatar_url}
      firstName={authStore.currentUser?.first_name}
      lastName={authStore.currentUser?.last_name}
      size="sm"
      variant="blue"
    />
  </div>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="flex-1 min-w-0" onkeydown={onkeydown}>
    <!-- svelte-ignore a11y_click_events_have_key_events a11y_no_static_element_interactions -->
    <div data-testid={editorTestId} onclick={() => editor?.focus()}>
      <MilkdownEditor
        bind:this={editor}
        bind:content
        placeholder={t('comments.writePlaceholder')}
        showToolbar={true}
        hideToolbarUntilFocus={true}
        compact={true}
        testId={composerTestId}
        {allowImageUpload}
        {uploadInternal}
        {enablePageLinks}
        {workspaceId}
        {itemId}
        {isPersonalWorkspace}
      />
    </div>
    <div class="flex items-center justify-between mt-3">
      <div class="flex items-center gap-4">
        {@render leading?.()}
        <div class="text-xs text-ds-text-subtle">
          {t('comments.markdownSupported')}
        </div>
        {@render trailing?.()}
      </div>
      <!-- shortcut-guard-exempt: Cmd/Ctrl+Enter is handled by the form-scoped onkeydown handler. -->
      <Button
        variant="primary"
        size="small"
        dataTestid={submitTestId}
        onclick={onsubmit}
        disabled={submitting || !content.trim()}
        keyboardHint={getDisplayString(shortcut)}
      >
        {submitting ? t('comments.posting') : t('comments.comment')}
      </Button>
    </div>
  </div>
</div>
