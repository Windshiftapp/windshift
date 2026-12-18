<script>
  import { onMount } from 'svelte';
  import Handshake from '@lucide/svelte/icons/handshake';
  import { sla } from '../api/sla.js';
  import { workspaceAlerts } from '../api/workspaceAlerts.js';
  import Button from '../components/Button.svelte';
  import EmptyState from '../components/EmptyState.svelte';
  import Panel from '../components/Panel.svelte';
  import Select from '../components/Select.svelte';
  import StateDisplay from '../components/StateDisplay.svelte';
  import Text from '../components/Text.svelte';
  import { errorToast } from '../stores/toasts.svelte.js';
  import { t } from '../stores/i18n.svelte.js';

  let { workspaceId } = $props();

  const events = [
    { type: 'item.created', labelKey: 'actions.trigger.itemCreated', hintKey: 'workspaceSettings.alerting.hintItemCreated' },
    { type: 'item.updated', labelKey: 'actions.trigger.itemUpdated', hintKey: 'workspaceSettings.alerting.hintItemUpdated' },
    { type: 'comment.created', labelKey: 'actions.trigger.commentCreated', hintKey: 'workspaceSettings.alerting.hintCommentCreated' },
    { type: 'status.changed', labelKey: 'channel.statusChanged', hintKey: 'workspaceSettings.alerting.hintStatusChanged' },
    { type: 'sla.warning', labelKey: 'actions.trigger.slaWarning', hintKey: 'workspaceSettings.alerting.hintSlaWarning' },
    { type: 'sla.breached', labelKey: 'actions.trigger.slaBreached', hintKey: 'workspaceSettings.alerting.hintSlaBreached' },
  ];
  const scopeOptions = $derived([
    { value: 'off', label: t('workspaceSettings.alerting.scopeOff') },
    { value: 'all', label: t('workspaceSettings.alerting.scopeAll') },
    { value: 'unassigned', label: t('workspaceSettings.alerting.scopeUnassigned') },
  ]);

  let bindings = $state([]);
  let rules = $state([]);
  let loading = $state(true);
  let saving = $state(false);
  let error = $state(null);

  const ruleFor = (teamId, eventType) =>
    rules.find((rule) => rule.team_id === teamId && rule.event_type === eventType);

  async function load() {
    loading = true;
    error = null;
    try {
      const [bindingList, ruleList] = await Promise.all([
        sla.getWorkspaceTeamBindings(workspaceId),
        workspaceAlerts.list(workspaceId),
      ]);
      bindings = bindingList ?? [];
      rules = ruleList ?? [];
    } catch (err) {
      error = err?.message || t('workspaceSettings.alerting.loadFailed');
    } finally {
      loading = false;
    }
  }

  async function setScope(teamId, eventType, scope) {
    const rule = ruleFor(teamId, eventType);
    if ((rule?.scope ?? 'off') === scope) return;
    const data = { team_id: teamId, event_type: eventType, scope };
    saving = true;
    try {
      if (scope === 'off') await workspaceAlerts.remove(workspaceId, rule.id);
      else if (rule) await workspaceAlerts.update(workspaceId, rule.id, data);
      else await workspaceAlerts.create(workspaceId, data);
      rules = (await workspaceAlerts.list(workspaceId)) ?? [];
    } catch (err) {
      rules = [...rules];
      errorToast(err?.message || t('workspaceSettings.alerting.saveFailed'));
    } finally {
      saving = false;
    }
  }

  onMount(load);
</script>

<Text as="p" variant="subtle" size="sm" class="mb-4">{t('workspaceSettings.alerting.intro')}</Text>

{#if loading}
  <StateDisplay type="loading" />
{:else if error}
  <StateDisplay type="error" message={error} onRetry={() => void load()} dataTestid="workspace-alerting-error" />
{:else if bindings.length === 0}
  <EmptyState
    icon={Handshake}
    title={t('workspaceSettings.alerting.noTeams')}
    description={t('workspaceSettings.alerting.noTeamsDescription')}
  >
    {#snippet action()}
      <Button size="sm" href={`/workspaces/${workspaceId}/settings/service-levels?subtab=teams`} dataTestid="workspace-alerting-bind-team">
        {t('workspaceSettings.alerting.openTeamBindings')}
      </Button>
    {/snippet}
  </EmptyState>
{:else}
  {#key rules}
    <div class="space-y-4" data-testid="workspace-alerting">
      {#each bindings as binding (binding.team_id)}
        <Panel padding="spacious">
          <Text as="h3" weight="medium" class="mb-3">{binding.team_name}</Text>
          <div class="grid grid-cols-1 md:grid-cols-2 gap-x-6 gap-y-4">
            {#each events as event (event.type)}
              <div class="flex items-center justify-between gap-3">
                <div>
                  <Text as="div" size="sm">{t(event.labelKey)}</Text>
                  <Text as="div" variant="subtle" size="xs">{t(event.hintKey)}</Text>
                </div>
                <Select
                  size="small"
                  class="w-64 shrink-0"
                  value={ruleFor(binding.team_id, event.type)?.scope ?? 'off'}
                  options={scopeOptions}
                  disabled={saving}
                  ariaLabel={`${binding.team_name}: ${t(event.labelKey)}`}
                  dataTestid={`workspace-alerting-${binding.team_id}-${event.type}`}
                  onchange={(scope) => setScope(binding.team_id, event.type, scope)}
                />
              </div>
            {/each}
          </div>
        </Panel>
      {/each}
    </div>
  {/key}
{/if}
