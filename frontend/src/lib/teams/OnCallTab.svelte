<script>
  import { onMount } from 'svelte';
  import IconPlus from '@tabler/icons-svelte-runes/icons/plus';
  import IconBellRinging from '@tabler/icons-svelte-runes/icons/bell-ringing';
  import IconCircle from '@tabler/icons-svelte-runes/icons/circle';
  import IconEdit from '@tabler/icons-svelte-runes/icons/edit';
  import IconTrash from '@tabler/icons-svelte-runes/icons/trash';
  import IconArrowRight from '@tabler/icons-svelte-runes/icons/arrow-right';
  import { onCallSchedules, escalationPolicies } from '../api/oncall.js';
  import { itemIncidents } from '../api/incidents.js';
  import Siren from '@lucide/svelte/icons/siren';
  import { t } from '../stores/i18n.svelte.js';
  import { confirm } from '../composables/useConfirm.js';
  import { errorToast, successToast } from '../stores/toasts.svelte.js';
  import { toHotkeyString } from '../utils/keyboardShortcuts.js';
  import Button from '../components/Button.svelte';
  import Card from '../components/Card.svelte';
  import Lozenge from '../components/Lozenge.svelte';
  import EmptyState from '../components/EmptyState.svelte';
  import AlertBox from '../components/AlertBox.svelte';
  import ScheduleEditor from './ScheduleEditor.svelte';
  import LayerEditor from './LayerEditor.svelte';
  import OverrideEditor from './OverrideEditor.svelte';
  import EscalationPolicyEditor from './EscalationPolicyEditor.svelte';
  import { loadTeamOnCallOverview } from './onCallOverviewData.js';
  import { formatAuthenticatedDateTime } from '../utils/authenticatedDateFormatter.js';

  let { team, canEdit } = $props();

  let schedules = $state([]);
  let currentByScheduleId = $state(new Map());
  let policies = $state([]);
  let incidents = $state([]);
  let loading = $state(false);
  let error = $state('');

  let showScheduleEditor = $state(false);
  let editingSchedule = $state(null);
  let showOverrideEditor = $state(false);
  let overrideScheduleId = $state(null);
  let expandedScheduleId = $state(null);
  let showPolicyEditor = $state(false);
  let editingPolicy = $state(null);

  async function loadSchedules() {
    loading = true;
    try {
      const [overview, loadedPolicies, loadedIncidents] = await Promise.all([
        loadTeamOnCallOverview(team.id),
        escalationPolicies.listForTeam(team.id).catch(() => []),
        itemIncidents.list({ status: 'active' }).catch(() => []),
      ]);
      schedules = overview.schedules;
      currentByScheduleId = overview.currentByScheduleId;
      policies = Array.isArray(loadedPolicies) ? loadedPolicies : [];
      incidents = (Array.isArray(loadedIncidents) ? loadedIncidents : []).filter(
        (incident) => incident.team_id === team.id
      );
      error = '';
    } catch (err) {
      error = err.message || t('teams.oncall.failedToLoad');
    } finally {
      loading = false;
    }
  }

  function startCreatePolicy() {
    editingPolicy = null;
    showPolicyEditor = true;
  }

  function startEditPolicy(policy) {
    editingPolicy = policy;
    showPolicyEditor = true;
  }

  async function deletePolicy(policy) {
    const confirmed = await confirm({
      title: t('common.delete'),
      message: t('teams.oncall.confirmDeletePolicy', { name: policy.name }),
      confirmText: t('common.delete'),
      cancelText: t('common.cancel'),
      variant: 'danger',
    });
    if (!confirmed) return;
    try {
      await escalationPolicies.delete(policy.id);
      successToast(t('teams.oncall.policyDeleted'));
      await loadSchedules();
    } catch (err) {
      errorToast(err.message || t('teams.oncall.failedToDeletePolicy'));
    }
  }

  async function onPolicySaved() {
    showPolicyEditor = false;
    editingPolicy = null;
    await loadSchedules();
  }

  async function runIncidentAction(incident, action, successKey) {
    try {
      await itemIncidents[action](incident.item_id);
      successToast(t(successKey));
      await loadSchedules();
    } catch (err) {
      errorToast(err.message || t('items.incidentActionFailed'));
    }
  }

  function startCreate() {
    editingSchedule = null;
    showScheduleEditor = true;
  }

  function startEdit(schedule) {
    editingSchedule = schedule;
    showScheduleEditor = true;
  }

  async function deleteSchedule(schedule) {
    const confirmed = await confirm({
      title: t('common.delete'),
      message: t('teams.oncall.confirmDeleteSchedule', { name: schedule.name }),
      confirmText: t('common.delete'),
      cancelText: t('common.cancel'),
      variant: 'danger',
    });
    if (!confirmed) return;
    try {
      await onCallSchedules.delete(schedule.id);
      successToast(t('teams.oncall.scheduleDeleted'));
      await loadSchedules();
    } catch (err) {
      errorToast(err.message || t('teams.oncall.failedToDeleteSchedule'));
    }
  }

  function openOverrideEditor(scheduleId) {
    overrideScheduleId = scheduleId;
    showOverrideEditor = true;
  }

  function formatOverrideTime(value) {
    if (!value) return '';
    return formatAuthenticatedDateTime(value);
  }

  async function deleteOverride(scheduleId, override) {
    const confirmed = await confirm({
      title: t('common.remove'),
      message: t('teams.oncall.confirmDeleteOverride'),
      confirmText: t('common.remove'),
      cancelText: t('common.cancel'),
      variant: 'danger',
    });
    if (!confirmed) return;
    try {
      await onCallSchedules.deleteOverride(scheduleId, override.id);
      successToast(t('teams.oncall.overrideDeleted'));
      await loadSchedules();
    } catch (err) {
      errorToast(err.message || t('teams.oncall.failedToDeleteOverride'));
    }
  }

  async function onScheduleSaved() {
    showScheduleEditor = false;
    editingSchedule = null;
    await loadSchedules();
  }

  async function onLayersChanged() {
    await loadSchedules();
  }

  async function onOverrideCreated() {
    showOverrideEditor = false;
    overrideScheduleId = null;
    await loadSchedules();
  }

  onMount(() => {
    loadSchedules();
  });
