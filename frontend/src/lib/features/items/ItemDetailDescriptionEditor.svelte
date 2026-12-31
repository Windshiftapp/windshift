<script>
  import { onMount, untrack } from 'svelte';
  import AlertBox from '../../components/AlertBox.svelte';
  import Button from '../../components/Button.svelte';
  import PluginEditorHost from '../../editors/PluginEditorHost.svelte';
  import { t } from '../../stores/i18n.svelte.js';
  import { itemDrafts } from '../../stores/itemDrafts.js';
  import { getDisplayString, getShortcut, matchesShortcut } from '../../utils/keyboardShortcuts.js';

  let { item, initialValue, descriptionHint, saving, onImageInsert, onsave, oncancel } = $props();

  const itemId = untrack(() => item.id);
  const savedDraft = itemDrafts.get('description', itemId);
  const original = savedDraft?.original ?? untrack(() => initialValue ?? '');
  let draft = $state(savedDraft?.value ?? original);
  let editor = $state(null);
  const saveShortcut = getShortcut('description', 'save');
  const cancelShortcut = getShortcut('description', 'cancel');

  onMount(() => {
    editor?.focusEnd();
  });

  function saveDraft(value) {
    itemDrafts.set('description', itemId, value !== original ? { original, value } : null);
  }
  $effect(() => saveDraft(draft));

  export function insertImage(...args) {
    editor?.insertImage(...args);
  }

  function save() {
    if (saving) return;
    const value = editor?.getMarkdown({ preserveUnchanged: true }) ?? draft;
    if (value === original || value === (item.description ?? '')) {
      oncancel();
      return;
    }
    onsave(value);
  }

  function handleKeydown(event) {
    if (matchesShortcut(event, saveShortcut)) {
      event.preventDefault();
      save();
    } else if (matchesShortcut(event, cancelShortcut)) {
      event.preventDefault();
      event.stopPropagation();
      oncancel();
    }
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="space-y-3"
  onkeydown={handleKeydown}
  onfocusout={() => saveDraft(editor?.getMarkdown({ preserveUnchanged: true }) ?? draft)}
  data-testid="item-description-editor"
>
  <PluginEditorHost
    bind:this={editor}
    bind:content={draft}
    placeholder={descriptionHint || t('items.enterDescription')}
    showToolbar={true}
    itemId={item.id}
    entityType="item"
    entityId={item.id}
    workspaceId={item.workspace_id}
    {onImageInsert}
    editorProviders={true}
  />
  {#if (item.description ?? '') !== original}
    <AlertBox id="item-description-conflict" variant="warning" role="alert" message={t('items.descriptionChangedElsewhere')} />
  {/if}
  <div class="flex items-center gap-2">
    <Button variant="primary" onclick={save} disabled={saving} keyboardHint={getDisplayString(saveShortcut)} dataTestid="item-description-save">
      {t('common.save')}
    </Button>
    <Button variant="default" onclick={oncancel}>
      {t('common.cancel')}
    </Button>
  </div>
</div>
