<script>
  import FormField from '../components/FormField.svelte';
  import { onMount } from 'svelte';
  import { t } from '../stores/i18n.svelte.js';
  import { errorToast, successToast } from '../stores/toasts.svelte.js';
  import { currentRoute, navigate } from '../router.js';
  import { statuses, workflows as workflowsApi } from '../api/workflows.js';
  import { groups as groupsApi } from '../api/permissions.js';
  import { getUsers } from '../api/users.js';
  import { workspaceRoles } from '../api/workspaces.js';
  import { customFields } from '../api/configuration.js';
  import { approvalSets } from '../api/approvalSets.js';
  import { confirm } from '../composables/useConfirm.js';
  import Plus from '@lucide/svelte/icons/plus';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronUp from '@lucide/svelte/icons/chevron-up';
  import AlertTriangle from '@lucide/svelte/icons/alert-triangle';
  import Button from '../components/Button.svelte';
  import BackButton from '../components/BackButton.svelte';
  import SetDetailActions from './SetDetailActions.svelte';
  import Checkbox from '../components/Checkbox.svelte';
  import Radio from '../components/Radio.svelte';
  import Input from '../components/Input.svelte';
  import NativeSelect from '../components/NativeSelect.svelte';
  import Label from '../components/Label.svelte';
  import AlertBox from '../components/AlertBox.svelte';
  import WorkflowPicker from '../pickers/WorkflowPicker.svelte';
  import UserPicker from '../pickers/UserPicker.svelte';
  import BasePicker from '../pickers/BasePicker.svelte';
  import TransitionOverrideWarning from '../components/TransitionOverrideWarning.svelte';
  import { toHotkeyString } from '../utils/keyboardShortcuts.js';
  import { transitionFromLabel } from './transitionLabels.js';
  import { transitionsFromStatus } from './transitionSelection.js';
	import TextField from '../components/TextField.svelte';
	import TextareaField from '../components/TextareaField.svelte';

  // Vocabulary mirrored from internal/models/configuration.go.
  const STEP_MODES = [
    { id: 'sequential', name: 'Sequential' },
    { id: 'parallel', name: 'Parallel' },
  ];

  const QUORUM_MODES = [
    { id: 'any', name: 'Any (1 approver)' },
    { id: 'all', name: 'All approvers' },
    { id: 'count', name: 'Count (N approvers)' },
    { id: 'percent', name: 'Percent (% of pool)' },
  ];

  const REJECTION_POLICIES = [
    { id: 'any_rejection_fails', name: 'Any rejection fails' },
    { id: 'requires_quorum_to_fail', name: 'Requires quorum to fail' },
  ];

  const ON_LEAVE = [
    { id: 'use_substitute', name: 'Use substitute (default)' },
    { id: 'skip', name: 'Skip approver (escalate if pool empty)' },
    { id: 'keep', name: 'Keep approver (must respond)' },
  ];

  const ESCALATION_ACTIONS = [
    { id: '', name: 'Disabled' },
    { id: 'reassign', name: 'Reassign to target' },
    { id: 'skip_step', name: 'Skip the step (treat as approved)' },
    { id: 'auto_reject', name: 'Auto-reject the request' },
  ];

  const sourceOptions = $derived([
    { value: 'creator', label: t('approvalSets.approverSourceCreator') },
    { value: 'assignee', label: t('approvalSets.approverSourceAssignee') },
    { value: 'current_user', label: t('approvalSets.approverSourceCurrentUser') },
    { value: 'user', label: t('approvalSets.approverSourceUser') },
    { value: 'regular_field', label: t('approvalSets.approverSourceRegularField') },
    { value: 'custom_field', label: t('approvalSets.approverSourceCustomField') },
    { value: 'role', label: t('approvalSets.approverSourceRole') },
    { value: 'group', label: t('approvalSets.approverSourceGroup') },
  ]);

  let approvalSetId = $state(null);
  let isNewMode = $state(false);
  let loading = $state(true);
  let saving = $state(false);

  let workflows = $state([]);
  let statusesAll = $state([]);
  let groups = $state([]);
  let users = $state([]);
  let roles = $state([]);
  let userCustomFields = $state([]);
  let transitions = $state([]);

  const sourceDetails = $derived({
    user: { key: 'user_id', label: t('approvalSets.approverUser') },
    regular_field: {
      key: 'field_identifier',
      label: t('approvalSets.approverFieldIdentifier'),
      items: ['assignee_id', 'creator_id', 'reporter_id'].map(id => ({ id, name: id })),
    },
    custom_field: { key: 'field_id', label: t('approvalSets.approverFieldId'), items: userCustomFields },
    role: { key: 'role_id', label: t('approvalSets.approverRole'), items: roles },
    group: { key: 'group_id', label: t('approvalSets.approverGroup'), items: groups },
  });

  let formData = $state({
    name: '',
    description: '',
    workflow_id: null,
    set_statuses: [],
  });
  let originalFormData = $state('{}');
  const hasUnsavedChanges = $derived(JSON.stringify(formData) !== originalFormData);

  let expandedStatuses = $state(new Set());
  let expandedSteps = $state(new Set()); // keys: "<setStatusIdx>:<stepIdx>"

  $effect(() => {
    const id = $currentRoute.params?.id;
    if (id === 'new') {
      isNewMode = true;
      approvalSetId = null;
      resetForm();
      loading = false;
    } else if (id) {
      const newId = parseInt(id);
      if (newId && newId !== approvalSetId) {
        isNewMode = false;
        approvalSetId = newId;
        loadData();
      }
    }
  });

  onMount(loadReferenceData);

  function resetForm() {
    const data = { name: '', description: '', workflow_id: null, set_statuses: [] };
    formData = data;
    originalFormData = JSON.stringify(data);
    transitions = [];
    expandedStatuses = new Set();
    expandedSteps = new Set();
  }

  async function loadReferenceData() {
    try {
      const [wf, st, gr, us, rs, cf] = await Promise.all([
        workflowsApi.getAll().catch(() => []),
        statuses.getAll().catch(() => []),
        groupsApi.getAll().catch(() => []),
        getUsers().catch(() => []),
        workspaceRoles.getAll().catch(() => []),
        customFields.getAll().catch(() => []),
      ]);
      workflows = wf || [];
      statusesAll = st || [];
      groups = gr || [];
      users = us || [];
      roles = rs || [];
      userCustomFields = (cf?.data || cf || [])
        .filter(f => f.field_type === 'user' || f.field_type === 'multi_user')
        .map(f => ({ id: f.id, name: f.name }));
    } catch (error) {
      console.error('Failed to load reference data:', error);
    }
  }

  async function loadData() {
    if (!approvalSetId) {
      loading = false;
      return;
    }
    try {
      loading = true;
      const data = await approvalSets.get(approvalSetId);
      formData = {
        name: data.name || '',
        description: data.description || '',
        workflow_id: data.workflow_id || null,
        set_statuses: (data.set_statuses || []).map(ass => ({
          id: ass.id,
          status_id: ass.status_id,
          approve_transition_id: ass.approve_transition_id,
          deny_transition_id: ass.deny_transition_id,
          step_mode: ass.step_mode || 'sequential',
          steps: (ass.steps || []).map((s, i) => normalizeStep(s, i)),
        })),
      };
      originalFormData = JSON.stringify(formData);
      if (data.workflow_id) await loadTransitions(data.workflow_id);
    } catch (error) {
      console.error('Failed to load approval set:', error);
      errorToast(t('dialogs.alerts.failedToLoad', { error: error.message || JSON.stringify(error) }));
    } finally {
      loading = false;
    }
  }

  async function loadTransitions(workflowId) {
    if (!workflowId) {
      transitions = [];
      return;
    }
    try {
      transitions = (await workflowsApi.getTransitions(workflowId)) || [];
    } catch (error) {
      console.error('Failed to load transitions:', error);
      transitions = [];
    }
  }

  function normalizeStep(s, displayOrder) {
    return {
      id: s.id,
      display_order: s.display_order ?? displayOrder ?? 0,
      name: s.name || '',
      quorum_mode: s.quorum_mode || 'any',
      quorum_count: s.quorum_count ?? null,
      quorum_percent: s.quorum_percent ?? null,
      rejection_policy: s.rejection_policy || 'any_rejection_fails',
      approver_source: s.approver_source || 'assignee',
      approver_field_identifier: s.approver_field_identifier || '',
      approver_field_id: s.approver_field_id ?? null,
      approver_role_id: s.approver_role_id ?? null,
      approver_group_id: s.approver_group_id ?? null,
      approver_user_id: s.approver_user_id ?? null,
      allow_self_approval: !!s.allow_self_approval,
      on_leave_strategy: s.on_leave_strategy || 'use_substitute',
      escalation_after_hours: s.escalation_after_hours ?? null,
      escalation_action: s.escalation_action || '',
      escalation_target_source: s.escalation_target_source || '',
      escalation_target_field_identifier: s.escalation_target_field_identifier || '',
      escalation_target_field_id: s.escalation_target_field_id ?? null,
      escalation_target_role_id: s.escalation_target_role_id ?? null,
      escalation_target_group_id: s.escalation_target_group_id ?? null,
      escalation_target_user_id: s.escalation_target_user_id ?? null,
      max_escalations: s.max_escalations ?? null,
    };
  }

  async function handleWorkflowChange(workflow) {
    const newWorkflowId = workflow?.id || null;
    if (newWorkflowId === formData.workflow_id) return;
    if (formData.workflow_id && formData.set_statuses.length > 0) {
      const ok = await confirm({
        title: t('approvalSets.workflowLocked'),
        message: 'Changing the workflow will remove all configured statuses and steps. Continue?',
        confirmText: t('common.confirm'),
        cancelText: t('common.cancel'),
        variant: 'warning',
      });
      if (!ok) return;
    }
    formData.workflow_id = newWorkflowId;
    formData.set_statuses = [];
    expandedStatuses = new Set();
    expandedSteps = new Set();
    if (newWorkflowId) await loadTransitions(newWorkflowId);
    else transitions = [];
  }

  function statusName(id) {
    return statusesAll.find(s => s.id === id)?.name ?? '—';
  }

  function transitionLabel(tr) {
    if (!tr) return '—';
    return `${transitionFromLabel(tr)} → ${statusName(tr.to_status_id)}`;
  }

  function addSetStatus() {
    formData.set_statuses = [
      ...formData.set_statuses,
      {
        status_id: null,
        approve_transition_id: null,
        deny_transition_id: null,
        step_mode: 'sequential',
        steps: [newStep(0)],
      },
    ];
    expandedStatuses = new Set([...expandedStatuses, formData.set_statuses.length - 1]);
  }

  function removeSetStatus(idx) {
    formData.set_statuses = formData.set_statuses.filter((_, i) => i !== idx);
    const next = new Set(); for (const e of expandedStatuses) if (e !== idx) next.add(e > idx ? e - 1 : e);
    expandedStatuses = next;
  }

  function newStep(displayOrder) {
    return normalizeStep({ display_order: displayOrder, name: 'Approval', approver_source: 'assignee' }, displayOrder);
  }

  function clearSourceDetails(step, prefix) {
    for (const { key } of Object.values(sourceDetails)) {
      step[`${prefix}_${key}`] = key === 'field_identifier' ? '' : null;
    }
  }

  function sourceError(step, prefix, label) {
    const source = step[`${prefix}_source`];
    if (!source) return t('validation.requiredField', { field: label });
    if (source === 'current_user' && !step.allow_self_approval) return `${label}: ${t('approvalSets.selfApprovalRequired')}`;
    const detail = sourceDetails[source];
    if (!detail || step[`${prefix}_${detail.key}`]) return null;
    return `${label}: ${t('validation.requiredField', { field: detail.label })}`;
  }

  function syncEscalationFields(step) {
    if (step.escalation_action !== 'reassign') {
      step.escalation_target_source = '';
      clearSourceDetails(step, 'escalation_target');
      step.max_escalations = null;
    }
    if (!step.escalation_action) {
      step.escalation_after_hours = null;
    } else if (!step.escalation_after_hours || step.escalation_after_hours < 1) {
      step.escalation_after_hours = 24;
    }
  }

  function addStep(setIdx) {
    const s = formData.set_statuses[setIdx];
    s.steps = [...s.steps, newStep(s.steps.length)];
    formData.set_statuses[setIdx] = s;
  }

  function removeStep(setIdx, stepIdx) {
    const s = formData.set_statuses[setIdx];
    s.steps = s.steps.filter((_, i) => i !== stepIdx).map((step, i) => ({ ...step, display_order: i }));
    formData.set_statuses[setIdx] = s;
  }

  function toggleStatusExpand(idx) {
    const next = new Set(expandedStatuses);
    if (next.has(idx)) next.delete(idx); else next.add(idx);
    expandedStatuses = next;
  }

  function stepKey(setIdx, stepIdx) { return `${setIdx}:${stepIdx}`; }
  function toggleStepExpand(setIdx, stepIdx) {
    const k = stepKey(setIdx, stepIdx);
    const next = new Set(expandedSteps);
    if (next.has(k)) next.delete(k); else next.add(k);
    expandedSteps = next;
  }

  function validate() {
    if (!formData.name.trim()) return t('approvalSets.nameRequired');
    if (!formData.workflow_id) return t('approvalSets.workflowRequired');
    for (const [i, ass] of formData.set_statuses.entries()) {
      if (!ass.status_id) return `Approval status #${i + 1}: select a status.`;
      if (!ass.approve_transition_id || !ass.deny_transition_id)
        return `Approval status #${i + 1}: select approve and deny transitions.`;
      if (ass.approve_transition_id === ass.deny_transition_id)
        return t('approvalSets.transitionsMustDiffer');
      const allowedIDs = new Set(transitionsFromStatus(transitions, ass.status_id).map(tr => tr.id));
      if (!allowedIDs.has(ass.approve_transition_id) || !allowedIDs.has(ass.deny_transition_id))
        return t('approvalSets.transitionsMustExitStatus');
      if (ass.steps.length === 0)
        return `Approval status #${i + 1}: at least one step is required.`;
      for (const [j, step] of ass.steps.entries()) {
        if (!step.name.trim()) return `Step #${j + 1} of approval status #${i + 1}: ${t('approvalSets.stepNameRequired')}`;
        if (step.quorum_mode === 'count' && (!step.quorum_count || step.quorum_count < 1))
          return `Step #${j + 1}: count quorum requires count >= 1.`;
        if (step.quorum_mode === 'percent' && (!step.quorum_percent || step.quorum_percent < 1 || step.quorum_percent > 100))
          return `Step #${j + 1}: percent quorum must be 1..100.`;
        const approverError = sourceError(step, 'approver', t('approvalSets.approverSource'));
        if (approverError) return `${step.name} · ${approverError}`;
        if (step.escalation_action === 'reassign') {
          const targetError = sourceError(step, 'escalation_target', t('approvalSets.escalationTarget'));
          if (targetError) return `${step.name} · ${targetError}`;
        }
      }
    }
    return null;
  }

  async function save() {
    const err = validate();
    if (err) { errorToast(err); return; }

    saving = true;
    try {
      const payload = {
        name: formData.name,
        description: formData.description,
        workflow_id: formData.workflow_id,
        set_statuses: formData.set_statuses.map(ass => ({
          status_id: ass.status_id,
          approve_transition_id: ass.approve_transition_id,
          deny_transition_id: ass.deny_transition_id,
          step_mode: ass.step_mode,
          steps: ass.steps.map((s, i) => ({ ...s, display_order: i })),
        })),
      };

      if (isNewMode) {
        const created = await approvalSets.create(payload);
        successToast('Approval set created');
        navigate(`/admin/approval-sets/${created.id}`);
      } else {
        await approvalSets.update(approvalSetId, payload);
        await loadData();
        successToast('Approval set saved');
      }
    } catch (error) {
      console.error('Failed to save approval set:', error);
      errorToast(error.message || JSON.stringify(error));
    } finally {
      saving = false;
    }
  }

  function back() {
    navigate('/admin/approval-sets');
  }