</script>

<div class="space-y-6" data-testid="on-call-tab" data-ready={!loading}>
  <div class="flex items-center justify-between">
    <h3 class="text-base text-ds-text">
      {t('teams.oncall.schedules')}
    </h3>
    {#if canEdit}
      <Button
        variant="primary"
        size="sm"
        icon={IconPlus}
        onclick={startCreate}
        keyboardHint="A"
        hotkeyConfig={{
          key: toHotkeyString('teamsOnCall', 'addSchedule'),
          guard: () => !showScheduleEditor && !showOverrideEditor,
        }}
        dataTestid="add-schedule"
      >
        {t('teams.oncall.addSchedule')}
      </Button>
    {/if}
  </div>

  {#if error}
    <AlertBox message={error} />
  {/if}

  <div class="space-y-3" data-testid="on-call-incidents">
    <h3 class="text-base text-ds-text">
      {t('teams.oncall.activeIncidents')}
    </h3>
    {#if incidents.length === 0}
      <div class="text-sm text-ds-text-subtle">{t('teams.oncall.noActiveIncidents')}</div>
    {:else}
      <div class="space-y-2">
        {#each incidents as incident (incident.id)}
          <Card>
            <div class="p-3 flex items-center justify-between gap-3" data-testid="on-call-incident-row" data-incident-id={incident.id}>
              <div class="min-w-0">
                <div class="flex items-center gap-2">
                  <Siren class="w-4 h-4 text-ds-text-danger" />
                  <span class="text-sm font-medium text-ds-text">{incident.item_key} · {incident.item_title}</span>
                  <Lozenge
                    color={incident.status === 'triggered' ? 'red' : 'amber'}
                    text={incident.status === 'triggered' ? t('items.incidentTriggered') : t('items.incidentAcknowledged')}
                  />
                </div>
                <div class="text-xs mt-1 text-ds-text-subtle">
                  {incident.policy_name || t('items.incidentPolicy')} · {formatOverrideTime(incident.triggered_at)}
                </div>
              </div>
              {#if incident.can_respond}
                <div class="flex items-center gap-2">
                  {#if incident.status === 'triggered'}
                    <Button
                      variant="primary"
                      size="sm"
                      onclick={() => runIncidentAction(incident, 'acknowledge', 'items.incidentAcknowledged')}
                      dataTestid="on-call-incident-acknowledge"
                    >
                      {t('items.incidentAck')}
                    </Button>
                  {:else if incident.status === 'acknowledged'}
                    <Button
                      variant="secondary"
                      size="sm"
                      onclick={() => runIncidentAction(incident, 'unacknowledge', 'items.incidentUnacknowledged')}
                      dataTestid="on-call-incident-unacknowledge"
                    >
                      {t('items.incidentUnack')}
                    </Button>
                  {/if}
                  <Button
                    variant="secondary"
                    size="sm"
                    onclick={() => runIncidentAction(incident, 'resolve', 'items.incidentResolved')}
                    dataTestid="on-call-incident-resolve"
                  >
                    {t('items.incidentResolve')}
                  </Button>
                </div>
              {/if}
            </div>
          </Card>
        {/each}
      </div>
    {/if}
  </div>

  <div class="space-y-3" data-testid="on-call-policies">
    <div class="flex items-center justify-between">
      <h3 class="text-base text-ds-text">
        {t('teams.oncall.escalationPolicies')}
      </h3>
      {#if canEdit}
        <!-- shortcut-guard-exempt: the On-call tab's schedule button owns the existing Add shortcut; policy creation is a secondary create action. -->
        <Button variant="primary" size="sm" icon={IconPlus} onclick={startCreatePolicy} dataTestid="add-policy">
          {t('teams.oncall.addPolicy')}
        </Button>
      {/if}
    </div>
    {#if policies.length === 0}
      <div class="text-sm text-ds-text-subtle">{t('teams.oncall.noPolicies')}</div>
    {:else}
      <div class="space-y-2">
        {#each policies as policy (policy.id)}
          <Card>
            <div class="p-3 flex items-start justify-between gap-3" data-testid="policy-row" data-policy-id={policy.id}>
              <div>
                <div class="flex items-center gap-2">
                  <span class="text-sm font-medium text-ds-text">{policy.name}</span>
                  <Lozenge
                    color={policy.is_active ? 'green' : 'gray'}
                    text={policy.is_active ? t('teams.active') : t('teams.inactive')}
                  />
                </div>
                {#if policy.description}
                  <p class="text-sm mt-1 text-ds-text-subtle">{policy.description}</p>
                {/if}
                <div class="text-xs mt-1 text-ds-text-subtle">
                  {t('teams.oncall.repeatPasses')}: {policy.repeat_count}
                </div>
              </div>
              {#if canEdit}
                <div class="flex gap-1">
                  <Button variant="ghost" size="sm" icon={IconEdit} onclick={() => startEditPolicy(policy)} dataTestid="policy-edit">
                    {t('common.edit')}
                  </Button>
                  <Button variant="ghost" size="sm" icon={IconTrash} onclick={() => deletePolicy(policy)} dataTestid="policy-delete">
                    {t('common.delete')}
                  </Button>
                </div>
              {/if}
            </div>
          </Card>
        {/each}
      </div>
    {/if}
  </div>

  {#if loading}
    <div class="text-center py-8 text-ds-text-subtle">
      {t('teams.loading')}
    </div>
  {:else if schedules.length === 0}
    <EmptyState icon={IconBellRinging} message={t('teams.oncall.noSchedules')} />
  {:else}
    <div class="space-y-4">
      {#each schedules as schedule (schedule.id)}
        {@const current = currentByScheduleId.get(schedule.id)}
        <Card>
          <div class="p-4 space-y-4" data-testid="schedule-row" data-schedule-id={schedule.id}>
            <div class="flex items-start justify-between">
              <div>
                <div class="flex items-center gap-2">
                  <h4 class="text-sm text-ds-text">
                    {schedule.name}
                  </h4>
                  <Lozenge
                    color={schedule.is_active ? 'green' : 'gray'}
                    text={schedule.is_active ? t('teams.active') : t('teams.inactive')}
                  />
                  <span class="text-xs text-ds-text-subtle">
                    {schedule.timezone}
                  </span>
                </div>
                {#if schedule.description}
                  <p class="text-sm mt-1 text-ds-text-subtle">
                    {schedule.description}
                  </p>
                {/if}
              </div>
              {#if canEdit}
                <div class="flex gap-2">
                  <Button variant="ghost" size="sm" icon={IconEdit} onclick={() => startEdit(schedule)}>
                    {t('common.edit')}
                  </Button>
                  <Button variant="ghost" size="sm" icon={IconTrash} onclick={() => deleteSchedule(schedule)}>
                    {t('common.delete')}
                  </Button>
                </div>
              {/if}
            </div>

            <!-- Currently on-call -->
            <div class="rounded p-3 bg-ds-background-neutral" data-testid="current-oncall">
              <div class="text-xs uppercase tracking-wide mb-1 text-ds-text-subtle">
                {t('teams.oncall.currentlyOnCall')}
              </div>
              {#if current && current.on_call && current.on_call.length > 0}
                <div class="flex flex-wrap gap-2">
                  {#each current.on_call as entry}
                    <div class="flex items-center gap-2 text-sm text-ds-text" data-testid="current-oncall-user">
                      <IconCircle class="w-3 h-3" style="color: var(--ds-accent-green);" fill="currentColor" />
                      {entry.user_name}
                      {#if entry.layer_name}
                        <span class="text-xs text-ds-text-subtle">({entry.layer_name})</span>
                      {/if}
                      {#if entry.is_override}
                        <Lozenge color="orange" text={t('teams.oncall.override')} />
                      {/if}
                    </div>
                  {/each}
                </div>
              {:else}
                <div class="text-sm text-ds-text-subtle">
                  {t('teams.oncall.nobody')}
                </div>
              {/if}
            </div>

            <LayerEditor
              schedule={schedule}
              {canEdit}
              onChange={onLayersChanged}
            />

            <!-- Overrides (current + upcoming) -->
            <div class="space-y-2" data-testid="override-list">
              <h5 class="text-sm text-ds-text">
                {t('teams.oncall.overrides')}
              </h5>
              {#if !schedule.overrides || schedule.overrides.length === 0}
                <div class="text-sm py-1 text-ds-text-subtle">
                  {t('teams.oncall.noOverrides')}
                </div>
              {:else}
                <div class="space-y-2">
                  {#each schedule.overrides as override (override.id)}
                    <div
                      class="rounded border p-3 flex items-center justify-between border-ds-border bg-ds-surface"
                      data-testid="override-row"
                      data-override-id={override.id}
                    >
                      <div class="min-w-0">
                        <div class="flex items-center gap-2 text-sm text-ds-text">
                          <span data-testid="override-replaced">{override.user_name}</span>
                          <IconArrowRight class="w-3.5 h-3.5 flex-shrink-0 text-ds-text-subtle" />
                          <span data-testid="override-replacement">{override.override_user_name}</span>
                        </div>
                        <div class="text-xs mt-1 text-ds-text-subtle" data-testid="override-window">
                          {formatOverrideTime(override.start_time)} – {formatOverrideTime(override.end_time)}
                        </div>
                      </div>
                      {#if canEdit}
                        <Button
                          variant="ghost"
                          size="sm"
                          icon={IconTrash}
                          onclick={() => deleteOverride(schedule.id, override)}
                          dataTestid="override-delete"
                        >
                          {t('common.remove')}
                        </Button>
                      {/if}
                    </div>
                  {/each}
                </div>
              {/if}
            </div>

            <div class="flex justify-end">
              {#if canEdit}
                <Button
                  variant="ghost"
                  size="sm"
                  icon={IconPlus}
                  onclick={() => openOverrideEditor(schedule.id)}
                  dataTestid="override-create"
                >
                  {t('teams.oncall.addOverride')}
                </Button>
              {/if}
            </div>
          </div>
        </Card>
      {/each}
    </div>
  {/if}
</div>

{#if showScheduleEditor}
  <ScheduleEditor
    teamId={team.id}
    schedule={editingSchedule}
    onSaved={onScheduleSaved}
    onCancel={() => { showScheduleEditor = false; editingSchedule = null; }}
  />
{/if}

{#if showOverrideEditor && overrideScheduleId}
  <OverrideEditor
    scheduleId={overrideScheduleId}
    onSaved={onOverrideCreated}
    onCancel={() => { showOverrideEditor = false; overrideScheduleId = null; }}
  />
{/if}

{#if showPolicyEditor}
  <EscalationPolicyEditor
    {team}
    policy={editingPolicy}
    {schedules}
    onSaved={onPolicySaved}
    onCancel={() => { showPolicyEditor = false; editingPolicy = null; }}
  />
{/if}
