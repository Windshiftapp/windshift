<script>
  import AlertBox from '../../components/AlertBox.svelte';
  import Button from '../../components/Button.svelte';
  import Modal from '../../dialogs/Modal.svelte';
  import ModalHeader from '../../dialogs/ModalHeader.svelte';
  import { t } from '../../stores/i18n.svelte.js';
  import { itemDetailStore } from '../../stores/itemDetailStore.svelte.js';
  import { errorToast, successToast } from '../../stores/toasts.svelte.js';

  let { itemId, previous, canEdit, onclose, onrestored } = $props();
  let restoring = $state(false);
  const current = itemDetailStore.item?.description ?? '';
  const changed = $derived((itemDetailStore.item?.description ?? '') !== current);
  const editing = $derived(itemDetailStore.editing.description.active);
  const disabled = $derived(
    !canEdit || restoring || itemDetailStore.saving || editing || changed ||
    itemDetailStore.item?.id !== itemId || current === previous
  );

  const diff = $derived.by(() => {
    const left = current.split(/(\s+)/);
    const right = previous.split(/(\s+)/);
    const limit = Math.min(left.length, right.length);
    let start = 0;
    let end = 0;
    while (start < limit && left[start] === right[start]) start++;
    while (end < limit - start && left.at(-1 - end) === right.at(-1 - end)) end++;
    return {
      prefix: left.slice(0, start).join(''),
      current: left.slice(start, left.length - end).join(''),
      previous: right.slice(start, right.length - end).join(''),
      suffix: left.slice(left.length - end).join(''),
    };
  });

  async function restore() {
    if (disabled) return;
    restoring = true;
    try {
      await itemDetailStore.saveField('description', previous);
    } catch (err) {
      errorToast(err?.message || t('errors.failedToSave'));
      restoring = false;
      return;
    }
    successToast(t('toast.saved'));
    onclose();
    void onrestored();
  }
</script>

<Modal isOpen {onclose} preventClose={restoring} maxWidth="max-w-4xl" maxHeight="85dvh" zIndexClass="z-[60]">
  <ModalHeader title={t('items.compareDescriptions')} {onclose} showCloseButton={!restoring} />
  <div class="grid sm:grid-cols-2 gap-4 p-6 overflow-y-auto text-sm text-ds-text">
    <section class="min-w-0">
      <h4 class="font-medium mb-2">{t('items.currentDescription')}</h4>
      {#if current}
        <div class="source" dir="auto" data-testid="item-history-current-description">{diff.prefix}<mark class="bg-ds-accent-red-subtle">{diff.current}</mark>{diff.suffix}</div>
      {:else}
        <span class="text-ds-text-subtle">{t('items.noDescription')}</span>
      {/if}
    </section>
    <section class="min-w-0">
      <h4 class="font-medium mb-2">{t('items.previousDescription')}</h4>
      <div class="source" dir="auto" data-testid="item-history-previous-description">{diff.prefix}<mark class="bg-ds-accent-green-subtle">{diff.previous}</mark>{diff.suffix}</div>
    </section>
  </div>
  <div class="border-t border-ds-border px-6 py-4 space-y-3">
    {#if changed && !restoring}
      <AlertBox variant="warning" message={t('items.descriptionComparisonStale')} />
    {:else if canEdit && editing}
      <AlertBox variant="info" message={t('items.descriptionDraftOpen')} />
    {/if}
    <div class="flex flex-wrap justify-end gap-2">
      <Button variant="ghost" onclick={onclose} disabled={restoring}>{t('common.close')}</Button>
      {#if canEdit}
        <Button
          variant="primary"
          {disabled}
          loading={restoring}
          onclick={restore}
          dataTestid="item-history-restore-description"
        >
          {t('items.restoreDescription')}
        </Button>
      {/if}
    </div>
  </div>
</Modal>

<style>
  .source {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  mark {
    color: inherit;
  }
</style>
