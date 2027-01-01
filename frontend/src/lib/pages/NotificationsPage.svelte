<script>
  import { onDestroy } from 'svelte';
  import { notifications, notificationActions } from '../stores/notifications.js';
  import { useNotificationSeen } from '../features/notifications/useNotificationSeen.svelte.js';
  import Bell from '@lucide/svelte/icons/bell';
  import Check from '@lucide/svelte/icons/check';
  import Filter from '@lucide/svelte/icons/filter';
  import MoreHorizontal from '@lucide/svelte/icons/more-horizontal';
  import X from '@lucide/svelte/icons/x';
  import { t } from '../stores/i18n.svelte.js';
  import { confirm } from '../composables/useConfirm.js';
  import { errorToast } from '../stores/toasts.svelte.js';
  import NotificationCard from '../features/notifications/NotificationCard.svelte';
  import Button from '../components/Button.svelte';
  import Chip from '../components/Chip.svelte';
  import Select from '../components/Select.svelte';
  import DropdownMenu from '../layout/DropdownMenu.svelte';
  import SearchInput from '../components/SearchInput.svelte';
  import Card from '../components/Card.svelte';
  import PageHeader from '../layout/PageHeader.svelte';
  import { currentRoute, updateQueryParams } from '../router.js';

  const SEARCH_DEBOUNCE_MS = 250;
  const VALID_STATUSES = new Set(['all', 'unread', 'read']);
  const VALID_TYPES = new Set([
    'all',
    'assignment',
    'comment',
    'mention',
    'approval',
    'info',
    'warning',
    'success',
    'error',
    'status_change',
    'reminder',
    'milestone'
  ]);

  function filtersFromRoute(route) {
    const query = route?.query ?? {};
    return {
      status: VALID_STATUSES.has(query.status) ? query.status : 'all',
      type: VALID_TYPES.has(query.type) ? query.type : 'all',
      q: typeof query.q === 'string' ? query.q : ''
    };
  }

  function hasActiveFilters(filters) {
    return filters.status !== 'all' || filters.type !== 'all' || Boolean(filters.q);
  }

  const filteredNotifications = $derived(applyFilters($notifications));
  const unreadCount = $derived(notificationActions.getUnreadCount($notifications));
  let searchQuery = $state('');
  let selectedType = $state('all');
  let selectedStatus = $state('all');
  let showFilters = $state(false);
  let clearing = $state(false);
  let searchDebounceTimer;

  $effect(() => {
    const filters = filtersFromRoute($currentRoute);
    selectedStatus = filters.status;
    selectedType = filters.type;
    searchQuery = filters.q;
    if (hasActiveFilters(filters)) showFilters = true;
  });

  onDestroy(() => clearTimeout(searchDebounceTimer));

  useNotificationSeen(() => notificationActions.getNewIDs(filteredNotifications));

  // Filter options
  const typeOptions = $derived([
    { value: 'all', label: t('notifications.filters.allTypes') },
    { value: 'assignment', label: t('notifications.filters.assignments') },
    { value: 'comment', label: t('notifications.filters.comments') },
    { value: 'mention', label: t('notifications.filters.mentions') },
    { value: 'approval', label: t('notifications.filters.approvals') },
    { value: 'info', label: t('notifications.filters.information') },
    { value: 'warning', label: t('notifications.filters.warnings') },
    { value: 'success', label: t('toast.success') },
    { value: 'error', label: t('common.error') },
    { value: 'status_change', label: t('notifications.filters.statusChanges') },
    { value: 'reminder', label: t('notifications.filters.reminders') },
    { value: 'milestone', label: t('notifications.filters.milestones') }
  ]);

  const statusOptions = [
    { value: 'all', label: t('notifications.filters.all') },
    { value: 'unread', label: t('notifications.filters.unreadOnly') },
    { value: 'read', label: t('notifications.filters.readOnly') }
  ];

  function applyFilters(items) {
    return items.filter(notification => {
      // Search filter
      if (searchQuery) {
        const query = searchQuery.toLowerCase();
        if (!notification.title.toLowerCase().includes(query) && 
            !notification.message.toLowerCase().includes(query)) {
          return false;
        }
      }

      // Type filter
      const type = notification.type?.startsWith('approval.') ? 'approval' : notification.type;
      if (selectedType !== 'all' && type !== selectedType) {
        return false;
      }

      // Status filter
      if (selectedStatus === 'read' && !notification.read) {
        return false;
      }
      if (selectedStatus === 'unread' && notification.read) {
        return false;
      }

      return true;
    });
  }

  function handleMarkAllRead() {
    notificationActions.markAllAsRead();
  }

  async function handleClearAll() {
    const confirmed = await confirm({
      title: t('common.confirm'),
      message: t('dialogs.confirmations.dismissAllNotifications'),
      confirmText: t('common.confirm'),
      cancelText: t('common.cancel'),
      variant: 'warning'
    });
    if (!confirmed || clearing) return;

    clearing = true;
    try {
      await notificationActions.clearAll();
    } catch (error) {
      errorToast(t('dialogs.alerts.failedToDelete', { error: error?.message || String(error) }));
    } finally {
      clearing = false;
    }
  }

  function toggleFilters() {
    showFilters = !showFilters;
  }

  function scheduleSearchUpdate() {
    clearTimeout(searchDebounceTimer);
    searchDebounceTimer = setTimeout(() => {
      searchDebounceTimer = undefined;
      updateQueryParams({ q: searchQuery.trim() || null }, { push: false });
    }, SEARCH_DEBOUNCE_MS);
  }

  function handleSearchInput(event) {
    searchQuery = event.currentTarget.value;
    scheduleSearchUpdate();
  }

  function setTypeFilter(value) {
    selectedType = value;
    updateQueryParams({ type: value === 'all' ? null : value }, { push: false });
  }

  function setStatusFilter(value) {
    selectedStatus = value;
    updateQueryParams({ status: value === 'all' ? null : value }, { push: false });
  }

  function clearSearchFilter() {
    clearTimeout(searchDebounceTimer);
    searchDebounceTimer = undefined;
    searchQuery = '';
    updateQueryParams({ q: null }, { push: false });
  }

  function clearFilters() {
    clearTimeout(searchDebounceTimer);
    searchDebounceTimer = undefined;
    searchQuery = '';
    selectedType = 'all';
    selectedStatus = 'all';
    updateQueryParams({ status: null, type: null, q: null }, { push: false });
  }

  // Build action menu items
  function buildActionItems() {
    return [
      {
        id: 'mark-all-read',
        type: 'regular',
        icon: Check,
        title: t('notifications.markAllAsRead'),
        onClick: handleMarkAllRead,
        disabled: unreadCount === 0
      },
      { type: 'divider' },
      {
        id: 'clear-all',
        type: 'regular',
        icon: X,
        title: t('notifications.clearAll'),
        color: 'var(--ds-text-danger)',
        hoverClass: 'hover-danger',
        onClick: handleClearAll,
        disabled: clearing || $notifications.length === 0
      }
    ];
  }

