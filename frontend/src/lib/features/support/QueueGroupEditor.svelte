<script>
  import Check from '@lucide/svelte/icons/check';
  import Input from '../../components/Input.svelte';
  import Textarea from '../../components/Textarea.svelte';
  import DialogFooter from '../../dialogs/DialogFooter.svelte';
  import Modal from '../../dialogs/Modal.svelte';
  import { t } from '../../stores/i18n.svelte.js';

  // Creates or edits a support queue group: a name, an optional colour shown
  // as a stripe in the panel, and an optional description.
  let { isOpen = $bindable(false), group = null, onsave = async () => {} } = $props();

  const COLORS = ['#2874bb', '#1f845a', '#e2b203', '#d94800', '#c9372c', '#ae4787', '#6e5dc6', '#626f86'];

  let name = $state('');
  let color = $state(null);
  let description = $state('');
  let saving = $state(false);
  let openedFor = $state(undefined);

  // Reset the form each time the dialog opens, for the group it edits.
  $effect(() => {
    if (!isOpen) {
      openedFor = undefined;
      return;
    }
    if (openedFor === group) return;
    openedFor = group;
    name = group?.name ?? '';
    color = group?.color ?? null;
    description = group?.description ?? '';
  });

  let canSave = $derived(name.trim().length > 0 && !saving);

  function close() {
    if (saving) return;
    isOpen = false;
  }

  async function save() {
    if (!canSave) return;
    saving = true;
    try {
      const saved = await onsave({
        name: name.trim(),
        color,
        description: description.trim() || null,
      });
      if (saved !== false) isOpen = false;
    } finally {
      saving = false;
    }
  }
</script>

<Modal bind:isOpen onclose={close} onSubmit={save} submitDisabled={!canSave} maxWidth="max-w-md">
  <div class="p-6" data-testid="support-queue-group-editor">
    <h2 class="text-lg mb-4" style="font-weight: var(--ds-weight-medium); color: var(--ds-text);">
      {group ? t('supportQueue.editGroup') : t('supportQueue.addGroup')}
    </h2>

    <label class="block text-sm mb-1" for="queue-group-name" style="color: var(--ds-text-subtle);">
      {t('supportQueue.groupNameLabel')}
    </label>
    <Input
      id="queue-group-name"
      dataTestid="queue-group-name"
      bind:value={name}
      placeholder={t('supportQueue.groupNamePlaceholder')}
      class="mb-4"
    />

    <span class="block text-sm mb-1" style="color: var(--ds-text-subtle);">{t('supportQueue.groupColorLabel')}</span>
    <div class="flex flex-wrap items-center gap-2 mb-4" role="radiogroup" aria-label={t('supportQueue.groupColorLabel')}>
      <button
        type="button"
        role="radio"
        aria-checked={color === null}
        class="swatch swatch--none"
        title={t('supportQueue.noColor')}
        aria-label={t('supportQueue.noColor')}
        data-testid="queue-group-color-none"
        onclick={() => (color = null)}
      >
        {#if color === null}<Check class="w-3.5 h-3.5" />{/if}
      </button>
      {#each COLORS as swatch (swatch)}
        <button
          type="button"
          role="radio"
          aria-checked={color === swatch}
          class="swatch"
          style="background-color: {swatch};"
          aria-label={swatch}
          data-testid={`queue-group-color-${swatch.slice(1)}`}
          onclick={() => (color = swatch)}
        >
          {#if color === swatch}<Check class="w-3.5 h-3.5" style="color: white;" />{/if}
        </button>
      {/each}
    </div>

    <label class="block text-sm mb-1" for="queue-group-description" style="color: var(--ds-text-subtle);">
      {t('supportQueue.descriptionLabel')}
    </label>
    <Textarea
      id="queue-group-description"
      data-testid="queue-group-description"
      bind:value={description}
      rows={2}
      placeholder={t('supportQueue.groupDescriptionPlaceholder')}
      class="mb-2"
    />

    <DialogFooter
      onCancel={close}
      onConfirm={save}
      confirmLabel={t('common.save')}
      cancelTestid="queue-group-cancel"
      confirmTestid="queue-group-save"
      disabled={!canSave}
      loading={saving}
      showKeyboardHint={true}
    />
  </div>
</Modal>

<style>
  .swatch {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 1.5rem;
    height: 1.5rem;
    border-radius: 9999px;
    box-shadow: 0 0 0 1px var(--ds-border);
  }

  .swatch[aria-checked='true'] {
    box-shadow:
      0 0 0 2px var(--ds-surface-raised),
      0 0 0 4px var(--ds-border-focused);
  }

  .swatch--none {
    color: var(--ds-text-subtle);
    background-color: var(--ds-surface);
  }
</style>
