<script>
  import { t } from '../../stores/i18n.svelte.js';
  import { canChangePlanningScope } from '../../utils/planningScope.js';
  import Modal from '../../dialogs/Modal.svelte';
  import ModalHeader from '../../dialogs/ModalHeader.svelte';
  import DialogFooter from '../../dialogs/DialogFooter.svelte';
  import MilestoneFormBody from './MilestoneFormBody.svelte';

  let {
    isOpen = $bindable(false),
    formData = $bindable({
      name: '',
      description: '',
      target_date: '',
      status: 'planning',
      category_id: null,
      is_global: true,
      workspace_id: null
    }),
    editingMilestone = null,
    isGlobalView = false,
    workspaceId = null,
    canManageGlobal = false,
    canManageWorkspace = false,
    saving = false,
    zIndexClass = 'z-[70]',
    onclose = null,
    onSubmit = null
  } = $props();

  const statusOptions = $derived([
    { value: 'planning', label: t('milestones.status.planning') },
    { value: 'in-progress', label: t('milestones.status.inProgress') },
    { value: 'completed', label: t('milestones.status.completed') },
    { value: 'cancelled', label: t('milestones.status.cancelled') }
  ]);

  const canToggleScope = $derived(
    !isGlobalView &&
      canManageGlobal &&
      canManageWorkspace &&
      canChangePlanningScope(canManageGlobal, editingMilestone)
  );

  function toggleScope() {
    const nextIsGlobal = !formData.is_global;
    formData = {
      ...formData,
      is_global: nextIsGlobal,
      workspace_id: nextIsGlobal ? null : (workspaceId ? parseInt(workspaceId, 10) : null)
    };
  }

  function close() {
    isOpen = false;
    onclose?.();
  }

  function submit() {
    if (saving || !formData.name.trim()) return;
    onSubmit?.();
  }
</script>

<Modal
  {isOpen}
  onclose={close}
  onSubmit={submit}
  submitDisabled={saving || !formData.name.trim()}
  maxWidth="max-w-2xl"
  {zIndexClass}
  dataTestid="milestone-form-dialog"
>
  {#snippet children(submitHint)}
    <ModalHeader title={editingMilestone ? t('common.edit') : t('common.create')} showCloseButton={false} />

    <MilestoneFormBody
      {formData}
      {statusOptions}
      dateTestId="milestone-target-date"
      statusPickerId="milestone-status-picker"
      showScopeSwitch={!isGlobalView && canManageGlobal}
      {canToggleScope}
      onToggleScope={toggleScope}
      onsubmit={submit}
    />

    <DialogFooter
      onCancel={close}
      onConfirm={submit}
      confirmLabel={editingMilestone ? t('common.update') : t('common.create')}
      disabled={!formData.name.trim()}
      loading={saving}
      showKeyboardHint={true}
      confirmKeyboardHint={submitHint}
    />
  {/snippet}
</Modal>
