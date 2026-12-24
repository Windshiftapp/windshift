<script>
  import Siren from '@lucide/svelte/icons/siren';
  import Check from '@lucide/svelte/icons/check';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import Button from '../../components/Button.svelte';
  import Lozenge from '../../components/Lozenge.svelte';
  import Text from '../../components/Text.svelte';
  import { formatAuthenticatedDateTime } from '../../utils/authenticatedDateFormatter.js';
  import { itemIncidents } from '../../api/incidents.js';
  import { errorToast, successToast } from '../../stores/toasts.svelte.js';
  import { t } from '../../stores/i18n.svelte.js';

  let {
    itemId,
    item = null,
    canEdit = false,
    teamHasActiveEscalationPolicy = false,
    onchanged = null,
  } = $props();

  let incident = $state(null);
  let loading = $state(true);
  let busy = $state(false);
  let loadToken = 0;

  async function load(id, token) {
    loading = true;
    try {
      const result = await itemIncidents.get(id);
      if (token === loadToken) incident = result;
    } catch (error) {
      if (token !== loadToken) return;
      if (error?.status === 404) {
        incident = null;
      } else if (error?.name !== 'AbortError') {
        console.error('Failed to load incident:', error);
      }
    } finally {
      if (token === loadToken) loading = false;
    }
  }

  $effect(() => {
    const id = itemId;
    const token = ++loadToken;
    incident = null;
    busy = false;
    if (id == null || !item?.incident_id) {
      loading = false;
      return;
    }
    load(id, token);
  });

  async function run(action, successMessage) {
    if (busy) return;
    const token = loadToken;
    busy = true;
    try {
      const result = await action();
      if (token !== loadToken) return;
      incident = result;
      successToast(successMessage);
      onchanged?.();
    } catch (error) {
      if (token !== loadToken) return;
      if (error?.status === 403) {
        if (incident) incident.can_respond = false;
        errorToast(t('items.incidentResponderRequired'));
      } else {
        errorToast(error?.message || t('items.incidentActionFailed'));
      }
    } finally {
      if (token === loadToken) busy = false;
    }
  }

  function declareIncident() {
    return run(() => itemIncidents.trigger(itemId), t('items.incidentDeclared'));
  }
  function acknowledge() {
    return run(() => itemIncidents.acknowledge(itemId), t('items.incidentAcknowledged'));
  }
  function unacknowledge() {
    return run(() => itemIncidents.unacknowledge(itemId), t('items.incidentUnacknowledged'));
  }
  function resolve() {
    return run(() => itemIncidents.resolve(itemId), t('items.incidentResolved'));
  }

  const canDeclare = $derived(
    canEdit && item?.team_id && teamHasActiveEscalationPolicy === true
  );

  const statusAppearance = $derived(
    incident?.status === 'triggered'
      ? { color: 'red', label: t('items.incidentTriggered') }
      : incident?.status === 'acknowledged'
        ? { color: 'amber', label: t('items.incidentAcknowledged') }
        : { color: 'green', label: t('items.incidentResolved') }
  );

  function formatTimestamp(value) {
    if (!value) return '';
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? '' : formatAuthenticatedDateTime(value);
  }
</script>

{#if loading}
  <div class="mb-4 h-14 rounded animate-pulse" style="background-color: var(--ds-background-neutral);" data-testid="item-incident-loading"></div>
{:else if incident}
  <div
    class="mb-4 rounded border p-3"
    style="border-color: var(--ds-border); background-color: var(--ds-surface);"
    data-testid="item-incident-panel"
    data-incident-status={incident.status}
  >
    <div class="flex items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <Siren size={16} style="color: var(--ds-text-danger, #ef4444);" />
        <Text weight="medium" size="sm">{t('items.incident')}</Text>
        <Lozenge color={statusAppearance.color} dataTestid="item-incident-status">{statusAppearance.label}</Lozenge>
        {#if incident.urgency === 'low'}
          <Lozenge color="gray">{t('items.incidentLowUrgency')}</Lozenge>
        {/if}
      </div>
      {#if incident.status === 'resolved'}
        {#if canDeclare}
          <Button size="sm" variant="secondary" disabled={busy} onclick={declareIncident} dataTestid="item-incident-retrigger">{t('items.incidentDeclare')}</Button>
        {/if}
      {:else if incident.can_respond === true}
        <div class="flex items-center gap-2">
          {#if incident.status === 'triggered'}
            <Button size="sm" variant="primary" disabled={busy} onclick={acknowledge} dataTestid="item-incident-acknowledge">{t('items.incidentAck')}</Button>
          {:else if incident.status === 'acknowledged'}
            <Button size="sm" variant="secondary" disabled={busy} onclick={unacknowledge} dataTestid="item-incident-unacknowledge">
              <RotateCcw size={14} /> {t('items.incidentUnack')}
            </Button>
          {/if}
          <Button size="sm" variant="secondary" disabled={busy} onclick={resolve} dataTestid="item-incident-resolve">
            <Check size={14} /> {t('items.incidentResolve')}
          </Button>
        </div>
      {/if}
    </div>

    <div class="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs" style="color: var(--ds-text-subtle);">
      {#if incident.policy_name}
        <span>{t('items.incidentPolicy')}: {incident.policy_name}</span>
      {/if}
      <span>{t('items.incidentTriggeredAt')}: {formatTimestamp(incident.triggered_at)}</span>
      {#if incident.acknowledged_by_name}
        <span>{t('items.incidentAckedBy')}: {incident.acknowledged_by_name}</span>
      {/if}
      {#if incident.resolved_by_name}
        <span>{t('items.incidentResolvedBy')}: {incident.resolved_by_name}</span>
      {/if}
      {#if incident.escalation_repeat_count > 0}
        <span>{t('items.incidentRepeat')}: {incident.escalation_repeat_count}</span>
      {/if}
    </div>
  </div>
{:else if canDeclare}
  <div class="mb-4" data-testid="item-incident-none">
    <Button size="sm" variant="secondary" disabled={busy} onclick={declareIncident} dataTestid="item-incident-trigger">
      <Siren size={14} /> {t('items.incidentDeclare')}
    </Button>
  </div>
{/if}
