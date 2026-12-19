<script>
  import { onDestroy, onMount } from 'svelte';
  import { t } from '../../stores/i18n.svelte.js';
  import { collections } from '../../api/collections.js';
  import { items as itemsApi } from '../../api/items.js';
  import { teams as teamsApi } from '../../api/teams.js';
  import { groups as userGroupsApi } from '../../api/permissions.js';
  import { queueGroups as queueGroupsApi, queues as queuesApi } from '../../api/queues.js';
  import { errorToast, successToast, surfaceError } from '../../stores/toasts.svelte.js';
  import { authStore } from '../../stores/auth.svelte.js';
  import { collectionPreferences } from '../../stores/collectionPreferences.svelte.js';
  import { collectionStore } from '../../stores/collectionContext.js';
  import { workspaceDataStore } from '../../stores/workspaceDataStore.svelte.js';
  import { navigate } from '../../router.js';
  import { confirm } from '../../composables/useConfirm.js';
  import { useCollectionEventStream } from '../../composables/useCollectionEventStream.svelte.js';
  import { useCollectionEditorOptionsPrime } from '../../composables/useCollectionEditorOptionsPrime.svelte.js';
  import { useItemBulkSelection } from '../../composables/useItemBulkSelection.svelte.js';
  import Lock from '@lucide/svelte/icons/lock';
  import PanelLeft from '@lucide/svelte/icons/panel-left';
  import X from '@lucide/svelte/icons/x';
  import Button from '../../components/Button.svelte';
  import Checkbox from '../../components/Checkbox.svelte';
  import Input from '../../components/Input.svelte';
  import Select from '../../components/Select.svelte';
  import Textarea from '../../components/Textarea.svelte';
  import TeamPicker from '../../pickers/TeamPicker.svelte';
  import { objectDisplayName } from '../../utils/systemLabels.js';
  import Modal from '../../dialogs/Modal.svelte';
  import DialogFooter from '../../dialogs/DialogFooter.svelte';
  import { createDeleteItemHandler, createItemActionsBuilder } from '../../utils/workItemTableHelpers.js';
  import { runBulkTransitionWithScreenRetry } from '../../utils/bulkActions.js';
  import { preventRangeTextSelection } from '../../utils/bulkSelectionEvents.js';
  import {
    buildListColumnConfiguration,
    DEFAULT_LIST_COLUMNS,
    getListColumnLabel,
    listColumnsFromConfig,
    listGridMinWidth,
    listGridTemplateColumns,
  } from '../../utils/workItemListColumns.js';
  import { useGradientStyles } from '../../stores/workspaceGradient.svelte.js';
  import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
  import ViewHeader from '../../layout/ViewHeader.svelte';
  import StaticViewBackground from '../../layout/StaticViewBackground.svelte';
  import EmptyState from '../../components/EmptyState.svelte';
  import Spinner from '../../components/Spinner.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import TableHeaderBar from '../../components/TableHeaderBar.svelte';
  import WorkItemListRow from '../collections/WorkItemListRow.svelte';
  import VirtualRows from '../../components/VirtualRows.svelte';
  import { collectionItemRowKey } from '../collections/collectionVirtualRows';
  import WorkItemListFooter from '../collections/WorkItemListFooter.svelte';
  import ColumnSelector from '../collections/ColumnSelector.svelte';
  import QlFilterBuilder from '../shared/QlFilterBuilder.svelte';
  import QueueGroupEditor from './QueueGroupEditor.svelte';
  import QueueSidebar from './QueueSidebar.svelte';
  import { applySections, favoriteKey, groupSectionKey, layoutPayload, queueRef } from './queueLayout.js';

  let { workspaceId, collectionId = null, queue = null } = $props();
  let queueScrollElement = $state(null);
  let queueListElement = $state(null);

  // The scope's queue panel: groups, the queues visible to this user in panel
  // order (built-ins + custom), and the built-ins a manager can restore.
  let queues = $state([]);
  let queueGroups = $state([]);
  let hiddenBuiltins = $state([]);
  let canManage = $state(false);
  let activeRef = $state('');
  let loadingQueues = $state(true);
  let layoutSaving = $state(false);

  // Narrow screens open the panel as a drawer instead of a side column.
  const NARROW_QUERY = '(max-width: 767px)';
  let isNarrow = $state(false);
  let drawerOpen = $state(false);

  // User groups offered by the editor's "Visible to" field and named in the
  // header of a restricted queue. Loaded on first need.
  let userGroups = $state([]);
  let userGroupsLoaded = false;

  // Ticket rows for the active queue. Paging uses the same page/page_size
  // contract the /items endpoint returns, so the list's Pagination component
  // drives the queue too.
  const QUEUE_PAGE_SIZE = 100;
  let items = $state([]);
  let loadingItems = $state(false);
  let itemsPagination = $state(null);
  let itemsLoadId = 0;
  let loadedQueryScope = $state('');
  let currentPage = $state(1);
  let itemsPerPage = $state(QUEUE_PAGE_SIZE);

  // Bulk selection state.
  const selection = useItemBulkSelection({
    items: () => items,
    anchorScope: () => [workspaceId, collectionId, activeRef, searchQuery],
  });
  const { clearSelection } = selection;
  const selectedIds = $derived(selection.selectedIdSet);
  let bulkRunning = $state(false);
  let bulkTeamId = $state(null);
  let bulkStatusId = $state('');
  let teams = $state([]);

  // Server-side search, matching the board and list views (GH #328).
  let searchQuery = $state('');
  let searchDebouncing = $state(false);
  let searchTimer = null;

  // Queue authoring dialog. A built-in preset keeps its name and filter, so
  // its editor only changes the group and who can see it.
  let editorOpen = $state(false);
  let editorQueueId = $state(null);
  let editorBuiltin = $state(null);
  let editorName = $state('');
  let editorQl = $state('');
  let editorFilterState = $state(null);
  let editorDescription = $state('');
  let editorGroupId = $state('');
  let editorVisibleGroupIds = $state([]);
  let editorInvalid = $state(false);
  let editorSaving = $state(false);

  // Queue group dialog.
  let groupEditorOpen = $state(false);
  let groupEditorGroup = $state(null);

  // Reference data from the shared workspace store.
  let workspace = $derived(workspaceDataStore.workspace);
  let users = $derived(workspaceDataStore.users ?? []);
  let statuses = $derived(workspaceDataStore.statuses ?? []);
  let statusCategories = $derived(workspaceDataStore.statusCategories ?? []);
  let priorities = $derived(workspaceDataStore.priorities ?? []);
  let milestones = $derived(workspaceDataStore.milestones ?? []);
  let iterations = $derived(workspaceDataStore.iterations ?? []);
  let projects = $derived(workspaceDataStore.projects ?? []);
  let itemTypes = $derived(workspaceDataStore.itemTypes ?? []);
  let customFieldDefinitions = $derived(workspaceDataStore.customFieldDefinitions ?? []);

  let activeQueue = $derived(queues.find((entry) => queueRef(entry) === activeRef) ?? null);
  let activeQueueCount = $derived(activeQueue?.count ?? 0);
  let statusOptions = $derived(
    statuses.map((status) => ({ value: String(status.id), label: objectDisplayName(status, 'status') }))
  );
  let currentUser = $derived(authStore.currentUser);
  let canEdit = $derived(workspacePermissions.canEdit(workspaceId));
  let canConfigureColumns = $derived(workspacePermissions.canAdminWorkspace(workspaceId));

  // Favorites and collapsed sections are personal and follow the user across
  // devices through user_preferences.
  const PREFERENCES_VIEW = 'queues';
  let favorites = $derived(
    collectionPreferences.viewStateValue(workspaceId, collectionId, PREFERENCES_VIEW, 'favorites') ?? []
  );
  let collapsedSections = $derived(
    collectionPreferences.viewStateValue(workspaceId, collectionId, PREFERENCES_VIEW, 'collapsed') ?? []
  );

  let groupOptions = $derived([
    { value: '', label: t('supportQueue.noGroup') },
    ...queueGroups.map((group) => ({ value: String(group.id), label: group.name })),
  ]);
  let activeVisibleGroupNames = $derived(
    (activeQueue?.visible_group_ids ?? []).map(
      (id) => userGroupName(userGroups.find((group) => group.id === id)) || `#${id}`
    )
  );
  // Inactive groups stay listed only while the queue still names them.
  let editorUserGroups = $derived(
    userGroups.filter((group) => group.is_active !== false || editorVisibleGroupIds.includes(group.id))
  );

  function userGroupName(group) {
    return group?.name || group?.group_name || '';
  }

  let editorReady = $derived(
    editorBuiltin ? !editorSaving : Boolean(editorName.trim() && editorQl.trim()) && !editorInvalid && !editorSaving
  );

  // The queue renders list-view rows, so it reuses the list view's configurable
  // columns (board_configurations.list_columns). Assignee and updated keep the
  // queue's own labels when those columns are present.
  let boardConfig = $state(null);
  let listColumns = $state([...DEFAULT_LIST_COLUMNS]);
  const QUEUE_COLUMN_LABEL_OVERRIDES = {
    assignee: 'supportQueue.columnOwner',
    updated_at: 'supportQueue.columnUpdated',
  };

  function columnLabel(column) {
    const override = QUEUE_COLUMN_LABEL_OVERRIDES[column.field_identifier];
    return override ? t(override) : getListColumnLabel(column, customFieldDefinitions);
  }

  // A leading selection track sits in front of the shared list grid tracks.
  const SELECT_TRACK = '2rem';
  let gridTemplateColumns = $derived(`${SELECT_TRACK} ${listGridTemplateColumns(listColumns)}`);
  let gridMinWidth = $derived(`calc(${SELECT_TRACK} + ${listGridMinWidth(listColumns)})`);

  const styles = useGradientStyles();

  function handleSearchInput() {
    if (searchTimer) clearTimeout(searchTimer);
    searchDebouncing = true;
    searchTimer = setTimeout(() => {
      searchTimer = null;
      searchDebouncing = false;
      void loadItems({ page: 1 });
    }, 250);
  }

  const readController = new AbortController();
  const readOptions = { signal: readController.signal };
  onDestroy(() => {
    readController.abort();
    itemsLoadId += 1;
    if (searchTimer) clearTimeout(searchTimer);
  });

  function workspaceKey() {
    return workspaceDataStore.workspace?.key ?? null;
  }

  // A workspace-scoped list already has these option sets in the shared
  // workspace store. Prime the row-editor cache so opening a cell does not
  // repeat those requests, exactly like the list view does.
  useCollectionEditorOptionsPrime(
    () => workspaceId,
    () => ({ statuses, users, milestones, iterations, projects })
  );

  // Reuses the list view's column configuration so both views stay in sync.
  async function loadBoardConfiguration() {
    try {
      const config = await collections.getBoardConfiguration(collectionId, workspaceId, readOptions);
      boardConfig = config;
      listColumns = listColumnsFromConfig(config);
    } catch (error) {
      if (readController.signal.aborted) return;
      boardConfig = null;
      listColumns = [...DEFAULT_LIST_COLUMNS];
      if (error?.status !== 404) {
        console.error('Failed to load list column configuration:', error);
      }
    }
  }

  async function saveBoardConfiguration(newColumns) {
    try {
      const configData = buildListColumnConfiguration(boardConfig, newColumns);
      const saved = boardConfig?.id
        ? await collections.updateBoardConfiguration(
            collectionId,
            boardConfig.id,
            configData,
            workspaceId
          )
        : await collections.createBoardConfiguration(collectionId, workspaceId, configData);
      boardConfig = saved;
      listColumns = listColumnsFromConfig(saved);
      // The list view reads this scope's configuration through the shared
      // store; drop its cache so it picks up the queue's change.
      collectionStore.invalidateBoardConfiguration(workspaceId, collectionId);
    } catch (error) {
      console.error('Failed to save list column configuration:', error);
      errorToast(t('dialogs.alerts.failedToSave', { error: error.message || error }));
    }
  }

  function handleColumnChange({ columns }) {
    void saveBoardConfiguration(columns);
  }

  async function loadQueues() {
    if (readController.signal.aborted) return;
    try {
      await workspaceDataStore.initialize(workspaceId);
      if (readController.signal.aborted) return;
      if (!collectionId && !workspaceKey()) throw new Error('workspace bootstrap unavailable');
      const layout = await queuesApi.layout(workspaceKey(), collectionId, readOptions);
      if (readController.signal.aborted) return;
      applyLayout(layout);
      resolveActiveRef();
    } catch (error) {
      if (readController.signal.aborted) return;
      errorToast(t('supportQueue.loadFailed'));
    } finally {
      loadingQueues = false;
    }
  }

  function applyLayout(layout) {
    queueGroups = layout?.groups ?? [];
    queues = layout?.queues ?? [];
    hiddenBuiltins = layout?.hidden_builtins ?? [];
    canManage = layout?.can_manage === true;
  }

  // Keep the selected queue when it still exists; otherwise honor the deep
  // link, then fall back to the unassigned preset, then the first queue.
  function resolveActiveRef() {
    const refs = queues.map(queueRef);
    if (activeRef && refs.includes(activeRef)) return;
    if (queue && refs.includes(queue)) {
      activeRef = queue;
      revealQueue(queues.find((entry) => queueRef(entry) === queue));
      return;
    }
    activeRef = refs.includes('unassigned') ? 'unassigned' : (refs[0] ?? '');
  }

  // A deep link opens the group that holds its queue.
  function revealQueue(entry) {
    if (entry?.group_id == null) return;
    const key = groupSectionKey(entry.group_id);
    if (collapsedSections.includes(key)) {
      patchPreferences({ collapsed: collapsedSections.filter((candidate) => candidate !== key) });
    }
  }

  function patchPreferences(patch) {
    collectionPreferences.patchViewState(workspaceId, collectionId, PREFERENCES_VIEW, patch);
  }

  function toggleFavorite(entry) {
    const key = favoriteKey(entry);
    patchPreferences({
      favorites: favorites.includes(key) ? favorites.filter((candidate) => candidate !== key) : [...favorites, key],
    });
  }

  function toggleCollapsed(sectionKey) {
    patchPreferences({
      collapsed: collapsedSections.includes(sectionKey)
        ? collapsedSections.filter((candidate) => candidate !== sectionKey)
        : [...collapsedSections, sectionKey],
    });
  }

  async function ensureUserGroups() {
    if (userGroupsLoaded) return;
    userGroupsLoaded = true;
    try {
      const list = await userGroupsApi.getAll();
      userGroups = Array.isArray(list) ? list : (list?.data ?? []);
    } catch (error) {
      userGroupsLoaded = false;
      // Without the list the editor cannot offer "Visible to" choices.
      surfaceError(error, { context: 'supportQueue.userGroups' });
    }
  }

  async function loadItems({ page = currentPage, limit = itemsPerPage, search = searchQuery.trim() } = {}) {
    if (readController.signal.aborted) return;
    if (!activeQueue?.ql || activeQueue.invalid) {
      // A stored predicate the backend rejects is not executed; the queue
      // stays selectable so its editor can repair it.
      items = [];
      itemsPagination = null;
      return;
    }
    const loadId = ++itemsLoadId;
    const queryScope = JSON.stringify([workspaceId, collectionId, activeRef, activeQueue.ql, search]);
    loadingItems = true;
    try {
      const response = await itemsApi.getAll({
        workspace_id: workspaceId,
        ql: activeQueue.ql,
        page,
        limit,
        omit_descriptions: true,
        order_by: 'updated_at',
        sort_direction: 'desc',
        ...(search ? { search } : {}),
      }, readOptions);
      if (loadId !== itemsLoadId) return;
      loadedQueryScope = queryScope;
      items = response?.data ?? [];
      // The v2 document names the effective size page_size; the shared
      // Pagination component reads limit.
      const pagination = response?.pagination ?? null;
      itemsPagination = pagination ? { ...pagination, limit: pagination.page_size } : null;
      currentPage = pagination?.page ?? page;
      itemsPerPage = pagination?.page_size ?? limit;
    } catch (error) {
      if (loadId !== itemsLoadId) return;
      items = [];
      itemsPagination = null;
      errorToast(t('supportQueue.loadFailed'));
    } finally {
      if (loadId === itemsLoadId) loadingItems = false;
    }
  }

  function handlePageChange(event) {
    void loadItems({ page: event.detail.page, limit: event.detail.itemsPerPage });
  }

  function handlePageSizeChange(event) {
    void loadItems({ page: event.detail.page, limit: event.detail.itemsPerPage });
  }

  async function refreshQueuesAndItems() {
    await loadQueues();
    await loadItems();
  }

  // Scoped SSE invalidations (WI-1624): a ticket deleted from the item detail
  // modal emits no local event, so the queue reconciles through the same
  // collection/workspace stream the board and list views use. Without this the
  // row and tab counts kept showing deleted tickets.
  useCollectionEventStream(
    () => (collectionId ? { kind: 'collection', id: collectionId } : { kind: 'workspace', id: workspaceId }),
    { onInvalidate: () => refreshQueuesAndItems() }
  );

  function selectQueue(ref) {
    drawerOpen = false;
    if (ref === activeRef) return;
    activeRef = ref;
    clearSelection();
    if (searchTimer) {
      clearTimeout(searchTimer);
      searchTimer = null;
    }
    searchDebouncing = false;
    searchQuery = '';
    const url = new URL(window.location.href);
    url.searchParams.set('queue', ref);
    window.history.replaceState(null, '', `${url.pathname}${url.search}`);
    void loadItems({ page: 1 });
  }

  async function runBulkUpdate(fields) {
    const ids = [...selectedIds];
    if (ids.length === 0 || bulkRunning) return;
    bulkRunning = true;
    try {
      await itemsApi.bulkUpdate(ids, fields);
      successToast(t('supportQueue.bulkSuccess', { n: ids.length }));
      clearSelection();
      await refreshQueuesAndItems();
    } catch (error) {
      errorToast(error?.message || t('supportQueue.loadFailed'));
    } finally {
      bulkRunning = false;
    }
  }

  function bulkAssignToMe() {
    if (currentUser?.id == null) return;
    void runBulkUpdate({ assignee_id: currentUser.id });
  }

  function bulkAssignToTeam() {
    if (!bulkTeamId) return;
    void runBulkUpdate({ team_id: bulkTeamId });
  }

  // One request moves every selected item; the server enforces workflow rules
  // per item and reports which ones could not move instead of the client
  // fanning out one transition call per ticket.
  async function bulkTransition() {
    const ids = [...selectedIds];
    if (ids.length === 0 || bulkRunning || !bulkStatusId) return;
    bulkRunning = true;
    try {
      const result = await runBulkTransitionWithScreenRetry(
        itemsApi.bulkTransition,
        ids,
        Number(bulkStatusId)
      );
      // The user declined the retry; nothing moved and the selection stays.
      if (result === null) return;
      if (result.failed_count > 0) {
        errorToast(
          t('supportQueue.bulkPartial', {
            updated: result.transitioned_count,
            requested: result.requested_count,
            failed: result.failed_count,
          })
        );
      } else {
        successToast(t('supportQueue.bulkTransitionSuccess', { n: result.transitioned_count }));
      }
      clearSelection();
      await refreshQueuesAndItems();
    } catch (error) {
      errorToast(error?.message || t('supportQueue.loadFailed'));
    } finally {
      bulkRunning = false;
    }
  }

  // One request deletes every selected item; the server keeps each item's
  // single-delete history and audit record and reports any that were refused.
  async function bulkDelete() {
    const ids = [...selectedIds];
    if (ids.length === 0 || bulkRunning) return;
    const confirmed = await confirm({
      title: t('supportQueue.bulkDelete'),
      message: t('supportQueue.bulkDeleteConfirm', { n: ids.length }),
      confirmText: t('common.delete'),
      variant: 'danger',
    });
    if (!confirmed) return;
    bulkRunning = true;
    try {
      const result = await itemsApi.bulkDelete(ids);
      if (result.failed_count > 0) {
        errorToast(
          t('supportQueue.bulkPartial', {
            updated: result.deleted_count,
            requested: result.requested_count,
            failed: result.failed_count,
          })
        );
      } else {
        successToast(t('supportQueue.bulkDeleteSuccess', { n: result.deleted_count }));
      }
      clearSelection();
      await refreshQueuesAndItems();
    } catch (error) {
      errorToast(error?.message || t('supportQueue.loadFailed'));
    } finally {
      bulkRunning = false;
    }
  }

  function viewItem(item) {
    navigate(`/workspaces/${workspaceId}/items/${item.id}`);
  }

  // Single-cell edits replace the row in place; counts may drift until the
  // next bulk refresh, matching the list view's update behavior.
  function handleItemUpdated(data) {
    items = items.map((item) => (item.id === data.item.id ? { ...item, ...data.item } : item));
  }

  function handleUpdateError(data) {
    const { error, field, value } = data;
    console.error(`Failed to update ${field}:`, error);
    errorToast(t('dialogs.alerts.failedToUpdate', { error: `${field}: ${value ?? ''} ${error}` }));
  }

  const deleteItem = createDeleteItemHandler({
    confirmMessage: (item) => t('collections.confirmDeleteItem', { title: item.title }),
    onDeleted: () => refreshQueuesAndItems(),
  });

  const buildItemActions = createItemActionsBuilder({ viewItem, deleteItem });

  // ===== Queue management =====

  function resetEditor() {
    editorQueueId = null;
    editorBuiltin = null;
    editorName = '';
    editorQl = '';
    editorFilterState = null;
    editorDescription = '';
    editorGroupId = '';
    editorVisibleGroupIds = [];
    editorInvalid = false;
  }

  function openCreate() {
    resetEditor();
    void ensureUserGroups();
    editorOpen = true;
  }

  function openEdit(entry) {
    resetEditor();
    void ensureUserGroups();
    editorGroupId = entry.group_id == null ? '' : String(entry.group_id);
    editorVisibleGroupIds = [...(entry.visible_group_ids ?? [])];
    if (entry.builtin) {
      editorBuiltin = entry;
      editorName = entry.name;
      editorOpen = true;
      return;
    }
    editorQueueId = entry.id;
    editorName = entry.name;
    editorQl = entry.ql;
    editorFilterState = entry.filter_state ?? null;
    editorDescription = entry.description ?? '';
    // Block Save until the builder validates saved rows; an unvalidated saved
    // filter must not be re-saved unchanged. A raw-QL-only queue has no rows
    // for the builder to validate.
    editorInvalid = hasSavedFilterRows(entry.filter_state);
    editorOpen = true;
  }

  function hasSavedFilterRows(filterState) {
    if (!filterState) return false;
    try {
      const parsed = typeof filterState === 'string' ? JSON.parse(filterState) : filterState;
      return Array.isArray(parsed?.dynamicFields) && parsed.dynamicFields.length > 0;
    } catch {
      return false;
    }
  }

  function closeEditor() {
    if (editorSaving) return;
    editorOpen = false;
  }

  function handleEditorChange({ ql_query, filter_state, invalid, validationPending }) {
    if (typeof ql_query === 'string') editorQl = ql_query;
    editorFilterState = filter_state;
    editorInvalid = invalid === true || validationPending === true;
  }

  function toggleEditorVisibleGroup(groupId, checked) {
    editorVisibleGroupIds = checked
      ? [...new Set([...editorVisibleGroupIds, groupId])]
      : editorVisibleGroupIds.filter((id) => id !== groupId);
  }

  async function saveEditor() {
    if (!editorReady) return;
    editorSaving = true;
    const placement = {
      group_id: editorGroupId === '' ? null : Number(editorGroupId),
      visible_group_ids: editorVisibleGroupIds,
    };
    try {
      if (editorBuiltin) {
        await queuesApi.updateBuiltin(workspaceKey(), collectionId, editorBuiltin.key, placement);
        successToast(t('supportQueue.updated'));
      } else {
        const body = {
          name: editorName.trim(),
          ql_query: editorQl,
          filter_state: editorFilterState,
          description: editorDescription.trim() || null,
          ...placement,
        };
        if (editorQueueId) {
          await queuesApi.update(editorQueueId, body);
          successToast(t('supportQueue.updated'));
        } else {
          await queuesApi.create(workspaceKey(), collectionId, body);
          successToast(t('supportQueue.created'));
        }
      }
      editorOpen = false;
      await refreshQueuesAndItems();
    } catch (error) {
      errorToast(error?.message || t('supportQueue.saveFailed'));
    } finally {
      editorSaving = false;
    }
  }

  async function removeQueue(entry) {
    const confirmed = await confirm({
      title: t('supportQueue.delete'),
      message: t('supportQueue.deleteConfirm', { name: entry.name }),
      confirmText: t('common.delete'),
      variant: 'danger',
    });
    if (!confirmed) return;
    try {
      await queuesApi.remove(entry.id);
      successToast(t('supportQueue.deleted'));
      await refreshQueuesAndItems();
    } catch (error) {
      errorToast(error?.message || t('supportQueue.saveFailed'));
    }
  }

  async function setBuiltinHidden(key, hidden) {
    try {
      await queuesApi.updateBuiltin(workspaceKey(), collectionId, key, { hidden });
      successToast(hidden ? t('supportQueue.builtinRemoved') : t('supportQueue.builtinRestored'));
      await refreshQueuesAndItems();
    } catch (error) {
      errorToast(error?.message || t('supportQueue.saveFailed'));
    }
  }

  // A move shows at once and is saved as the scope's whole layout; a failed
  // save puts the panel back as it was.
  async function changeLayout(sections) {
    if (layoutSaving) return;
    const previous = { groups: queueGroups, queues };
    const next = applySections(sections);
    queueGroups = next.groups;
    queues = next.queues;
    layoutSaving = true;
    try {
      applyLayout(await queuesApi.saveLayout(workspaceKey(), collectionId, layoutPayload(sections)));
    } catch (error) {
      queueGroups = previous.groups;
      queues = previous.queues;
      errorToast(error?.message || t('supportQueue.layoutSaveFailed'));
    } finally {
      layoutSaving = false;
    }
  }

  function openCreateGroup() {
    groupEditorGroup = null;
    groupEditorOpen = true;
  }

  function openEditGroup(group) {
    groupEditorGroup = group;
    groupEditorOpen = true;
  }

  async function saveGroup(data) {
    try {
      if (groupEditorGroup) {
        await queueGroupsApi.update(groupEditorGroup.id, data);
        successToast(t('supportQueue.groupUpdated'));
      } else {
        await queueGroupsApi.create(workspaceKey(), collectionId, data);
        successToast(t('supportQueue.groupCreated'));
      }
      await loadQueues();
      return true;
    } catch (error) {
      errorToast(error?.message || t('supportQueue.groupSaveFailed'));
      return false;
    }
  }

  async function removeGroup(group) {
    const confirmed = await confirm({
      title: t('supportQueue.deleteGroup'),
      message: t('supportQueue.deleteGroupConfirm', { name: group.name }),
      confirmText: t('common.delete'),
      variant: 'danger',
    });
    if (!confirmed) return;
    try {
      await queueGroupsApi.remove(group.id);
      successToast(t('supportQueue.groupDeleted'));
      await loadQueues();
    } catch (error) {
      errorToast(error?.message || t('supportQueue.groupSaveFailed'));
    }
  }

  onMount(() => {
    void loadBoardConfiguration();
    void loadQueues().then(() => {
      if (queues.some((entry) => entry.visible_group_ids?.length)) void ensureUserGroups();
      return loadItems({ page: 1 });
    });
    void workspaceDataStore.initialize(workspaceId);
    teamsApi
      .getAll()
      .then((list) => {
        teams = list ?? [];
      })
      .catch(() => {
        teams = [];
      });
    const narrowQuery = window.matchMedia(NARROW_QUERY);
    const syncNarrow = () => {
      isNarrow = narrowQuery.matches;
      if (!isNarrow) drawerOpen = false;
    };
    syncNarrow();
    narrowQuery.addEventListener('change', syncNarrow);
    return () => narrowQuery.removeEventListener('change', syncNarrow);
  });
