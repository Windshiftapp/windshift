<script>
  import { onMount } from 'svelte';
  import { escalationPolicies } from '../api/oncall.js';
  import { teams } from '../api/teams.js';
  import { t } from '../stores/i18n.svelte.js';
  import { errorToast, successToast } from '../stores/toasts.svelte.js';
  import Modal from '../dialogs/Modal.svelte';
  import ModalHeader from '../dialogs/ModalHeader.svelte';
  import DialogFooter from '../dialogs/DialogFooter.svelte';
  import Input from '../components/Input.svelte';
  import Textarea from '../components/Textarea.svelte';
  import Select from '../components/Select.svelte';
  import Checkbox from '../components/Checkbox.svelte';
  import Button from '../components/Button.svelte';
  import IconPlus from '@tabler/icons-svelte-runes/icons/plus';
  import IconTrash from '@tabler/icons-svelte-runes/icons/trash';

  let { team, policy = null, schedules = [], onSaved, onCancel } = $props();

  let members = $state([]);
  let busy = $state(false);

  function defaultNotification() {
    return { notification_type: 'in_app', delay_minutes: 0, repeat_count: 1, repeat_interval_minutes: null };
  }

  function defaultRule(index) {
    const schedule = schedules[0];
    return {
      step_order: index,
      escalation_delay_minutes: 15,
      target_type: schedule ? 'on_call_schedule' : 'team',
      target_id: schedule ? schedule.id : team.id,
      notification_rules: [defaultNotification()],
    };
  }

  function initialRules(source = policy) {
    const rules = (source?.rules || []).slice().sort((a, b) => a.step_order - b.step_order);
    if (rules.length === 0) return [defaultRule(0)];
    return rules.map((rule, index) => ({
      step_order: index,
      escalation_delay_minutes: rule.escalation_delay_minutes ?? 0,
      target_type: rule.target_type || 'team',
      target_id: rule.target_id || team.id,
      notification_rules: (rule.notification_rules || []).length
        ? rule.notification_rules.map((nr) => ({
            notification_type: nr.notification_type || 'in_app',
            delay_minutes: nr.delay_minutes ?? 0,
            repeat_count: nr.repeat_count ?? 1,
            repeat_interval_minutes: nr.repeat_interval_minutes ?? null,
          }))
        : [defaultNotification()],
    }));
  }

  let formData = $state({
    name: policy?.name || '',
    description: policy?.description || '',
    repeat_count: policy?.repeat_count ?? 1,
    is_active: policy?.is_active ?? true,
  });
  // svelte-ignore state_referenced_locally
  let rules = $state(initialRules());

  onMount(async () => {
    const [resolvedMembers, loadedPolicy] = await Promise.all([
      teams.getResolvedMembers(team.id).catch(() => []),
      policy?.id ? escalationPolicies.get(policy.id).catch(() => null) : Promise.resolve(null),
    ]);
    members = (resolvedMembers || []).filter((member) => member.is_active !== false);
    if (loadedPolicy) {
      formData = {
        name: loadedPolicy.name || '',
        description: loadedPolicy.description || '',
        repeat_count: loadedPolicy.repeat_count ?? 1,
        is_active: loadedPolicy.is_active ?? true,
      };
      rules = initialRules(loadedPolicy);
    }
  });

  const targetTypeOptions = $derived([
    { value: 'on_call_schedule', label: t('teams.oncall.targetSchedule') },
    { value: 'team', label: t('teams.oncall.targetTeam') },
    { value: 'user', label: t('teams.oncall.targetUser') },
  ]);

  const notificationTypeOptions = $derived([
    { value: 'in_app', label: t('teams.oncall.notifyInApp') },
    { value: 'email', label: t('teams.oncall.notifyEmail') },
    { value: 'webhook', label: t('teams.oncall.notifyWebhook') },
  ]);

  function targetOptions(type) {
    if (type === 'team') return [{ value: team.id, label: team.name }];
    if (type === 'on_call_schedule') {
      return schedules.map((schedule) => ({ value: schedule.id, label: schedule.name }));
    }
    return members.map((member) => ({ value: member.user_id, label: member.user_name }));
  }

  function onTargetTypeChange(rule, type) {
    rule.target_type = type;
    const options = targetOptions(type);
    rule.target_id = options[0]?.value ?? 0;
  }

  function addRule() {
    rules = [...rules, defaultRule(rules.length)];
  }

  function removeRule(index) {
    rules = rules
      .filter((_, i) => i !== index)
      .map((rule, i) => ({ ...rule, step_order: i }));
  }

  function addNotification(rule) {
    rule.notification_rules = [...rule.notification_rules, defaultNotification()];
    rules = [...rules];
  }

  function removeNotification(rule, index) {
    rule.notification_rules = rule.notification_rules.filter((_, i) => i !== index);
    rules = [...rules];
  }

  async function save() {
    if (!formData.name?.trim()) {
      errorToast(t('teams.oncall.policyNameRequired'));
      return;
    }
    busy = true;
    try {
      const payload = {
        name: formData.name.trim(),
        description: formData.description || '',
        repeat_count: Number(formData.repeat_count) || 1,
        is_active: formData.is_active,
      };
      let policyId = policy?.id;
      let createdPolicyId = null;
      if (policyId) {
        await escalationPolicies.update(policyId, payload);
      } else {
        const created = await escalationPolicies.createForTeam(team.id, payload);
        policyId = created.id;
        createdPolicyId = policyId;
      }
      try {
        await escalationPolicies.setRules(
          policyId,
          rules.map((rule, index) => ({
            step_order: index,
            escalation_delay_minutes: Number(rule.escalation_delay_minutes) || 0,
            target_type: rule.target_type,
            target_id: Number(rule.target_id) || 0,
            notification_rules: (rule.notification_rules || []).map((nr) => ({
              notification_type: nr.notification_type,
              delay_minutes: Number(nr.delay_minutes) || 0,
              repeat_count: Number(nr.repeat_count) || 1,
              repeat_interval_minutes:
                nr.repeat_interval_minutes === null || nr.repeat_interval_minutes === ''
                  ? null
                  : Number(nr.repeat_interval_minutes) || 0,
            })),
          }))
        );
      } catch (rulesErr) {
        if (createdPolicyId) {
          await escalationPolicies.delete(createdPolicyId).catch(() => {});
        }
        throw rulesErr;
      }
      successToast(policyId === policy?.id ? t('teams.oncall.policyUpdated') : t('teams.oncall.policyCreated'));
      onSaved?.();
    } catch (err) {
      errorToast(err.message || t('teams.oncall.failedToSavePolicy'));
    } finally {
      busy = false;
    }
  }
