<script>
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import Clock from '@lucide/svelte/icons/clock';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import Check from '@lucide/svelte/icons/check';
  import MessageSquare from '@lucide/svelte/icons/message-square';
  import X from '@lucide/svelte/icons/x';
  import { t } from '../stores/i18n.svelte.js';
  import StateDisplay from '../components/StateDisplay.svelte';
  import Badge from '../components/Badge.svelte';
  import Textarea from '../components/Textarea.svelte';
  import Button from '../components/Button.svelte';
  import PageHeader from '../layout/PageHeader.svelte';
  import { portalApprovalsStore } from '../stores/portalActivity.svelte.js';
  import { portalAuthStore } from '../stores/portalAuth.svelte.js';
  import { portalTimezone } from '../stores/portalPresentation.js';
  import { formatDateTimeLocale } from '../utils/dateFormatter.js';

  const timezone = $derived(portalTimezone($portalAuthStore));

  function statusVariant(status) {
    switch (status) {
      case 'pending':
        return 'warning';
      case 'approved':
        return 'success';
      case 'rejected':
        return 'danger';
      case 'cancelled':
        return 'neutral';
      default:
        return 'neutral';
    }
  }

  function statusLabel(status) {
    return ['pending', 'approved', 'rejected', 'cancelled'].includes(status)
      ? t(`items.approvals.statuses.${status}`)
      : status;
  }

  function decisionLabel(d) {
    switch (d.decision) {
      case 'approve':
        return t('items.approvals.decisions.approve');
      case 'reject':
        return t('items.approvals.decisions.reject');
      case 'comment':
        return t('items.approvals.decisions.comment');
      case 'cancel':
        return t('items.approvals.decisions.cancel');
      case 'requested':
        return t('items.approvals.decisions.requested');
      case 'completed':
        return t('items.approvals.decisions.completed');
      case 'reassign':
        return t('items.approvals.decisions.reassign');
      case 'escalate':
        return t('items.approvals.decisions.escalate');
      case 'substitute':
        return t('items.approvals.decisions.substitute');
      default:
        return d.decision;
    }
  }

  function actorLabel(d) {
    if (d.actor_portal_customer_id) return t('portal.activity.customerNumber', { id: d.actor_portal_customer_id });
    if (d.actor_user_id) return t('items.approvals.userNumber', { id: d.actor_user_id });
    return t('items.approvals.system');
  }
</script>