</script>

{#snippet sourceFields(step, prefix, idx, sIdx)}
  {@const escalation = prefix === 'escalation_target'}
  {@const testId = escalation ? 'approval-escalation' : 'approval-approver'}
  {@const source = step[`${prefix}_source`]}
  {@const detail = sourceDetails[source]}
  <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
    <FormField class="mb-0" required label={t(escalation ? 'approvalSets.escalationTarget' : 'approvalSets.approverSource')}>
      <NativeSelect
        bind:value={step[`${prefix}_source`]}
        onchange={() => clearSourceDetails(step, prefix)}
        options={sourceOptions}
        placeholder={escalation ? '…' : ''}
        dataTestid={`${testId}-source-${idx}-${sIdx}`}
        size="small"
      />
    </FormField>
    {#if detail}
      {@const key = `${prefix}_${detail.key}`}
      <FormField class="mb-0" required label={detail.label}>
        {#if source === 'user'}
          <UserPicker bind:value={step[key]} {users} />
        {:else}
          <NativeSelect
            bind:value={step[key]}
            options={[{ value: source === 'regular_field' ? '' : null, label: '…' }, ...detail.items.map(item => ({ value: item.id, label: item.name }))]}
            dataTestid={`${testId}-value-${idx}-${sIdx}`}
            size="small"
          />
        {/if}
      </FormField>
    {/if}
  </div>
{/snippet}

<div class="flex-1 min-h-0 overflow-y-auto p-6" style="background-color: var(--ds-surface);" data-testid="approval-set-detail-scroll">
  <div class="max-w-5xl mx-auto">
  <div class="mb-4">
    <BackButton onclick={back} label={t('approvalSets.backToList')} />
  </div>

  {#if loading}
    <div class="text-center py-12" style="color: var(--ds-text-subtle);">{t('common.loading')}</div>
  {:else}
    <div class="mb-6">
      <h1 class="text-2xl font-medium mb-1" style="color: var(--ds-text);">
        {isNewMode ? t('approvalSets.new') : formData.name || '…'}
      </h1>
      <p class="text-sm" style="color: var(--ds-text-subtle);">{t('approvalSets.detailDesc')}</p>
    </div>

    <!-- General -->
    <section class="mb-8">
      <h2 class="text-lg font-medium mb-3" style="color: var(--ds-text);">{t('approvalSets.general')}</h2>
      <div class="space-y-4">
        <div>
          <TextField
            label={t('approvalSets.name')}
            required
            type="text"
            placeholder={t('approvalSets.namePlaceholder')}
            dataTestid="approval-set-name"
            size="small"
            bind:value={formData.name}
          />
        </div>
        <div>
          <TextareaField
            label={t('approvalSets.description')}
            placeholder={t('approvalSets.descriptionPlaceholder')}
            rows={2}
            bind:value={formData.description}
          />
        </div>
        <div>
          <Label required>{t('approvalSets.workflow')}</Label>
          {#if isNewMode}
            <WorkflowPicker
              items={workflows}
              value={formData.workflow_id}
              onSelect={handleWorkflowChange}
              dataTestid="approval-set-workflow"
            />
          {:else}
            <div class="text-sm py-2" style="color: var(--ds-text-subtle);">
              {workflows.find(w => w.id === formData.workflow_id)?.name ?? '—'}
              <span class="ml-2 text-xs">({t('approvalSets.workflowLocked')})</span>
            </div>
          {/if}
        </div>
      </div>
    </section>

    <!-- Approval statuses -->
    <section class="mb-8">
      <div class="flex items-center justify-between mb-2">
        <h2 class="text-lg font-medium" style="color: var(--ds-text);">{t('approvalSets.setStatuses')}</h2>
        <Button
          variant="default"
          size="small"
          icon={Plus}
          onclick={addSetStatus}
          disabled={!formData.workflow_id}
          keyboardHint="S"
          hotkeyConfig={{ key: toHotkeyString('approvalSets', 'addStatus'), guard: () => !!formData.workflow_id }}
          dataTestid="approval-set-add-status"
        >
          {t('approvalSets.addStatus')}
        </Button>
      </div>
      <p class="text-xs mb-4" style="color: var(--ds-text-subtle);">{t('approvalSets.setStatusesDesc')}</p>

      {#if formData.set_statuses.length === 0}
        <div class="border-2 border-dashed rounded p-6 text-center text-sm"
             style="border-color: var(--ds-border); color: var(--ds-text-subtle);">
          {t('migratedCopy.approvalSetDetail.noApprovalStatusesYet')}
        </div>
      {/if}

      <div class="space-y-3">
        {#each formData.set_statuses as ass, idx (idx)}
          {@const fromStatusTransitions = transitionsFromStatus(transitions, ass.status_id)}
          {@const isExpanded = expandedStatuses.has(idx)}
          <div class="border rounded" style="border-color: var(--ds-border); background: var(--ds-surface-raised);">
            <div class="flex items-center gap-2 pr-4">
            <button type="button"
                    data-testid="approval-status-{idx}"
                    class="ds-focus-ring flex-1 flex items-center justify-between p-4 text-left"
                    onclick={() => toggleStatusExpand(idx)}>
              <div class="flex items-center gap-3 min-w-0">
                {#if isExpanded}<ChevronUp class="w-4 h-4" />{:else}<ChevronDown class="w-4 h-4" />{/if}
                <div style="color: var(--ds-text);">
                  {ass.status_id ? statusName(ass.status_id) : 'Unconfigured status'}
                </div>
                <div class="text-xs" style="color: var(--ds-text-subtle);">
                  {ass.steps.length} {ass.steps.length === 1 ? 'step' : 'steps'} · {ass.step_mode}
                </div>
              </div>
            </button>
              <Button
                variant="danger-ghost"
                size="small"
                icon={Trash2}
                title={`${t('common.delete')}: ${statusName(ass.status_id) || idx + 1}`}
                onclick={(e) => { e.stopPropagation(); removeSetStatus(idx); }}
              ></Button>
            </div>

            {#if isExpanded}
              <div class="px-4 pb-4 space-y-4 border-t pt-4" style="border-color: var(--ds-border);">
                <div>
                  <FormField class="contents" requiredMark>
                  <Label required>{t('approvalSets.status')}</Label>
                  <BasePicker
                    items={statusesAll}
                    value={ass.status_id}
                    placeholder={t('approvalSets.selectStatus')}
                    getValue={(s) => s.id}
                    getLabel={(s) => s.name}
                    onSelect={(s) => {
                      if (s?.id === ass.status_id) return;
                      ass.status_id = s?.id || null;
                      ass.approve_transition_id = null;
                      ass.deny_transition_id = null;
                    }}
                  />
                  </FormField>
                </div>

                <div class="grid grid-cols-2 gap-3">
                  <div>
                    <FormField class="contents" requiredMark>
                    <Label required>{t('approvalSets.approveTransition')}</Label>
                    <BasePicker
                      items={fromStatusTransitions}
                      value={ass.approve_transition_id}
                      disabled={!ass.status_id}
                      placeholder={t('approvalSets.selectTransition')}
                      getValue={(tr) => tr.id}
                      getLabel={(tr) => transitionLabel(tr)}
                      onSelect={(tr) => ass.approve_transition_id = tr?.id || null}
                    />
                    </FormField>
                  </div>
                  <div>
                    <FormField class="contents" requiredMark>
                    <Label required>{t('approvalSets.denyTransition')}</Label>
                    <BasePicker
                      items={fromStatusTransitions}
                      value={ass.deny_transition_id}
                      disabled={!ass.status_id}
                      placeholder={t('approvalSets.selectTransition')}
                      getValue={(tr) => tr.id}
                      getLabel={(tr) => transitionLabel(tr)}
                      onSelect={(tr) => ass.deny_transition_id = tr?.id || null}
                    />
                    </FormField>
                  </div>
                </div>

                <!-- Override warnings: warn if the configured approve/deny transitions
                     already have conditions attached. The same warning shows on the
                     condition-set side too (perspective='condition'). -->
                {#if ass.approve_transition_id}
                  <TransitionOverrideWarning
                    transitionId={ass.approve_transition_id}
                    perspective="approval"
                    label={t('approvalSets.approveTransition')}
                  />
                {/if}
                {#if ass.deny_transition_id && ass.deny_transition_id !== ass.approve_transition_id}
                  <TransitionOverrideWarning
                    transitionId={ass.deny_transition_id}
                    perspective="approval"
                    label={t('approvalSets.denyTransition')}
                  />
                {/if}

                <div>
                  <Label>{t('approvalSets.stepMode')}</Label>
                  <div class="flex gap-3">
                    {#each STEP_MODES as mode}
                      <label class="flex items-start gap-2 text-sm cursor-pointer p-2 rounded border flex-1"
                             style="border-color: {ass.step_mode === mode.id ? 'var(--ds-border-bold)' : 'var(--ds-border)'};">
                        <Radio bind:groupValue={ass.step_mode} value={mode.id} class="mt-0.5" />
                        <div>
                          <div style="color: var(--ds-text);">{mode.name}</div>
                          <div class="text-xs" style="color: var(--ds-text-subtle);">
                            {mode.id === 'sequential' ? t('approvalSets.stepModeSequentialDesc') : t('approvalSets.stepModeParallelDesc')}
                          </div>
                        </div>
                      </label>
                    {/each}
                  </div>
                </div>

                <!-- Steps -->
                <div>
                  <div class="flex items-center justify-between mb-2">
                    <Label>{t('approvalSets.steps')}</Label>
                    <!-- shortcut-guard-exempt: pre-existing add-step button without a hotkey, surfaced (not introduced) by bounding the adjacent delete button; unrelated to the delete-button restyle -->
                    <Button variant="ghost" size="small" icon={Plus} onclick={() => addStep(idx)}>
                      {t('approvalSets.addStep')}
                    </Button>
                  </div>
                  <div class="space-y-2">
                    {#each ass.steps as step, sIdx (sIdx)}
                      {@const sk = stepKey(idx, sIdx)}
                      {@const stepExpanded = expandedSteps.has(sk)}
                      <div class="border rounded" style="border-color: var(--ds-border);">
                        <div class="flex items-center gap-2 pr-3">
                        <button type="button" class="ds-focus-ring flex-1 flex items-center justify-between p-3 text-left"
                                data-testid="approval-step-{idx}-{sIdx}"
                                onclick={() => toggleStepExpand(idx, sIdx)}>
                          <div class="flex items-center gap-2 min-w-0">
                            {#if stepExpanded}<ChevronUp class="w-4 h-4" />{:else}<ChevronDown class="w-4 h-4" />{/if}
                            <span style="color: var(--ds-text);">
                              {sIdx + 1}. {step.name || '(unnamed)'}
                            </span>
                            <span class="text-xs" style="color: var(--ds-text-subtle);">
                              {step.approver_source} · {step.quorum_mode}
                            </span>
                          </div>
                        </button>
                          <Button variant="danger-ghost" size="small" icon={Trash2} title={`${t('common.delete')}: ${step.name || sIdx + 1}`}
                                  onclick={(e) => { e.stopPropagation(); removeStep(idx, sIdx); }}></Button>
                        </div>

                        {#if stepExpanded}
                          <div class="p-3 border-t space-y-3" style="border-color: var(--ds-border);">
                            <div>
                              <TextField
                                label={t('approvalSets.stepName')}
                                required
                                type="text"
                                placeholder={t('approvalSets.stepNamePlaceholder')}
                                size="small"
                                bind:value={step.name}
                              />
                            </div>

                            <div class="grid grid-cols-2 gap-3">
                              <div>
                                <FormField class="contents">
                                <Label>{t('approvalSets.quorum')}</Label>
                                <NativeSelect
                                  bind:value={step.quorum_mode}
                                  options={QUORUM_MODES.map((mode) => ({ value: mode.id, label: mode.name }))}
                                  size="small"
                                />
                                </FormField>
                                {#if step.quorum_mode === 'count'}
                                  <Input
                                    type="number"
                                    min="1"
                                    class="mt-2"
                                    placeholder={t('approvalSets.quorumCountValue')}
                                    bind:value={step.quorum_count}
                                    size="small"
                                  />
                                  <p class="mt-1 text-xs text-ds-text-subtle">{t('approvalSets.fixedCountHelp')}</p>
                                {:else if step.quorum_mode === 'percent'}
                                  <Input
                                    type="number"
                                    min="1"
                                    max="100"
                                    class="mt-2"
                                    placeholder={t('approvalSets.quorumPercentValue')}
                                    bind:value={step.quorum_percent}
                                    size="small"
                                  />
                                {/if}
                              </div>
                              <div>
                                <FormField class="contents">
                                <Label>{t('approvalSets.rejectionPolicy')}</Label>
                                <NativeSelect
                                  bind:value={step.rejection_policy}
                                  options={REJECTION_POLICIES.map((policy) => ({ value: policy.id, label: policy.name }))}
                                  size="small"
                                />
                                </FormField>
                                {#if step.rejection_policy === 'requires_quorum_to_fail'}
                                  <p class="mt-1 text-xs text-ds-text-subtle">{t('approvalSets.splitVoteHelp')}</p>
                                {/if}
                              </div>
                            </div>

                            {@render sourceFields(step, 'approver', idx, sIdx)}

                            <Checkbox
                              bind:checked={step.allow_self_approval}
                              label={t('approvalSets.allowSelfApproval')}
                              size="small"
                            />

                            <div class="border rounded-md p-3" style="border-color: var(--ds-border); background: var(--ds-background-neutral);">
                              <div class="mb-3">
                                <div class="text-sm font-medium" style="color: var(--ds-text);">
                                  {t('approvalSets.fallbackTitle')}
                                </div>
                                <p class="text-xs mt-1" style="color: var(--ds-text-subtle);">
                                  {t('approvalSets.fallbackDesc')}
                                </p>
                              </div>

                              <!-- Step 1: on-leave rule -->
                              <div class="mb-3">
                                <div class="text-xs font-medium uppercase mb-2" style="color: var(--ds-text-subtle); letter-spacing: 0.04em;">
                                  1. {t('approvalSets.onLeave')}
                                </div>
                                <div class="space-y-1.5">
                                  {#each ON_LEAVE as ol}
                                    <label class="flex items-start gap-2 text-sm cursor-pointer p-2 rounded border"
                                           style="border-color: {step.on_leave_strategy === ol.id ? 'var(--ds-border-bold)' : 'var(--ds-border)'}; background: var(--ds-surface);">
                                      <Radio bind:groupValue={step.on_leave_strategy} value={ol.id} class="mt-0.5" />
                                      <div class="flex-1 min-w-0">
                                        <div style="color: var(--ds-text);">{ol.name}</div>
                                        {#if ol.id === 'use_substitute'}
                                          <div class="text-xs" style="color: var(--ds-text-subtle);">{t('approvalSets.onLeaveUseSubstituteDesc')}</div>
                                        {:else if ol.id === 'skip'}
                                          <div class="text-xs" style="color: var(--ds-text-subtle);">{t('approvalSets.onLeaveSkipDesc')}</div>
                                        {:else if ol.id === 'keep'}
                                          <div class="text-xs" style="color: var(--ds-text-subtle);">{t('approvalSets.onLeaveKeepDesc')}</div>
                                        {/if}
                                      </div>
                                    </label>
                                  {/each}
                                </div>
                              </div>

                              <!-- Step 2: escalation policy -->
                              <div>
                                <div class="text-xs font-medium uppercase mb-2" style="color: var(--ds-text-subtle); letter-spacing: 0.04em;">
                                  2. {t('approvalSets.escalation')}
                                </div>
                                <div class="space-y-1.5">
                                  {#each ESCALATION_ACTIONS as a}
                                    {@const isSelected = (step.escalation_action || '') === a.id}
                                    <label class="flex items-start gap-2 text-sm cursor-pointer p-2 rounded border"
                                           style="border-color: {isSelected ? 'var(--ds-border-bold)' : 'var(--ds-border)'}; background: var(--ds-surface);">
                                      <Radio bind:groupValue={step.escalation_action} value={a.id}
                                             dataTestid={`approval-escalation-${a.id || 'disabled'}-${idx}-${sIdx}`}
                                             onchange={() => syncEscalationFields(step)} class="mt-0.5" />
                                      <div class="flex-1 min-w-0">
                                        <div style="color: var(--ds-text);">{a.name}</div>
                                        {#if a.id === ''}
                                          <div class="text-xs" style="color: var(--ds-text-subtle);">{t('approvalSets.escalationDisabledDesc')}</div>
                                        {:else if a.id === 'reassign'}
                                          <div class="text-xs" style="color: var(--ds-text-subtle);">{t('approvalSets.escalationActionReassignDesc')}</div>
                                        {:else if a.id === 'skip_step'}
                                          <div class="text-xs" style="color: var(--ds-text-subtle);">{t('approvalSets.escalationActionSkipStepDesc')}</div>
                                        {:else if a.id === 'auto_reject'}
                                          <div class="text-xs" style="color: var(--ds-text-subtle);">{t('approvalSets.escalationActionAutoRejectDesc')}</div>
                                        {/if}
                                      </div>
                                    </label>
                                  {/each}
                                </div>

                                <!-- Per-action sub-config -->
                                {#if step.escalation_action && step.escalation_action !== ''}
                                  <div class="mt-3 pl-4 border-l-2 space-y-2" data-testid="approval-escalation-settings-{idx}-{sIdx}" style="border-color: var(--ds-border-bold);">
                                    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                                      <TextField
                                        label={t('approvalSets.escalationAfterHours')}
                                        type="number"
                                        min="1"
                                        placeholder="24"
                                        size="small"
                                        bind:value={step.escalation_after_hours}
                                      />
                                      {#if step.escalation_action === 'reassign'}
                                        <TextField
                                          label={t('approvalSets.maxEscalations')}
                                          type="number"
                                          min="1"
                                          placeholder="∞"
                                          size="small"
                                          bind:value={step.max_escalations}
                                        />
                                      {/if}
                                    </div>
                                    {#if step.escalation_action === 'reassign'}
                                      {@render sourceFields(step, 'escalation_target', idx, sIdx)}
                                      <p class="text-xs" style="color: var(--ds-text-subtle);">
                                        {t('approvalSets.chainedNote')}
                                      </p>
                                    {/if}
                                  </div>
                                {/if}
                              </div>

                              {#if step.escalation_action && step.on_leave_strategy !== 'keep'}
                                <AlertBox variant="info" size="sm" class="mt-3" message={t('approvalSets.fallbackConnector')} />
                              {/if}
                            </div>
                          </div>
                        {/if}
                      </div>
                    {/each}
                  </div>
                </div>
              </div>
            {/if}
          </div>
        {/each}
      </div>
    </section>

    <div class="flex justify-end gap-3">
      <SetDetailActions
        {hasUnsavedChanges}
        showUnsaved={false}
        {saving}
        onCancel={back}
        onSave={save}
        saveTestid="approval-set-save"
        saveHotkey={{ key: toHotkeyString('approvalSets', 'save'), guard: () => !saving && hasUnsavedChanges }}
      />
    </div>
  {/if}
  </div>
</div>