</script>

<Modal isOpen={true} onclose={onCancel} onSubmit={save} submitDisabled={busy} maxWidth="max-w-3xl">
  <ModalHeader
    title={policy ? t('teams.oncall.editPolicy') : t('teams.oncall.createPolicy')}
    onClose={onCancel}
  />
  <div class="px-6 py-4 max-h-[70vh] overflow-y-auto space-y-4">
    <div class="grid grid-cols-2 gap-4">
      <div>
        <label for="policy-name" class="block text-sm text-ds-text">{t('teams.oncall.name')}</label>
        <Input id="policy-name" dataTestid="policy-name" bind:value={formData.name} required />
      </div>
      <div>
        <label for="policy-repeat-count" class="block text-sm text-ds-text">{t('teams.oncall.repeatPasses')}</label>
        <Input id="policy-repeat-count" dataTestid="policy-repeat-count" type="number" min="1" max="100" bind:value={formData.repeat_count} />
      </div>
      <div class="col-span-2">
        <label for="policy-description" class="block text-sm text-ds-text">{t('teams.descriptionOptional')}</label>
        <Textarea id="policy-description" bind:value={formData.description} rows={2} />
      </div>
    </div>
    <Checkbox id="policy-active" bind:checked={formData.is_active} label={t('teams.oncall.policyActive')} size="small" />

    <div class="flex items-center justify-between">
      <h4 class="text-sm text-ds-text">{t('teams.oncall.escalationSteps')}</h4>
      <Button variant="ghost" size="sm" icon={IconPlus} onclick={addRule} dataTestid="policy-rule-add">
        {t('teams.oncall.addStep')}
      </Button>
    </div>

    {#if rules.length === 0}
      <div class="text-sm text-ds-text-subtle">{t('teams.oncall.noSteps')}</div>
    {:else}
      <div class="space-y-3">
        {#each rules as rule, index (index)}
          <div class="rounded border p-3 space-y-3 border-ds-border" data-testid="policy-rule-row">
            <div class="flex items-center justify-between gap-2">
              <span class="text-sm font-medium text-ds-text">{t('teams.oncall.step')} {index + 1}</span>
              <Button variant="ghost" size="sm" icon={IconTrash} onclick={() => removeRule(index)} dataTestid="policy-rule-delete">
                {t('common.remove')}
              </Button>
            </div>
            <div class="grid grid-cols-3 gap-3">
              <div>
                <label for={`rule-delay-${index}`} class="block text-xs text-ds-text-subtle">{t('teams.oncall.delayMinutes')}</label>
                <Input id={`rule-delay-${index}`} dataTestid={`policy-rule-delay-${index}`} type="number" min="0" bind:value={rule.escalation_delay_minutes} />
              </div>
              <div>
                <label for={`rule-target-type-${index}`} class="block text-xs text-ds-text-subtle">{t('teams.oncall.targetType')}</label>
                <Select
                  id={`rule-target-type-${index}`}
                  dataTestid={`policy-rule-target-type-${index}`}
                  value={rule.target_type}
                  options={targetTypeOptions}
                  onchange={(value) => onTargetTypeChange(rule, value)}
                />
              </div>
              <div>
                <label for={`rule-target-${index}`} class="block text-xs text-ds-text-subtle">{t('teams.oncall.target')}</label>
                <Select
                  id={`rule-target-${index}`}
                  dataTestid={`policy-rule-target-${index}`}
                  bind:value={rule.target_id}
                  options={targetOptions(rule.target_type)}
                />
              </div>
            </div>

            <div class="space-y-2">
              <div class="flex items-center justify-between">
                <span class="text-xs text-ds-text-subtle">{t('teams.oncall.notifications')}</span>
                <Button variant="ghost" size="sm" icon={IconPlus} onclick={() => addNotification(rule)} dataTestid={`policy-notify-add-${index}`}>
                  {t('teams.oncall.addNotification')}
                </Button>
              </div>
              {#each rule.notification_rules as nr, notifyIndex (notifyIndex)}
                <div class="grid grid-cols-5 gap-2 items-end" data-testid="policy-notification-row">
                  <div>
                    <label for={`notify-type-${index}-${notifyIndex}`} class="block text-xs text-ds-text-subtle">{t('teams.oncall.channel')}</label>
                    <Select
                      id={`notify-type-${index}-${notifyIndex}`}
                      dataTestid={`policy-notify-type-${index}-${notifyIndex}`}
                      bind:value={nr.notification_type}
                      options={notificationTypeOptions}
                    />
                  </div>
                  <div>
                    <label for={`notify-delay-${index}-${notifyIndex}`} class="block text-xs text-ds-text-subtle">{t('teams.oncall.delayMinutes')}</label>
                    <Input id={`notify-delay-${index}-${notifyIndex}`} type="number" min="0" bind:value={nr.delay_minutes} />
                  </div>
                  <div>
                    <label for={`notify-repeat-${index}-${notifyIndex}`} class="block text-xs text-ds-text-subtle">{t('teams.oncall.repeatCount')}</label>
                    <Input id={`notify-repeat-${index}-${notifyIndex}`} type="number" min="1" max="100" bind:value={nr.repeat_count} />
                  </div>
                  <div>
                    <label for={`notify-interval-${index}-${notifyIndex}`} class="block text-xs text-ds-text-subtle">{t('teams.oncall.repeatInterval')}</label>
                    <Input id={`notify-interval-${index}-${notifyIndex}`} type="number" min="0" bind:value={nr.repeat_interval_minutes} />
                  </div>
                  <Button variant="ghost" size="sm" icon={IconTrash} onclick={() => removeNotification(rule, notifyIndex)}>
                    {t('common.remove')}
                  </Button>
                </div>
              {/each}
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </div>
  <DialogFooter
    confirmLabel={policy ? t('common.save') : t('teams.oncall.createPolicy')}
    onCancel={onCancel}
    onConfirm={save}
    showKeyboardHint
    confirmTestid="policy-save"
  />
</Modal>
