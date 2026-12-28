<script>
  import X from '@lucide/svelte/icons/x';
  import MessageCircle from '@lucide/svelte/icons/message-circle';
  import UserPlus from '@lucide/svelte/icons/user-plus';
  import Activity from '@lucide/svelte/icons/activity';
  import Clock from '@lucide/svelte/icons/clock';
  import Target from '@lucide/svelte/icons/target';
  import { notificationActions } from '../../stores/notifications.js';
  import { toExternal } from '../../runtime/contextPath.js';
  import { t } from '../../stores/i18n.svelte.js';
  import { itemIdFromActionUrl } from '../../utils/actionUrl.js';

  let { notification, onclose = undefined } = $props();
  const cardId = $props.id();

  function getNotificationIcon(type) {
    const iconMap = {
      assignment: UserPlus,
      comment: MessageCircle,
      status_change: Activity,
      reminder: Clock,
      milestone: Target
    };
    return iconMap[type] || Activity;
  }

  function getNotificationIconStyle(type) {
    const colorMap = {
      assignment: 'color: var(--ds-accent-blue);',
      comment: 'color: var(--ds-accent-green);',
      status_change: 'color: var(--ds-text-warning);',
      reminder: 'color: var(--ds-text-danger);',
      milestone: 'color: var(--ds-accent-purple);'
    };
    return colorMap[type] || 'color: var(--ds-text-subtle);';
  }

  function handleClick(event) {
    if (
      event.button !== 0 ||
      event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey
    ) {
      return;
    }

    if (!notification.read) {
      notificationActions.markAsRead(notification.id);
    }

    if (notification.actionUrl) {
      const targetItemId = itemIdFromActionUrl(notification.actionUrl);
      if (targetItemId != null) {
        window.dispatchEvent(
          new CustomEvent('reload-item-detail', { detail: { itemId: targetItemId } })
        );
      }
      onclose?.();
    }
  }

  function handleDismiss() {
    notificationActions.dismiss(notification.id);
  }
</script>

<div
  data-testid={`notification-card-${notification.id}`}
  data-read={notification.read}
  class="notification-card p-4 cursor-pointer transition-colors relative group"
  class:unread={!notification.read}
  style="border-bottom: 1px solid var(--ds-border);"
>
  {#if notification.actionUrl}
    <a
      href={toExternal(notification.actionUrl)}
      data-testid="notification-open"
      class="absolute inset-0 ds-focus-ring cursor-pointer"
      aria-labelledby="{cardId}-title"
      aria-describedby="{cardId}-message"
      onclick={handleClick}
    ></a>
  {:else}
    <button
      type="button"
      data-testid="notification-open"
      class="absolute inset-0 ds-focus-ring cursor-pointer"
      aria-labelledby="{cardId}-title"
      aria-describedby="{cardId}-message"
      onclick={handleClick}
    ></button>
  {/if}
  <div class="flex items-start gap-3">
    <!-- Avatar or Icon -->
    <div class="flex-shrink-0">
      {#if notification.avatar}
        <div class="w-8 h-8 text-white rounded-full flex items-center justify-center text-sm" style="background-color: var(--ds-background-brand-bold);">
          {notification.avatar}
        </div>
      {:else}
        {@const NotifIcon = getNotificationIcon(notification.type)}
        <div class="w-8 h-8 rounded-full flex items-center justify-center" style="background-color: var(--ds-interactive-subtle);">
          <NotifIcon class="w-4 h-4" style={getNotificationIconStyle(notification.type)} />
        </div>
      {/if}
    </div>

    <!-- Content -->
    <div class="flex-1 min-w-0">
      <div class="flex items-start justify-between gap-2">
        <div class="flex-1 min-w-0">
          <h4 id="{cardId}-title" class="text-sm mb-1 line-clamp-1" style="color: var(--ds-text);">
            {notification.title}
          </h4>
          <p id="{cardId}-message" class="text-sm line-clamp-2 leading-relaxed" style="color: var(--ds-text-subtle);">
            {notification.message}
          </p>
          <div class="mt-2 text-xs" style="color: var(--ds-text-subtlest);">
            {notificationActions.formatTimestamp(notification.timestamp)}
          </div>
        </div>

        <!-- Dismiss button (shows on hover) -->
        <button
          type="button"
          data-testid="notification-dismiss"
          onclick={handleDismiss}
          class="relative ds-focus-ring opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 pointer-coarse:opacity-100 transition-opacity p-1 rounded dismiss-btn"
          title={t('notifications.dismiss')}
          aria-label={t('notifications.dismiss')}
        >
          <X class="w-3 h-3" style="color: var(--ds-text-subtle);" />
        </button>
      </div>
    </div>

    <!-- Unread indicator -->
    {#if !notification.read}
      <div class="absolute pointer-events-none left-0 top-1/2 transform -translate-y-1/2 w-1 h-8 rounded-r" style="background-color: var(--ds-interactive);"></div>
    {/if}
  </div>
</div>

<style>
  .notification-card:hover {
    background-color: var(--ds-background-neutral-hovered);
  }

  .notification-card.unread {
    background-color: var(--ds-surface-selected);
  }

  .dismiss-btn:hover {
    background-color: var(--ds-background-neutral-hovered);
  }

  .line-clamp-1 {
    display: -webkit-box;
    -webkit-line-clamp: 1;
    line-clamp: 1;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  .line-clamp-2 {
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
</style>