<div class="space-y-6" data-testid="portal-my-approvals">
  {#if portalApprovalsStore.selected}
    {@const req = portalApprovalsStore.selected}
    {@const canDecide = req.can_decide === true}
    {@const itemCtx = portalApprovalsStore.selectedRequest}

    <!-- Approval Detail View -->
    <div class="space-y-4">
      <button
        type="button"
        onclick={() => portalApprovalsStore.closeDetail()}
        class="inline-flex items-center gap-2 text-sm mb-2 hover:underline"
        style="color: var(--ds-text-link);"
        id="portal-approval-close"
      >
        <ArrowLeft class="w-4 h-4" />
        {t('portal.activity.backToApprovals')}
      </button>

      <div class="pb-6 border-b" style="border-color: var(--ds-border);">
        <div class="flex items-start justify-between">
          <div class="flex-1 min-w-0">
            <div class="flex items-center gap-2 mb-2">
              <span class="text-sm font-mono" style="color: var(--ds-text-subtle);">
                {t('items.approvals.requestNumber', { id: req.id })}
              </span>
              <Badge size="sm" variant={statusVariant(req.status)}>
                {statusLabel(req.status)}
              </Badge>
            </div>
            <div class="text-sm" style="color: var(--ds-text-subtle);">
              {t('items.approvals.opened', { date: formatDateTimeLocale(req.created_at, timezone) })}
              {#if req.completed_at} · {t('items.approvals.closed', { date: formatDateTimeLocale(req.completed_at, timezone) })}{/if}
            </div>
          </div>
        </div>
      </div>

      {#if itemCtx}
        <!-- Request context: title, description, current status. Approver-derived
             access — backend gates this on active-pool membership. -->
        <div
          class="p-6 rounded"
          style="background-color: var(--ds-surface-card); border: 1px solid var(--ds-border);"
          data-testid="portal-approval-item-context"
        >
          <div class="flex items-center gap-2 mb-2">
            <span class="text-xs font-mono" style="color: var(--ds-text-subtle);">
              {itemCtx.workspace_key}-{itemCtx.workspace_item_number}
            </span>
            <Badge size="xs" variant={statusVariant(itemCtx.status)}>{itemCtx.status}</Badge>
          </div>
          <h3 class="text-lg font-medium mb-2" dir="auto" style="color: var(--ds-text);">{itemCtx.title}</h3>
          {#if itemCtx.description}
            <div class="text-sm whitespace-pre-wrap" dir="auto" style="color: var(--ds-text-subtle);">
              {itemCtx.description}
            </div>
          {/if}
        </div>
      {/if}

      <!-- Step list -->
      <div class="p-6 rounded" style="background-color: var(--ds-surface-card); border: 1px solid var(--ds-border);">
        <h4 class="text-lg font-medium mb-4" style="color: var(--ds-text);">{t('approvalSets.steps')}</h4>
        <div class="space-y-2">
          {#each req.step_instances ?? [] as si, index (si.id)}
            <div class="flex items-start gap-3 p-3 rounded" style="background-color: var(--ds-surface-raised);">
              <div class="text-xs font-mono w-6 text-center pt-1" style="color: var(--ds-text-subtle);">
                {index + 1}
              </div>
              <div class="flex-1 min-w-0">
                <div class="flex items-center gap-2 flex-wrap">
                  <span class="text-sm" style="color: var(--ds-text);">
                    {t('items.approvals.stepNumber', { number: index + 1 })}
                  </span>
                  <Badge size="xs" variant={statusVariant(si.status)}>{statusLabel(si.status)}</Badge>
                </div>
                {#if si.escalation_due_at && si.status === 'pending'}
                  <div class="text-xs mt-1 flex items-center gap-1" style="color: var(--ds-text-subtle);">
                    <Clock class="w-3 h-3" />
                    {t('items.approvals.escalates', { date: formatDateTimeLocale(si.escalation_due_at, timezone) })}
                  </div>
                {/if}
              </div>
            </div>
          {/each}
        </div>
      </div>

      <!-- Decision controls (only when the server says the viewer may decide;
           a linked-customer approver has no local customer identity to match) -->
      {#if req.status === 'pending' && canDecide}
        <div
          class="p-6 rounded space-y-3"
          style="background-color: var(--ds-surface-card); border: 1px solid var(--ds-border);"
          data-testid="portal-approval-decide"
        >
          <div class="flex items-center gap-2">
            <ShieldCheck class="w-5 h-5" style="color: var(--ds-text);" />
            <span class="text-base font-medium" style="color: var(--ds-text);">
              {t('items.approvals.decisionRequired')}
            </span>
          </div>
          <Textarea
            value={portalApprovalsStore.comment}
            oninput={(e) => (portalApprovalsStore.comment = e.target.value)}
            placeholder={t('items.approvals.commentPlaceholder')}
            rows={3}
            data-testid="portal-approval-comment"
          />
          <div class="flex flex-wrap gap-2">
            <Button
              variant="primary"
              icon={Check}
              disabled={portalApprovalsStore.deciding}
              loading={portalApprovalsStore.deciding}
              onclick={() => portalApprovalsStore.decide('approve')}
              dataTestid="portal-approval-approve"
            >
              {t('items.approvals.approve')}
            </Button>
            <Button
              variant="danger"
              icon={X}
              disabled={portalApprovalsStore.deciding}
              onclick={() => portalApprovalsStore.decide('reject')}
              dataTestid="portal-approval-reject"
            >
              {t('items.approvals.reject')}
            </Button>
            <Button
              variant="default"
              icon={MessageSquare}
              disabled={portalApprovalsStore.deciding || portalApprovalsStore.comment.trim() === ''}
              onclick={() => portalApprovalsStore.decide('comment')}
              dataTestid="portal-approval-comment-submit"
            >
              {t('items.approvals.comment')}
            </Button>
          </div>
        </div>
      {/if}

      <!-- Audit log -->
      {#if req.decisions?.length > 0}
        <div
          class="p-6 rounded"
          style="background-color: var(--ds-surface-card); border: 1px solid var(--ds-border);"
          data-testid="portal-approval-audit"
        >
          <h4 class="text-sm font-medium mb-3" style="color: var(--ds-text-subtle);">{t('items.approvals.auditLog')}</h4>
          <ul class="space-y-2 text-sm">
            {#each req.decisions as d (d.id)}
              <li style="color: var(--ds-text-subtle);">
                <span style="color: var(--ds-text);">{actorLabel(d)}</span>
                {decisionLabel(d)}
                <span class="opacity-70"> · {formatDateTimeLocale(d.created_at, timezone)}</span>
                {#if d.comment}
                  <div class="ml-4 mt-1 italic" style="color: var(--ds-text);">"{d.comment}"</div>
                {/if}
              </li>
            {/each}
          </ul>
        </div>
      {/if}
    </div>
  {:else}
    <!-- Inbox List -->
    <PageHeader
      title={t('portal.activity.myApprovals')}
      subtitle={t('portal.activity.myApprovalsSubtitle')}
    />
    {#if portalApprovalsStore.loading}
      <StateDisplay type="loading" size="lg" />
    {:else if portalApprovalsStore.approvals.length === 0}
      <div class="max-w-xl py-8 border-t" style="border-color: var(--ds-border);">
        <div class="flex items-start gap-3">
          <ShieldCheck class="w-5 h-5 mt-0.5" style="color: var(--ds-text-subtle);" />
          <div>
            <h2 class="text-base" style="color: var(--ds-text);">{t('portal.activity.nothingToApprove')}</h2>
            <p class="text-sm mt-1" style="color: var(--ds-text-subtle);">
              {t('portal.activity.nothingToApproveDescription')}
            </p>
          </div>
        </div>
      </div>
    {:else}
      <div class="border rounded-md overflow-hidden" style="border-color: var(--ds-border); background-color: var(--ds-surface-card);" data-testid="portal-approvals-list">
        {#each portalApprovalsStore.approvals as approval (approval.id)}
          <button
            onclick={() => portalApprovalsStore.view(approval)}
            class="w-full p-4 border-b last:border-b-0 text-left transition-colors hover:bg-black/[0.025]"
            style="border-color: var(--ds-border);"
            data-testid="portal-approval-row"
            id={`portal-approval-row-${approval.id}`}
          >
            <div class="flex items-start justify-between gap-3">
              <div class="flex-1 min-w-0">
                <div class="flex items-center gap-2 mb-1">
                  <span class="text-sm" style="color: var(--ds-text);">
                    {t('items.approvals.requestNumber', { id: approval.id })}
                  </span>
                  <Badge size="sm" variant={statusVariant(approval.status)}>
                    {statusLabel(approval.status)}
                  </Badge>
                </div>
                <div class="text-xs" style="color: var(--ds-text-subtle);">
                  {t('portal.activity.itemNumber', { id: approval.item_id })} · {t('items.approvals.opened', { date: formatDateTimeLocale(approval.created_at, timezone) })}
                </div>
              </div>
            </div>
          </button>
        {/each}
      </div>
    {/if}
  {/if}
</div>