</script>

<div class="min-h-screen" style="background-color: var(--ds-surface);">
  <!-- Content Container -->
  <div class="p-6">
    <!-- Header -->
    <PageHeader
      title={t('notifications.title')}
      subtitle={unreadCount > 0 ? `${t('notifications.subtitle')} • ${unreadCount} unread` : t('notifications.subtitle')}
    >
      {#snippet actions()}
        <div class="flex items-center gap-2">
          <Button
            onclick={toggleFilters}
            dataTestid="notifications-toggle-filters"
            variant="secondary"
            size="sm"
          >
            <Filter class="w-4 h-4 mr-2" />
            {t('collections.filters')}
          </Button>
          <DropdownMenu
            triggerText=""
            triggerIcon={MoreHorizontal}
            triggerClass="p-2 rounded hover-bg transition-colors"
            triggerLabel={t('notifications.actions')}
            triggerTooltip={t('notifications.actions')}
            items={buildActionItems()}
            placement="bottom-end"
          />
        </div>
      {/snippet}
    </PageHeader>

    <!-- Filters Section -->
    {#if showFilters}
      <div class="mb-6 p-4 rounded border" style="border-color: var(--ds-border); background-color: var(--ds-surface-raised);">
        <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
          <!-- Search -->
          <SearchInput
            value={searchQuery}
            on_input={handleSearchInput}
            placeholder={t('notifications.searchNotifications')}
            className="w-full"
            dataTestid="notifications-search"
          />

          <!-- Type Filter -->
          <div>
            <Select
              value={selectedType}
              onchange={setTypeFilter}
              size="small"
              options={typeOptions}
            />
          </div>

          <!-- Status Filter -->
          <div>
            <Select
              value={selectedStatus}
              onchange={setStatusFilter}
              size="small"
              options={statusOptions}
            />
          </div>
        </div>

        <!-- Active Filters & Clear -->
        {#if searchQuery || selectedType !== 'all' || selectedStatus !== 'all'}
          <div class="mt-4 pt-4 border-t flex items-center justify-between" style="border-color: var(--ds-border);">
            <div class="flex items-center gap-2 flex-wrap">
              <span class="text-sm" style="color: var(--ds-text-subtle);">{t('migratedCopy.notificationsPage.activeFilters')}</span>
              {#if searchQuery}
                <Chip color="blue" removable onRemove={clearSearchFilter}>
                  Search: "{searchQuery}"
                </Chip>
              {/if}
              {#if selectedType !== 'all'}
                <Chip color="green" removable onRemove={() => setTypeFilter('all')}>
                  {typeOptions.find(opt => opt.value === selectedType)?.label}
                </Chip>
              {/if}
              {#if selectedStatus !== 'all'}
                <Chip color="purple" removable onRemove={() => setStatusFilter('all')}>
                  {statusOptions.find(opt => opt.value === selectedStatus)?.label}
                </Chip>
              {/if}
            </div>
            <Button
              onclick={clearFilters}
              variant="secondary"
              size="small"
              dataTestid="notifications-clear-filters"
            >
              {t('common.clear')}
            </Button>
          </div>
        {/if}
      </div>
    {/if}

    <!-- Results Summary -->
    <div class="mb-4 text-sm" style="color: var(--ds-text-subtle);">
      {#if filteredNotifications.length === $notifications.length}
        Showing all {$notifications.length} notification{$notifications.length !== 1 ? 's' : ''}
      {:else}
        Showing {filteredNotifications.length} of {$notifications.length} notification{$notifications.length !== 1 ? 's' : ''}
      {/if}
    </div>

    <!-- Notifications List -->
    {#if filteredNotifications.length === 0}
      <Card rounded="xl" shadow padding="generous" class="text-center">
        <Bell class="w-12 h-12 mx-auto mb-4 opacity-50" style="color: var(--ds-text-subtle);" />
        <h3 class="text-lg font-medium mb-2" style="color: var(--ds-text);">
          {$notifications.length === 0 ? t('notifications.noNotifications') : t('common.noResults')}
        </h3>
        <p style="color: var(--ds-text-subtle);">
          {#if $notifications.length === 0}
            {t('dashboard.allCaughtUp')}
          {:else if searchQuery || selectedType !== 'all' || selectedStatus !== 'all'}
            {t('search.configureFilter')}
          {:else}
            {t('notifications.noNotifications')}
          {/if}
        </p>
        {#if searchQuery || selectedType !== 'all' || selectedStatus !== 'all'}
          <Button
            onclick={clearFilters}
            variant="primary"
            size="sm"
            class="mt-4"
          >
            {t('common.clear')}
          </Button>
        {/if}
      </Card>
    {:else}
      <!-- Notifications Cards -->
      <Card rounded="xl" shadow padding="none" class="overflow-hidden">
        {#each filteredNotifications as notification, index (notification.id)}
          <div class="notification-wrapper" class:border-b={index < filteredNotifications.length - 1} style={index < filteredNotifications.length - 1 ? 'border-color: var(--ds-border);' : ''}>
            <NotificationCard {notification} />
          </div>
        {/each}
      </Card>

      <!-- Footer Actions -->
      {#if $notifications.length > 10}
        <div class="mt-6 p-4 rounded text-center" style="border-color: var(--ds-border); background-color: var(--ds-surface-raised);">
          <p class="text-sm mb-3" style="color: var(--ds-text-subtle);">
            Showing {filteredNotifications.length} notification{filteredNotifications.length !== 1 ? 's' : ''}.
          </p>
          {#if unreadCount > 0}
            <Button
              onclick={handleMarkAllRead}
              variant="secondary"
              size="sm"
            >
              <Check class="w-4 h-4 mr-2" />
              {t('notifications.markAllAsRead')} ({unreadCount})
            </Button>
          {/if}
        </div>
      {/if}
    {/if}
  </div>
</div>

<style>
  .notification-wrapper {
    transition: all 0.2s ease;
  }

  .notification-wrapper:hover {
    background-color: var(--ds-background-neutral-hovered);
  }

</style>