</script>

{#snippet queuePanel()}
  {#if loadingQueues}
    <div class="flex items-center gap-2 p-4" data-testid="support-queue-panel-loading">
      <Spinner class="w-4 h-4" />
    </div>
  {:else}
    <QueueSidebar
      {workspaceId}
      groups={queueGroups}
      {queues}
      {hiddenBuiltins}
      {activeRef}
      {canManage}
      {favorites}
      collapsed={collapsedSections}
      onselect={selectQueue}
      ontogglefavorite={toggleFavorite}
      ontogglecollapsed={toggleCollapsed}
      onlayoutchange={changeLayout}
      oncreatequeue={openCreate}
      oncreategroup={openCreateGroup}
      oneditqueue={openEdit}
      ondeletequeue={removeQueue}
      onhidebuiltin={(entry) => setBuiltinHidden(entry.key, true)}
      onrestorebuiltin={(builtin) => setBuiltinHidden(builtin.key, false)}
      oneditgroup={openEditGroup}
      ondeletegroup={removeGroup}
    />
  {/if}
{/snippet}

<svelte:window
  onkeydown={(event) => {
    if (event.key === 'Escape' && drawerOpen) drawerOpen = false;
  }}
/>

<StaticViewBackground
  backgroundStyle={styles.stationaryBackgroundStyle}
  contextVars={styles.contextVars}
  fullWidth
  rootClass="h-full"
  contentClass="flex h-full"
  testid="support-queue-view"
>
  {#if !isNarrow}
    <aside
      class="flex h-full w-64 flex-shrink-0 flex-col border-r"
      style="{styles.cardStyle(12)} {styles.glassTextStyle}"
      data-testid="support-queue-sidebar"
    >
      {@render queuePanel()}
    </aside>
  {/if}

  <div class="flex h-full min-w-0 flex-1 flex-col">
    <!-- Chrome stays at viewport width; only the table canvas scrolls, so wide
         column sets pan under a toolbar that is always reachable (like the board). -->
    <div class="flex-shrink-0 px-6 pt-3">
      <div class="mb-6 flex items-start gap-2">
        {#if isNarrow}
          <Button
            variant="ghost"
            size="small"
            icon={PanelLeft}
            dataTestid="support-queue-open-panel"
            onclick={() => (drawerOpen = true)}
          >
            {t('supportQueue.panelTitle')}
          </Button>
        {/if}
        <div class="min-w-0 flex-1">
          <ViewHeader
            viewName={activeQueue?.name || t('supportQueue.title')}
            itemCount={activeQueueCount}
            shownCount={loadingItems ? null : items.length}
            marginClass="mb-1"
          />
          {#if activeQueue?.description || activeQueue?.visible_group_ids?.length}
            <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm" style="color: var(--ctx-text-subtle, var(--ds-text-subtle));" data-testid="support-queue-details">
              {#if activeQueue.description}
                <span data-testid="support-queue-description">{activeQueue.description}</span>
              {/if}
              {#if activeQueue.visible_group_ids?.length}
                <span class="inline-flex items-center gap-1" data-testid="support-queue-visibility">
                  <Lock class="w-3.5 h-3.5" />
                  {t('supportQueue.visibleToList', { groups: activeVisibleGroupNames.join(', ') })}
                </span>
              {/if}
            </div>
          {/if}
        </div>
      </div>

      {#if !loadingQueues}

        <div class="flex items-center justify-between gap-4 mb-4">
          <SearchInput
            bind:value={searchQuery}
            placeholder={t('common.search')}
            dataTestid="support-queue-search-input"
            on_input={handleSearchInput}
          />
          <ColumnSelector
            columns={listColumns}
            {customFieldDefinitions}
            canConfigure={canConfigureColumns}
            testId="queue-column-selector-trigger"
            onchange={handleColumnChange}
          />
        </div>

        {#if searchDebouncing}
          <p class="-mt-2 mb-4 text-sm" style="color: var(--ctx-text-subtle, var(--ds-text-subtle));" data-testid="support-queue-search-status">
            {t('common.searching')}
          </p>
        {/if}

      {#if selectedIds.size > 0}
        <div
          class="flex flex-wrap items-center gap-2 mb-3 px-3 py-2 rounded-md border"
          style="border-color: var(--ctx-border, var(--ds-border)); background-color: var(--ctx-surface, var(--ds-background-neutral)); backdrop-filter: var(--ctx-backdrop, none);"
          data-testid="support-queue-bulk-bar"
        >
          <span class="text-sm" style="color: var(--ds-text);">{t('supportQueue.bulkBar', { n: selectedIds.size })}</span>
          <Button
            variant="ghost"
            size="small"
            style="border-color: var(--ctx-border, var(--ds-border)); color: var(--ds-text);"
            dataTestid="support-queue-bulk-assign-me"
            disabled={bulkRunning}
            onclick={bulkAssignToMe}
          >
            {t('supportQueue.bulkAssignMe')}
          </Button>
          <div class="w-56" data-testid="support-queue-bulk-team-picker">
            <TeamPicker
              bind:value={bulkTeamId}
              teams={teams}
              placeholder={t('supportQueue.bulkAssignTeam')}
              searchTestid="support-queue-bulk-team-search"
              menuTestid="support-queue-bulk-team-menu"
              disabled={bulkRunning}
            />
          </div>
          <Button
            variant="ghost"
            size="small"
            style="border-color: var(--ctx-border, var(--ds-border)); color: var(--ds-text);"
            dataTestid="support-queue-bulk-team-apply"
            disabled={bulkRunning || !bulkTeamId}
            onclick={bulkAssignToTeam}
          >
            {t('supportQueue.bulkApplyTeam')}
          </Button>
          <div class="w-48" data-testid="support-queue-bulk-status-picker">
            <Select
              id="support-queue-bulk-status"
              bind:value={bulkStatusId}
              options={statusOptions}
              placeholder={t('supportQueue.bulkTransition')}
              ariaLabel={t('supportQueue.bulkTransition')}
            />
          </div>
          <Button
            variant="ghost"
            size="small"
            style="border-color: var(--ctx-border, var(--ds-border)); color: var(--ds-text);"
            dataTestid="support-queue-bulk-status-apply"
            disabled={bulkRunning || !bulkStatusId}
            onclick={bulkTransition}
          >
            {t('supportQueue.bulkApplyStatus')}
          </Button>
          <Button
            variant="ghost"
            size="small"
            style="color: var(--ds-text-danger);"
            dataTestid="support-queue-bulk-delete"
            disabled={bulkRunning}
            onclick={bulkDelete}
          >
            {t('supportQueue.bulkDelete')}
          </Button>
          <Button
            variant="ghost"
            size="small"
            style="color: var(--ds-text);"
            dataTestid="support-queue-bulk-clear"
            onclick={clearSelection}
          >
            {t('supportQueue.bulkClear')}
          </Button>
        </div>
        {/if}
      {/if}
    </div>

    <div
      bind:this={queueScrollElement}
      class="min-h-0 min-w-0 max-w-full flex-1 w-full overflow-auto overscroll-contain"
      data-testid="support-queue-canvas"
    >
      <div class="px-6 pb-6 min-w-fit">
        {#if loadingQueues}
          <div class="flex items-center gap-2 py-8" data-testid="support-queue-loading">
            <Spinner class="w-4 h-4" />
            <span style="color: var(--ctx-text-subtle, var(--ds-text-subtle));">{t('supportQueue.loading')}</span>
          </div>
        {:else if loadingItems}
          <div class="flex items-center gap-2 py-8">
            <Spinner class="w-4 h-4" />
          </div>
        {:else if activeQueue?.invalid}
          <div class="flex flex-col items-center gap-3 py-8" data-testid="support-queue-invalid">
            <EmptyState title={t('supportQueue.invalidFilter')} description={t('supportQueue.invalidFilterDescription')} />
            {#if canManage}
              <Button
                variant="secondary"
                size="small"
                dataTestid="support-queue-invalid-repair"
                onclick={() => openEdit(activeQueue)}
              >
                {t('supportQueue.repairFilter')}
              </Button>
            {/if}
          </div>
        {:else if items.length === 0}
          <div data-testid="support-queue-empty">
            <EmptyState title={t('supportQueue.empty')} description={t('supportQueue.emptyDescription')} />
          </div>
        {:else}
          <div class="rounded-xl border shadow-sm overflow-hidden" style="{styles.tableStyle(12)} border-color: var(--ctx-border, var(--ds-border));" data-testid="support-queue-table">
            <TableHeaderBar
              columns={gridTemplateColumns}
              minWidth={gridMinWidth}
              style={styles.tableHeaderStyle}
            >
              <div></div>
              {#each listColumns as column (column.field_identifier)}
                <div data-testid={`support-queue-header-${column.field_identifier}`}>{columnLabel(column)}</div>
              {/each}
              <div>{t('common.actions')}</div>
            </TableHeaderBar>

            <div bind:this={queueListElement} style="overflow-anchor: none;">
              <VirtualRows {items} getKey={collectionItemRowKey} listElement={queueListElement}
                scrollElement={queueScrollElement} layoutRevision={gridTemplateColumns}
                identity={`queue:${loadedQueryScope}:${currentPage}:${itemsPerPage}`}
              >
              {#snippet row(item, virtual)}
                <WorkItemListRow
                  virtualRow={virtual}
                  deferred={false}
                  {item}
                  columns={listColumns}
                  {gridTemplateColumns}
                  {gridMinWidth}
                  {workspace}
                  canEdit={canEdit && item.workspace_id === Number(workspaceId)}
                  {statuses}
                  {statusCategories}
                  {priorities}
                  {milestones}
                  {iterations}
                  {users}
                  {projects}
                  {itemTypes}
                  {customFieldDefinitions}
                  actions={buildItemActions(item)}
                  onitemUpdated={handleItemUpdated}
                  onupdateError={handleUpdateError}
                  rowTestid={`support-queue-row-${item.id}`}
                >
                  {#snippet leading(row)}
                    <input
                      type="checkbox"
                      checked={selectedIds.has(row.id)}
                      aria-label={t('collections.toggleSelection')}
                      data-testid={`support-queue-item-checkbox-${row.id}`}
                      onmousedown={preventRangeTextSelection}
                      onclick={(event) => {
                        selection.handleSelectionClick(row.id, event);
                        event.currentTarget.checked = selection.selectedIdSet.has(row.id);
                      }}
                    />
                  {/snippet}
                </WorkItemListRow>
              {/snippet}
              </VirtualRows>
            </div>
          </div>

          {#if itemsPagination && itemsPagination.total_items > 0 && items.length > 0}
            <WorkItemListFooter
              pagination={itemsPagination}
              itemCount={items.length}
              onpageChange={handlePageChange}
              onpageSizeChange={handlePageSizeChange}
            />
          {/if}
        {/if}
      </div>
    </div>
  </div>
</StaticViewBackground>

{#if isNarrow && drawerOpen}
  <div class="fixed inset-0 z-50 flex" data-testid="support-queue-drawer">
    <button
      type="button"
      class="absolute inset-0 cursor-default"
      style="background-color: var(--ds-blanket);"
      aria-label={t('supportQueue.closePanel')}
      onclick={() => (drawerOpen = false)}
    ></button>
    <aside
      class="relative flex h-full w-72 max-w-[85vw] flex-col shadow-xl"
      style="background-color: var(--ds-surface-overlay); color: var(--ds-text);"
    >
      <div class="flex justify-end px-2 pt-2">
        <button
          type="button"
          class="rounded p-1 action-btn"
          aria-label={t('supportQueue.closePanel')}
          title={t('supportQueue.closePanel')}
          data-testid="support-queue-close-panel"
          onclick={() => (drawerOpen = false)}
        >
          <X class="w-4 h-4" />
        </button>
      </div>
      <div class="min-h-0 flex-1">
        {@render queuePanel()}
      </div>
    </aside>
  </div>
{/if}

<Modal
  bind:isOpen={editorOpen}
  onclose={closeEditor}
  onSubmit={saveEditor}
  submitDisabled={!editorReady}
  maxWidth="max-w-2xl"
>
  <div class="p-6" data-testid="support-queue-editor">
    <h2 class="text-lg mb-4" style="font-weight: var(--ds-weight-medium); color: var(--ds-text);">
      {#if editorBuiltin}
        {t('supportQueue.editBuiltinTitle', { name: editorBuiltin.name })}
      {:else}
        {editorQueueId ? t('supportQueue.edit') : t('supportQueue.add')}
      {/if}
    </h2>
    {#if editorBuiltin}
      <p class="text-sm mb-4" style="color: var(--ds-text-subtle);" data-testid="queue-editor-builtin-hint">
        {t('supportQueue.builtinEditHint')}
      </p>
    {:else}
      <label class="block text-sm mb-1" for="queue-editor-name" style="color: var(--ds-text-subtle);">
        {t('supportQueue.nameLabel')}
      </label>
      <Input
        id="queue-editor-name"
        dataTestid="queue-editor-name"
        bind:value={editorName}
        placeholder={t('supportQueue.namePlaceholder')}
        class="mb-4"
      />
      <label class="block text-sm mb-1" for="queue-editor-description" style="color: var(--ds-text-subtle);">
        {t('supportQueue.descriptionLabel')}
      </label>
      <Textarea
        id="queue-editor-description"
        data-testid="queue-editor-description"
        bind:value={editorDescription}
        rows={2}
        placeholder={t('supportQueue.descriptionPlaceholder')}
        class="mb-4"
      />
    {/if}

    <div class="grid gap-4 mb-4 sm:grid-cols-2">
      <div>
        <label class="block text-sm mb-1" for="queue-editor-group" style="color: var(--ds-text-subtle);">
          {t('supportQueue.groupLabel')}
        </label>
        <Select
          id="queue-editor-group"
          dataTestid="queue-editor-group"
          bind:value={editorGroupId}
          options={groupOptions}
          ariaLabel={t('supportQueue.groupLabel')}
        />
      </div>
      <div>
        <span class="block text-sm mb-1" style="color: var(--ds-text-subtle);">{t('supportQueue.visibleToLabel')}</span>
        <div
          class="max-h-36 overflow-y-auto rounded-md border px-2 py-1.5"
          style="border-color: var(--ds-border);"
          role="group"
          aria-label={t('supportQueue.visibleToLabel')}
          data-testid="queue-editor-visible-to"
        >
          {#each editorUserGroups as group (group.id)}
            <Checkbox
              size="small"
              class="w-full py-0.5"
              checked={editorVisibleGroupIds.includes(group.id)}
              label={userGroupName(group)}
              dataTestid={`queue-editor-visible-group-${group.id}`}
              onchange={(checked) => toggleEditorVisibleGroup(group.id, checked)}
            />
          {:else}
            <span class="text-xs" style="color: var(--ds-text-subtle);">{t('supportQueue.noUserGroups')}</span>
          {/each}
        </div>
        <p class="mt-1 text-xs" style="color: var(--ds-text-subtle);">
          {editorVisibleGroupIds.length ? t('supportQueue.visibleToHintRestricted') : t('supportQueue.visibleToHintEveryone')}
        </p>
      </div>
    </div>

    {#if !editorBuiltin}
      <span class="block text-sm mb-1" style="color: var(--ds-text-subtle);">
        {t('supportQueue.filterLabel')}
      </span>
      <QlFilterBuilder
        qlQuery={editorQl}
        filterState={editorFilterState}
        testIdPrefix="queue-editor-builder"
        onchange={handleEditorChange}
      />
    {/if}
    <DialogFooter
      onCancel={closeEditor}
      onConfirm={saveEditor}
      confirmLabel={t('common.save')}
      cancelTestid="queue-editor-cancel"
      confirmTestid="queue-editor-save"
      disabled={!editorReady}
      loading={editorSaving}
      showKeyboardHint={true}
    />
  </div>
</Modal>

<QueueGroupEditor bind:isOpen={groupEditorOpen} group={groupEditorGroup} onsave={saveGroup} />
