<script>
  import { getContext, onMount, untrack } from 'svelte';
  import { createAttachmentKey } from 'svelte/attachments';
  import IconFolder from '@tabler/icons-svelte-runes/icons/folder';
  import IconPlus from '@tabler/icons-svelte-runes/icons/plus';
  import IconEdit from '@tabler/icons-svelte-runes/icons/edit';
  import IconTrash from '@tabler/icons-svelte-runes/icons/trash';
  import IconTags from '@tabler/icons-svelte-runes/icons/tags';
  import IconGripVertical from '@tabler/icons-svelte-runes/icons/grip-vertical';
  import IconFileCheck from '@tabler/icons-svelte-runes/icons/file-check';
  import TestFolderNavigation from './TestFolderNavigation.svelte';
  import { buildFolderTree, flattenFolderTree } from './testFolderTree.js';
  import { TEST_CASE_NAVIGATION, caseListQuery } from './testCaseNavigation.js';
  import { testCasePriorities, testCaseStatuses } from './testCaseOptions.js';
  import './testManagement.css';
  import { VIRTUAL_SCROLL_CONTEXT } from '../../virtualization/types';
  import { tests } from '../../api/tests/index.js';
  import EmptyState from '../../components/EmptyState.svelte';
  import Input from '../../components/Input.svelte';
  import TextField from '../../components/TextField.svelte';
  import Textarea from '../../components/Textarea.svelte';
  import Select from '../../components/Select.svelte';
  import LabelCombobox from '../../pickers/LabelCombobox.svelte';
  import { writable } from 'svelte/store';
  import { confirm } from '../../composables/useConfirm.js';
  import Button from '../../components/Button.svelte';
  import Label from '../../components/Label.svelte';
  import FormField from '../../components/FormField.svelte';
  import GherkinField from './GherkinField.svelte';
  import DataTable from '../../components/DataTable.svelte';
  import StateDisplay from '../../components/StateDisplay.svelte';
  import Panel from '../../components/Panel.svelte';
  import Lozenge from '../../components/Lozenge.svelte';
  import Modal from '../../dialogs/Modal.svelte';
  import ModalHeader from '../../dialogs/ModalHeader.svelte';
  import DialogFooter from '../../dialogs/DialogFooter.svelte';
  import PageHeader from '../../layout/PageHeader.svelte';
  import { draggable } from '@atlaskit/pragmatic-drag-and-drop/element/adapter';
  import { setCustomNativeDragPreview } from '@atlaskit/pragmatic-drag-and-drop/element/set-custom-native-drag-preview';
  import { pointerOutsideOfPreview } from '@atlaskit/pragmatic-drag-and-drop/element/pointer-outside-of-preview';
  import { toHotkeyString, getShortcutDisplay, matchesShortcut, isTypingInField } from '../../utils/keyboardShortcuts.js';
  import { currentRoute, navigate, updateQueryParams } from '../../router.js';
  import { t } from '../../stores/i18n.svelte.js';
  import { surfaceError } from '../../stores/toasts.svelte.js';
  import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
  import { useGradientStyles } from '../../stores/workspaceGradient.svelte.js';
  import DescriptionText from '../../components/DescriptionText.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import { useEventListener } from 'runed';
  import { createStepsShortcutCodes, STEPS_SHORTCUT_ALPHABET } from './testCaseShortcuts.js';

  let { workspaceId = null } = $props();
  const styles = useGradientStyles();

  // Case, folder, and label mutations all require the test.manage tier
  // (server returns 404 otherwise), so every write affordance is gated on it.
  let canManageTests = $derived(workspacePermissions.canManageTests(workspaceId));

  const testFolders = writable([]);
  const testCases = writable([]);
  const testLabels = writable([]);
  let loadingLabels = $state(false);
  const navigation = getContext(TEST_CASE_NAVIGATION);
  const scrollRoot = getContext(VIRTUAL_SCROLL_CONTEXT);
  const selectedFolder = $derived(Number($currentRoute.query.folder) || null);
  const selectedLabelFilterId = $derived(Number($currentRoute.query.label) || null);
  const search = $derived($currentRoute.query.q || '');
  const listQuery = $derived(caseListQuery($currentRoute.query));
  const filtered = $derived(Boolean(search || selectedLabelFilterId));
  let allCount = $state(null);
  let loading = $state(true);
  let loadFailed = $state(false);
  let movingCase = $state(null);
  let moveTarget = $state('');

  let showFolderForm = $state(false);
  let showCaseForm = $state(false);
  let showLabelsModal = $state(false);
  let showCreateLabelForm = $state(false);
  let editingFolder = $state(null);
  let editingCase = $state(null);
  let selectedTestCase = $state(null);
  let selectedTestCaseLabels = $state([]);
  let labelSearchQuery = $state('');
  const derivedFolderTree = $derived.by(() => buildFolderTree($testFolders));
  const dialogOpen = $derived(showCaseForm || showFolderForm || showLabelsModal || !!movingCase);

  // Shortcut mode for steps navigation (S + the code displayed on each row)
  let stepsShortcutMode = $state(false);
  let stepsShortcutInput = $state('');
  let stepsShortcutTimeout = null;
  const TEST_CASE_BATCH_SIZE = 100;
  // DOM cap (WI-1450): mounted rows are bounded; "Load more" first reveals
  // already-fetched rows, then fetches the next batch from the server.
  const RENDER_WINDOW_STEP = 300;
  let renderedTestCaseLimit = $state(RENDER_WINDOW_STEP);
  let testCaseSearchQuery = $state('');
  let testCaseSearchTimeout = null;
  let hasMoreTestCases = $state(false);
  let loadingMoreTestCases = $state(false);
  let testCaseLoadRequest = 0;
  const visibleTestCases = $derived($testCases.slice(0, renderedTestCaseLimit));
  const hiddenTestCaseCount = $derived($testCases.length - visibleTestCases.length);
  const stepsShortcutCodes = $derived(createStepsShortcutCodes(visibleTestCases.length));
  const shortcutById = $derived(new Map(visibleTestCases.map((item, index) => [item.id, stepsShortcutCodes[index]])));

  let folderFormData = $state({
    name: '',
    description: '',
    parent_id: '',
    sort_order: 0
  });

  let caseFormData = $state({
    title: '',
    preconditions: '',
    priority: 'medium',
    status: 'active',
    estimated_hours: 0,
    estimated_minutes: 0,
    format: 'steps',
    gherkin: ''
  });
  let caseFormError = $state(null);

  const priorities = $derived(testCasePriorities());
  const statuses = $derived(testCaseStatuses());

  // Helper to convert seconds to hours and minutes
  function secondsToHoursMinutes(seconds) {
    const hours = Math.floor(seconds / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    return { hours, minutes };
  }

  // Helper to convert hours and minutes to seconds
  function hoursMinutesToSeconds(hours, minutes) {
    return (hours * 3600) + (minutes * 60);
  }

  // Format duration for display
  function formatDuration(seconds) {
    if (!seconds || seconds === 0) return null;
    const { hours, minutes } = secondsToHoursMinutes(seconds);
    if (hours > 0 && minutes > 0) return `${hours}h ${minutes}m`;
    if (hours > 0) return `${hours}h`;
    return `${minutes}m`;
  }

  let newLabelData = $state({
    name: '',
    color: '#3B82F6',
    description: ''
  });

  onMount(() => {
    if (navigation) navigation.folders = folderNavigation;
    loadFolders();
    loadLabels();
    return () => {
      if (navigation?.folders === folderNavigation) navigation.folders = null;
      clearTimeout(stepsShortcutTimeout);
      clearTimeout(testCaseSearchTimeout);
      testCaseLoadRequest++;
    };
  });

  $effect(() => {
    const query = listQuery;
    const folder = selectedFolder;
    untrack(() => {
      clearTimeout(testCaseSearchTimeout);
      testCaseSearchQuery = search;
      exitStepsShortcutMode();
      const position = navigation?.position;
      const restore = position?.workspaceId === workspaceId && position?.query === query;
      loadTestCases(folder, { restoreCount: restore ? position.count : 0 });
    });
  });

  useEventListener(() => document, 'keydown', handleStepsKeyboard);
  useEventListener(() => window, 'trigger-test-case-form', () => showAddCaseForm());

  async function loadFolders() {
    try {
      const [folders, countResult] = await Promise.all([
        tests.testFolders.getAll(workspaceId),
        tests.testCases.count(workspaceId)
      ]);
      testFolders.set(folders || []);
      allCount = countResult?.count || 0;
    } catch (error) {
      surfaceError(error, { context: 'loadFolders' });
    }
  }

  // "Load more": reveal already-fetched rows first (bounded render window),
  // then fetch the next batch from the server.
  function showMoreTestCases() {
    if (hiddenTestCaseCount > 0) {
      renderedTestCaseLimit += RENDER_WINDOW_STEP;
      return;
    }
    loadTestCases(selectedFolder, { append: true });
  }

  async function loadTestCases(folderId = null, { append = false, restoreCount = 0 } = {}) {
    const requestId = ++testCaseLoadRequest;
    loadingMoreTestCases = append;
    loading = !append;
    loadFailed = false;
    try {
      const params = folderId === null ? { all: true } : { folder_id: folderId };
      params.limit = TEST_CASE_BATCH_SIZE;
      params.offset = append ? $testCases.length : 0;
      params.q = search;
      params.label_id = selectedLabelFilterId;
      const nextCases = append ? [...$testCases] : [];
      do {
        const page = await tests.testCases.getAll(workspaceId, params) || [];
        if (requestId !== testCaseLoadRequest) return;
        nextCases.push(...page);
        params.offset = nextCases.length;
        hasMoreTestCases = page.length === TEST_CASE_BATCH_SIZE;
      } while (hasMoreTestCases && nextCases.length < restoreCount);
      testCases.set(nextCases);
      if (!append) renderedTestCaseLimit = Math.max(RENDER_WINDOW_STEP, restoreCount);
    } catch (error) {
      if (requestId !== testCaseLoadRequest) return;
      if (append) surfaceError(error, { context: 'loadTestCases' });
      else loadFailed = true;
    } finally {
      if (requestId === testCaseLoadRequest) {
        loading = false;
        loadingMoreTestCases = false;
      }
    }
  }

  function handleTestCaseSearchInput() {
    clearTimeout(testCaseSearchTimeout);
    testCaseSearchTimeout = setTimeout(() => updateQueryParams({ q: testCaseSearchQuery.trim() || null }), 300);
  }

  function clearFilters() {
    clearTimeout(testCaseSearchTimeout);
    testCaseSearchQuery = '';
    updateQueryParams({ q: null, label: null });
  }

  async function loadLabels() {
    loadingLabels = true;
    try {
      const labels = await tests.testLabels.getAll(workspaceId);
      testLabels.set(labels || []);
    } catch (error) {
      surfaceError(error, { context: 'loadLabels' });
    } finally {
      loadingLabels = false;
    }
  }

  function showAddFolderForm() {
    if (!canManageTests) return;
    showFolderForm = true;
    editingFolder = null;
    folderFormData = {
      name: '',
      description: '',
      parent_id: getDefaultParentSelection(),
      sort_order: 0
    };
  }

  function showEditFolderForm(folder) {
    if (!canManageTests) return;
    showFolderForm = true;
    editingFolder = folder;
    folderFormData = {
      name: folder.name,
      description: folder.description,
      parent_id: folder.parent_id != null ? String(folder.parent_id) : '',
      sort_order: folder.sort_order || 0
    };
  }

  function getDefaultParentSelection() {
    if (selectedFolder === null || selectedFolder === undefined) {
      return '';
    }
    const currentFolder = $testFolders.find(folder => folder.id === selectedFolder);
    if (currentFolder && (currentFolder.parent_id === null || currentFolder.parent_id === undefined)) {
      return String(currentFolder.id);
    }
    return '';
  }

  function showAddCaseForm() {
    if (!canManageTests) return;
    showCaseForm = true;
    editingCase = null;
    caseFormError = null;
    caseFormData = {
      title: '',
      preconditions: '',
      priority: 'medium',
      status: 'active',
      estimated_hours: 0,
      estimated_minutes: 0,
      format: 'steps',
      gherkin: ''
    };
  }

  async function showEditCaseForm(testCase) {
    if (!canManageTests) return;
    editingCase = testCase;
    caseFormError = null;
    // The list payload omits BDD content; fetch the detail for the source.
    let bdd = testCase.bdd || null;
    if (testCase.format === 'bdd' && !bdd) {
      try {
        const detail = await tests.testCases.get(workspaceId, testCase.id);
        bdd = detail?.bdd || null;
      } catch (err) {
        surfaceError(err, { context: 'loadBddContent' });
        return;
      }
    }
    if (editingCase?.id !== testCase.id) return;
    const { hours, minutes } = secondsToHoursMinutes(testCase.estimated_duration || 0);
    caseFormData = {
      title: testCase.title,
      preconditions: testCase.preconditions || '',
      priority: testCase.priority || 'medium',
      status: testCase.status || 'active',
      estimated_hours: hours,
      estimated_minutes: minutes,
      format: testCase.format || 'steps',
      gherkin: bdd?.gherkin || ''
    };
    showCaseForm = true;
  }

  async function handleFolderSubmit() {
    try {
      const parsedParentId = folderFormData.parent_id === '' ? null : Number(folderFormData.parent_id);
      const payload = {
        name: folderFormData.name,
        description: folderFormData.description,
        parent_id: Number.isNaN(parsedParentId) ? null : parsedParentId,
        sort_order: folderFormData.sort_order
      };

      if (editingFolder) {
        await tests.testFolders.update(workspaceId, editingFolder.id, payload);
      } else {
        await tests.testFolders.create(workspaceId, payload);
      }
      await loadFolders();
      showFolderForm = false;
    } catch (error) {
      surfaceError(error, { context: 'saveFolder' });
    }
  }

  async function handleCaseSubmit() {
    caseFormError = null;
    const isBdd = caseFormData.format === 'bdd';
    if (isBdd && !caseFormData.gherkin.trim()) {
      caseFormError = t('testing.gherkinRequired');
      return;
    }
    try {
      const payload = {
        title: caseFormData.title,
        preconditions: caseFormData.preconditions,
        priority: caseFormData.priority,
        status: caseFormData.status,
        estimated_duration: hoursMinutesToSeconds(
          parseInt(String(caseFormData.estimated_hours)) || 0,
          parseInt(String(caseFormData.estimated_minutes)) || 0
        ),
        folder_id: editingCase ? editingCase.folder_id : selectedFolder
      };

      if (isBdd) {
        // The scenario name is the title's source of truth: send Gherkin and
        // let the backend derive (create) or re-sync (edit) the title.
        if (!editingCase) {
          payload.format = 'bdd';
          payload.gherkin = caseFormData.gherkin;
          delete payload.title;
        } else {
          payload.gherkin = caseFormData.gherkin;
          delete payload.title;
        }
      }

      if (editingCase) {
        await tests.testCases.update(workspaceId, editingCase.id, payload);
      } else {
        await tests.testCases.create(workspaceId, payload);
      }

      // Reload both test cases and folders to update counts
      await loadTestCases(selectedFolder);
      await loadFolders();
      showCaseForm = false;
    } catch (error) {
      surfaceError(error, { context: 'saveTestCase', title: t('testing.failedToSaveCase') });
    }
  }

  async function deleteFolder(id) {
    if (!canManageTests) return;
    const ok = await confirm({
      title: t('testing.deleteFolder'),
      message: t('testing.deleteFolderConfirm'),
      confirmText: t('testing.deleteFolder'),
      variant: 'danger',
    });
    if (!ok) return;
    try {
      await tests.testFolders.delete(workspaceId, id);
      await loadFolders();
      if (selectedFolder === id) updateQueryParams({ folder: null });
      else await loadTestCases(selectedFolder);
    } catch (error) {
      surfaceError(error, { context: 'deleteFolder' });
    }
  }

  async function deleteTestCase(id) {
    if (!canManageTests) return;
    const ok = await confirm({
      title: t('testing.deleteTestCase'),
      message: t('testing.deleteTestCaseConfirm'),
      confirmText: t('testing.deleteTestCase'),
      variant: 'danger',
    });
    if (!ok) return;
    try {
      await tests.testCases.delete(workspaceId, id);
      await loadTestCases(selectedFolder);
      await loadFolders();
    } catch (error) {
      surfaceError(error, { context: 'deleteTestCase' });
    }
  }

  // Label Management
  async function openLabelsModal(testCase) {
    if (!canManageTests) return;
    selectedTestCase = testCase;
    try {
      const labels = await tests.testCases.labels.getAll(workspaceId, testCase.id);
      selectedTestCaseLabels = labels || [];
      showLabelsModal = true;
    } catch (error) {
      surfaceError(error, { context: 'loadTestCaseLabels' });
      selectedTestCaseLabels = [];
      showLabelsModal = true;
    }
  }

  function closeLabelsModal() {
    selectedTestCase = null;
    selectedTestCaseLabels = [];
    showLabelsModal = false;
  }

  async function addLabelToTestCase(labelId) {
    try {
      await tests.testCases.labels.add(workspaceId, selectedTestCase.id, labelId);
      // Reload labels for this test case
      const labels = await tests.testCases.labels.getAll(workspaceId, selectedTestCase.id);
      selectedTestCaseLabels = labels || [];
      // Reload test cases to update display
      await loadTestCases(selectedFolder);
    } catch (error) {
      surfaceError(error, { context: 'addLabelToTestCase' });
    }
  }

  async function removeLabelFromTestCase(labelId) {
    try {
      await tests.testCases.labels.remove(workspaceId, selectedTestCase.id, labelId);
      // Reload labels for this test case
      const labels = await tests.testCases.labels.getAll(workspaceId, selectedTestCase.id);
      selectedTestCaseLabels = labels || [];
      // Reload test cases to update display
      await loadTestCases(selectedFolder);
    } catch (error) {
      surfaceError(error, { context: 'removeLabelFromTestCase' });
    }
  }

  function isLabelAssigned(labelId) {
    return selectedTestCaseLabels.some(label => label.id === labelId);
  }

  // Label creation
  function showCreateLabelFormModal() {
    showCreateLabelForm = true;
    newLabelData = {
      name: '',
      color: '#3B82F6',
      description: ''
    };
  }

  async function handleCreateLabel() {
    try {
      await tests.testLabels.create(workspaceId, newLabelData);
      await loadLabels(); // Refresh the labels store
      showCreateLabelForm = false;
      // Reset form data
      newLabelData = {
        name: '',
        color: '#3B82F6',
        description: ''
      };
    } catch (error) {
      surfaceError(error, { context: 'createLabel' });
    }
  }

  // Filter labels based on search query
  function filteredLabels(labels, searchQuery) {
    if (!searchQuery) return labels;
    return labels.filter(label => 
      label.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
      (label.description && label.description.toLowerCase().includes(searchQuery.toLowerCase()))
    );
  }

  // Build dropdown menu items for test case actions
  function buildTestCaseActions(testCase) {
    if (!canManageTests) return [];
    return [
      {
        id: 'labels',
        icon: IconTags,
        title: t('common.labels'),
        onClick: () => openLabelsModal(testCase)
      },
      {
        id: 'edit',
        icon: IconEdit,
        title: t('common.edit'),
        onClick: () => showEditCaseForm(testCase)
      },
      ...($testFolders.some(folder => folder.id !== testCase.folder_id) ? [{
        id: 'move',
        testid: `test-case-move-${testCase.id}`,
        icon: IconFolder,
        title: t('common.move'),
        onClick: () => {
          movingCase = testCase;
          moveTarget = '';
        }
      }] : []),
      { type: 'divider' },
      {
        id: 'delete',
        icon: IconTrash,
        title: t('common.delete'),
        color: 'var(--ds-text-danger)',
        onClick: () => deleteTestCase(testCase.id)
      }
    ];
  }

  function exitStepsShortcutMode() {
    stepsShortcutMode = false;
    stepsShortcutInput = '';
    clearTimeout(stepsShortcutTimeout);
  }

  function scheduleStepsShortcutTimeout() {
    clearTimeout(stepsShortcutTimeout);
    stepsShortcutTimeout = setTimeout(exitStepsShortcutMode, 2000);
  }

  // Custom keyboard handler for steps navigation (S + the displayed code)
  function handleStepsKeyboard(event) {
    // Ignore if typing in input field (INPUT, TEXTAREA, SELECT, or contenteditable)
    if (isTypingInField(event) || dialogOpen || loading || loadFailed || !visibleTestCases.length || event.defaultPrevented) {
      return;
    }

    if (stepsShortcutMode) {
      const key = typeof event.key === 'string' ? event.key.toUpperCase() : '';
      if (key.length !== 1 || !STEPS_SHORTCUT_ALPHABET.includes(key)) {
        exitStepsShortcutMode();
        return;
      }

      event.preventDefault();
      const input = stepsShortcutInput + key;
      const matchIndex = stepsShortcutCodes.indexOf(input);

      if (matchIndex !== -1) {
        const testCase = visibleTestCases[matchIndex];
        exitStepsShortcutMode();
        rememberPosition(testCase);
        navigate(casePath(testCase, true));
        return;
      }

      if (stepsShortcutCodes.some((code) => code.startsWith(input))) {
        stepsShortcutInput = input;
        scheduleStepsShortcutTimeout();
        return;
      }

      exitStepsShortcutMode();
      return;
    }

    if (matchesShortcut(event, { key: 's' })) {
      event.preventDefault();
      stepsShortcutMode = true;
      stepsShortcutInput = '';
      scheduleStepsShortcutTimeout();
    }
  }

  function getFolderPath(folderId, folders = []) {
    if (folderId === null || folderId === undefined) {
      return null;
    }
    const folder = folders.find(f => f.id === folderId);
    if (!folder) return null;
    if (folder.parent_id) {
      const parent = folders.find(f => f.id === folder.parent_id);
      return parent ? `${parent.name} / ${folder.name}` : folder.name;
    }
    return folder.name;
  }

  const moveOptions = $derived(flattenFolderTree(derivedFolderTree)
    .filter(({ node }) => node.id !== movingCase?.folder_id)
    .map(({ node }) => ({ value: node.id, label: getFolderPath(node.id, $testFolders) })));

  function casePath(item, procedure = false) {
    const suffix = procedure && item.format !== 'bdd' ? '/steps' : '';
    return `/workspaces/${workspaceId}/tests/cases/${item.id}${suffix}${listQuery}`;
  }

  function rememberPosition(item, event = null) {
    if (!navigation || event?.metaKey || event?.ctrlKey || event?.shiftKey || event?.altKey) return;
    navigation.position = {
      workspaceId, query: listQuery, id: item.id,
      count: visibleTestCases.length, top: scrollRoot?.element?.scrollTop || 0
    };
  }

  function restorePosition(element, id) {
    const position = navigation?.position;
    if (position?.workspaceId !== workspaceId || position.query !== listQuery || position.id !== id) return;
    navigation.position = null;
    element.focus({ preventScroll: true });
    scrollRoot?.element?.scrollTo({ top: position.top, behavior: 'instant' });
  }

  const dragAttachment = createAttachmentKey();

  function caseRowAttrs(item) {
    const attrs = {
      'data-testid': `test-case-row-${item.id}`,
      'data-test-case-id': item.id
    };
    if (!canManageTests) return attrs;
    attrs[dragAttachment] = element => draggable({
      element,
      getInitialData: () => ({ type: 'test-case', id: item.id, folderId: item.folder_id, workspaceId }),
      onGenerateDragPreview: ({ nativeSetDragImage }) => {
        setCustomNativeDragPreview({
          nativeSetDragImage,
          getOffset: pointerOutsideOfPreview({ x: '12px', y: '8px' }),
          render: ({ container }) => {
            container.className = 'max-w-xs truncate rounded-lg border border-ds-border bg-ds-surface-raised px-3 py-2 text-sm text-ds-text shadow-md';
            container.textContent = item.title;
          }
        });
      },
      onDragStart: () => element.setAttribute('data-dragging', ''),
      onDrop: () => element.removeAttribute('data-dragging')
    });
    return attrs;
  }

  async function moveCase(id, folderId) {
    if (!canManageTests || !id || !folderId) return;
    try {
      await tests.testCases.move(workspaceId, id, { folder_id: Number(folderId), sort_order: 1000 });
      movingCase = null;
      await Promise.all([loadTestCases(selectedFolder), loadFolders()]);
    } catch (error) {
      surfaceError(error, { context: 'moveTestCase' });
    }
  }

  let contentWidth = $state(0);
  const compact = $derived(contentWidth > 0 && contentWidth < 720);
  const columns = $derived([
    ...(canManageTests && !compact ? [{ key: 'drag', label: '', width: '36px', slot: 'drag' }] : []),
    { key: 'title', label: t('common.title'), slot: 'caseTitle' },
    ...(!compact ? [
      { key: 'priority', label: t('common.priority'), slot: 'priority', width: '12%' },
      { key: 'labels', label: t('common.labels'), slot: 'labels', width: '24%' }
    ] : []),
    { key: 'procedure', label: t('testing.caseFormat'), slot: 'procedure', width: '1%' },
    ...(canManageTests ? [{ key: 'actions', label: '', width: '44px' }] : [])
  ]);
</script>

{#snippet folderNavigation()}
  <TestFolderNavigation
    {workspaceId} tree={derivedFolderTree} {selectedFolder} {allCount}
    canManage={canManageTests} {dialogOpen}
    oncreate={showAddFolderForm} onedit={showEditFolderForm} ondelete={deleteFolder}
    onmove={moveCase}
    onselect={(folder) => {
      if (folder !== selectedFolder) updateQueryParams({ folder, q: null }, { push: true });
    }}
  />
{/snippet}

{#snippet priority(item)}
  {@const option = priorities[item.priority] || priorities.medium}
  {@const PriorityIcon = option.icon}
  <span class="inline-flex items-center gap-1.5 text-ds-text-subtle text-sm">
    <PriorityIcon size={15} color={option.color} />{option.label}
  </span>
{/snippet}

{#snippet labels(item)}
  <div class="flex flex-wrap items-center gap-1">
    {#each (item.labels || []).slice(0, 2) as label (label.id)}
      <Lozenge customBg={label.color} customText="var(--ds-text)" customBorder="transparent" rounded="rounded-full">
        <span class="max-w-28 truncate" title={label.name}>{label.name}</span>
      </Lozenge>
    {/each}
    {#if item.labels?.length > 2}
      <span class="text-xs text-ds-text-subtle" title={item.labels.slice(2).map(label => label.name).join(', ')}>+{item.labels.length - 2}</span>
    {/if}
  </div>
{/snippet}

<div class="test-cases min-h-full p-4 sm:p-6" bind:clientWidth={contentWidth} data-testid="test-case-list">
  <PageHeader
    title={t('testing.testCases')}
    textStyle={styles.textStyle}
    subtitleStyle={styles.subtleTextStyle}
    subtitle={getFolderPath(selectedFolder, $testFolders) || (selectedFolder ? t('testing.selectedFolder') : t('testing.allTests'))}
    count={loading || loadFailed ? null : `${visibleTestCases.length}${hasMoreTestCases || hiddenTestCaseCount ? '+' : ''}`}
    marginClass="mb-5"
  >
    {#snippet actions()}
      {#if canManageTests}
        <Button
          onclick={showAddCaseForm} variant="primary" icon={IconPlus}
          keyboardHint={getShortcutDisplay('testCases', 'addTestCase')}
          hotkeyConfig={{ key: toHotkeyString('testCases', 'addTestCase'), guard: () => !dialogOpen }}
          dataTestid="test-case-create-button"
        >
          {t('testing.addTestCase')}
        </Button>
      {/if}
    {/snippet}
  </PageHeader>
  <div class="mb-4 flex flex-wrap items-center gap-3">
    <SearchInput
      bind:value={testCaseSearchQuery} class="min-w-40 flex-1 max-w-md"
      placeholder={t('testing.searchTestCases')} dataTestid="test-case-search"
      on_input={handleTestCaseSearchInput}
    />
    <div class="test-management-filter w-full sm:w-48">
      <LabelCombobox
        value={selectedLabelFilterId} placeholder={t('testing.allLabels')} labels={$testLabels} loading={loadingLabels}
        onSelect={({ value }) => updateQueryParams({ label: value, q: testCaseSearchQuery.trim() || null })}
      />
    </div>
    {#if filtered || testCaseSearchQuery}
      <Button variant="ghost" onclick={clearFilters} dataTestid="test-case-clear-filters">
        {t('milestones.clearFilters')}
      </Button>
    {/if}
  </div>

  {#if loading || loadFailed}
    <Panel style={styles.tableStyle()}>
      {#if loading}
        <StateDisplay type="loading" message={t('common.loading')} />
      {:else}
        <StateDisplay type="error" title={t('testing.failedToLoadTests')} onRetry={() => loadTestCases(selectedFolder)} />
      {/if}
    </Panel>
  {:else if !visibleTestCases.length}
    <EmptyState
      icon={IconFileCheck}
      title={filtered ? t('common.noResults') : t('testing.noTestCasesFound')}
      description={!filtered && canManageTests ? t('testing.createFirstTestCase') : ''}
    />
  {:else}
    <DataTable
      dense {columns} data={visibleTestCases} {priority} {labels}
      class="rounded-xl border shadow-sm"
      style={styles.tableStyle()}
      actionItems={canManageTests ? buildTestCaseActions : null}
      actionLabel={t('testing.testCaseActions')}
      actionTriggerTestid={item => `test-case-actions-${item.id}`}
      rowAttrs={caseRowAttrs}
    >
      {#snippet drag(item)}
        <span class="-mx-2 -my-2.5 flex min-h-12 cursor-grab select-none items-center justify-center text-ds-text-subtle active:cursor-grabbing"
          data-testid={`test-case-drag-${item.id}`}>
          <IconGripVertical size={16} class="pointer-events-none" />
        </span>
      {/snippet}
      {#snippet caseTitle(item)}
        <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
          <a
            href={casePath(item)} data-testid={`test-case-title-${item.id}`} use:restorePosition={item.id}
            draggable={canManageTests ? 'false' : undefined}
            onclick={event => rememberPosition(item, event)}
            class="font-medium text-ds-text hover:underline [overflow-wrap:anywhere]"
            class:line-through={item.status === 'inactive'}
          >{item.title}</a>
          {#if item.status === 'draft' || item.status === 'inactive'}
            <Lozenge color="gray" text={statuses[item.status].label} />
          {/if}
          {#if item.estimated_duration}
            <span class="text-xs text-ds-text-subtle">{formatDuration(item.estimated_duration)}</span>
          {/if}
        </div>
        {#if compact}
          <div class="mt-1 flex flex-wrap gap-1">{@render priority(item)}{@render labels(item)}</div>
        {/if}
      {/snippet}
      {#snippet procedure(item)}
        <a
          href={casePath(item, true)} data-testid={`test-case-steps-${item.id}`}
          onclick={event => rememberPosition(item, event)}
          class="steps-chip inline-flex items-center gap-2 rounded px-2 py-1 text-xs whitespace-nowrap"
        >
          {item.format === 'bdd' ? t('testing.scenario') : t('testing.steps')}
          <kbd
            data-testid={`test-case-steps-shortcut-${item.id}`}
            class="rounded border px-1 text-xs" class:shortcut-active={stepsShortcutMode}
          >{stepsShortcutMode ? shortcutById.get(item.id) : 'S'}</kbd>
        </a>
      {/snippet}
    </DataTable>
    {#if hasMoreTestCases || hiddenTestCaseCount > 0}
      <div class="flex justify-center py-6">
        <Button size="small" loading={loadingMoreTestCases} onclick={showMoreTestCases}>{t('common.loadMore')}</Button>
      </div>
    {/if}
  {/if}
</div>

{#if movingCase}
  <Modal isOpen maxWidth="max-w-md" onclose={() => movingCase = null}
    onSubmit={() => moveCase(movingCase.id, moveTarget)} submitDisabled={!moveTarget}>
    <ModalHeader title={t('common.move')} subtitle={movingCase.title} />
    <div class="p-6">
      <FormField label={t('testCase.folder')} required>
        <Select id="test-case-move-folder" bind:value={moveTarget} searchable options={moveOptions} dataTestid="test-case-move-folder" />
      </FormField>
    </div>
    <DialogFooter
      cancelLabel={t('common.cancel')} confirmLabel={t('common.move')} disabled={!moveTarget}
      onCancel={() => movingCase = null} onConfirm={() => moveCase(movingCase.id, moveTarget)}
      confirmTestid="test-case-move-confirm"
    />
  </Modal>
{/if}

<!-- Steps shortcut mode indicator -->
{#if stepsShortcutMode}
  <div class="fixed bottom-4 left-1/2 -translate-x-1/2 px-4 py-2 rounded-lg shadow-lg z-50"
       style="background-color: var(--ds-surface-raised); border: 1px solid var(--ds-border);">
    <span style="color: var(--ds-text);">{t('testing.pressToOpenSteps')}</span>
  </div>
{/if}

<!-- Folder Form Modal -->
<Modal
  isOpen={showFolderForm}
  onclose={() => showFolderForm = false}
  maxWidth="max-w-md"
  closeOnBackdropClick={false}
>
  <ModalHeader
    title={editingFolder ? t('testing.editFolder') : t('testing.addFolder')}
    showCloseButton={false}
  />
  <form onsubmit={(e) => { e.preventDefault(); handleFolderSubmit(); }}>
    <div class="p-6 pb-2">
      <FormField label={t('common.name')} required>
        <Input
          bind:value={folderFormData.name}
          required
          size="small"
        />
      </FormField>
      <FormField label={t('testing.parentFolderOptional')} helper={t('testing.subfoldersNestingNote')}>
        <Select bind:value={folderFormData.parent_id} size="small" options={[{ value: '', label: t('testing.topLevelFolder') }, ...derivedFolderTree.map(option => ({ value: option.id, label: option.name, disabled: editingFolder && option.id === editingFolder.id }))]} />
      </FormField>
      <FormField label={t('common.description')}>
        <Textarea
          bind:value={folderFormData.description}
          rows={3}
          size="small"
        />
      </FormField>
    </div>
    <DialogFooter
      cancelLabel={t('common.cancel')}
      confirmLabel={t('common.save')}
      onCancel={() => showFolderForm = false}
      onConfirm={handleFolderSubmit}
      showKeyboardHint={true}
      cancelKeyboardHint={getShortcutDisplay('testCases', 'cancelForm')}
      confirmKeyboardHint={getShortcutDisplay('testCases', 'submitForm')}
    />
  </form>
</Modal>

<!-- Test Case Form Modal -->
<Modal
  isOpen={showCaseForm}
  maxWidth="max-w-2xl"
  onSubmit={handleCaseSubmit}
  onclose={() => showCaseForm = false}
>
  <ModalHeader
    title={editingCase ? t('testing.editTestCase') : t('testing.addTestCase')}
    showCloseButton={false}
  />
  <form onsubmit={(e) => { e.preventDefault(); handleCaseSubmit(); }}>
    <div class="p-6 pb-2">
      {#if editingCase?.format === 'bdd'}
        <div class="mb-4 flex items-center gap-2">
          <Lozenge text={t('testing.formatBDD')} />
          <span class="text-xs" style="color: var(--ds-text-subtle);">{t('testing.formatImmutableNote')}</span>
        </div>
      {/if}

      <FormField label={t('common.title')} required={caseFormData.format !== 'bdd'}>
        <Input
          bind:value={caseFormData.title}
          required={caseFormData.format !== 'bdd'}
          disabled={caseFormData.format === 'bdd'}
          size="small"
          dataTestid="test-case-title"
        />
        {#if caseFormData.format === 'bdd'}
          <p class="text-xs mt-1" style="color: var(--ds-text-subtle);">{t('testing.titleFromScenarioNote')}</p>
        {/if}
      </FormField>

      <!-- Priority, Status, and Duration row -->
      <div class="grid grid-cols-3 gap-4 mb-4">
        <FormField label={t('common.priority')} class="mb-0">
          <Select bind:value={caseFormData.priority} size="small" options={Object.values(priorities)} />
        </FormField>
        <FormField label={t('common.status')} class="mb-0">
          <Select bind:value={caseFormData.status} size="small" options={Object.values(statuses)} />
        </FormField>
        <FormField label={t('testing.estimatedDuration')} class="mb-0">
          <div class="flex items-center gap-2">
            <Input
              type="number"
              min="0"
              bind:value={caseFormData.estimated_hours}
              size="small"
              class="w-16"
            />
            <span class="text-sm" style="color: var(--ds-text-subtle);">h</span>
            <Input
              type="number"
              min="0"
              max="59"
              bind:value={caseFormData.estimated_minutes}
              size="small"
              class="w-16"
            />
            <span class="text-sm" style="color: var(--ds-text-subtle);">m</span>
          </div>
        </FormField>
      </div>

      <!-- Format picker (creation only — the backend has no format conversion) -->
      {#if !editingCase}
        <FormField label={t('testing.caseFormat')}>
          <Select
            bind:value={caseFormData.format}
            size="small"
            options={[
              { value: 'steps', label: t('testing.formatSteps') },
              { value: 'bdd', label: t('testing.formatBDD') }
            ]}
          />
        </FormField>
      {/if}

      {#if caseFormData.format === 'bdd'}
        <FormField label={t('testing.gherkinLabel')} required>
          <GherkinField bind:value={caseFormData.gherkin} {workspaceId} />
        </FormField>
      {/if}

      <FormField label={t('testing.preconditions')}>
        <Textarea
          bind:value={caseFormData.preconditions}
          rows={3}
          placeholder={t('testing.preconditionsPlaceholder')}
          size="small"
          data-testid="test-case-preconditions"
        />
      </FormField>

      <!-- Information for new test cases -->
      {#if !editingCase && caseFormData.format !== 'bdd'}
        <div class="mb-6">
          <p class="text-sm" style="color: var(--ds-text-subtle);">
            {t('testing.testCaseStepsInfo')}
          </p>
        </div>
      {/if}

      {#if caseFormError}
        <p class="mb-4 text-sm" style="color: var(--ds-text-danger);" data-testid="test-case-form-error">
          {caseFormError}
        </p>
      {/if}
    </div>
    <DialogFooter
      cancelLabel={t('common.cancel')}
      confirmLabel={editingCase ? t('common.save') : t('common.create')}
      onCancel={() => showCaseForm = false}
      onConfirm={handleCaseSubmit}
      showKeyboardHint={true}
      confirmTestid="test-case-submit"
    />
  </form>
</Modal>



<!-- Test Case Labels Modal -->
<Modal
  isOpen={showLabelsModal && selectedTestCase}
  maxWidth="max-w-2xl"
  onclose={closeLabelsModal}
>
  <div class="max-h-[80vh] flex flex-col">
    <!-- Header -->
    <ModalHeader
      title={`${t('testing.manageLabels')}: ${selectedTestCase?.title || ''}`}
      subtitle={t('testing.clickLabelsToAssign')}
      onClose={closeLabelsModal}
    />

      <!-- Content -->
      <div class="flex-1 overflow-y-auto p-6">
        <div class="space-y-4">
          <!-- Search and create new label -->
          <div class="mb-6 space-y-2">
            <TextField
              label={t('testing.searchExistingLabels')}
              labelSize="xs"
              labelClass=""
              labelColor="subtle"
              placeholder={t('testing.searchLabelsPlaceholder')}
              bind:value={labelSearchQuery}
              size="small"
            />
            <div class="flex items-center justify-between pt-2 text-sm" style="color: var(--ds-text-subtle);">
              <span>{t('testing.cantFindLabel')}</span>
              <Button
                variant="ghost"
                onclick={showCreateLabelFormModal}
                icon={IconPlus}
                size="small"
                style="color: var(--ds-interactive);"
              >
                {t('testing.newLabel')}
              </Button>
            </div>
          </div>

          <!-- Create New Label Form -->
          {#if showCreateLabelForm}
            <Panel padding="default" rounded="md">
              <h4 class="mb-3" style="color: var(--ds-text);">{t('testing.createNewLabel')}</h4>
              <form onsubmit={(e) => { e.preventDefault(); handleCreateLabel(); }} class="space-y-3">
                <TextField
                  label={t('common.name')}
                  labelSize="xs"
                  labelClass="mb-1"
                  bind:value={newLabelData.name}
                  required
                  placeholder={t('testing.enterLabelName')}
                  size="small"
                />
                <div class="flex gap-3">
                  <div class="flex-1">
                    <Label class="block text-xs mb-1">{t('common.color')}</Label>
                    <div class="flex items-center gap-3">
                      <!-- Color Preview Circle -->
                      <div
                        class="w-8 h-8 rounded-full border-2 flex-shrink-0"
                        style="background-color: {newLabelData.color}; border-color: var(--ds-border-bold);"
                      ></div>

                      <!-- Color Palette -->
                      <div class="flex flex-wrap gap-1.5">
                        {#each ['#EF4444', '#F59E0B', '#10B981', '#3B82F6', '#8B5CF6', '#EC4899', '#6B7280', '#DC2626', '#F97316', '#059669', '#0EA5E9', '#7C3AED', '#DB2777', '#4B5563'] as color}
                          <button
                            type="button"
                            onclick={() => newLabelData.color = color}
                            class="w-6 h-6 rounded-full border-2 transition-all hover:scale-110 {newLabelData.color === color ? 'ring-2' : ''}"
                            style="background-color: {color}; border-color: {newLabelData.color === color ? 'var(--ds-border-bold)' : 'var(--ds-border)'}; {newLabelData.color === color ? '--tw-ring-color: var(--ds-border);' : ''}"
                            aria-label={t('testing.selectColor', { color })}
                          ></button>
                        {/each}

                        <!-- Custom Color Input -->
                        <div class="relative">
                          <input
                            type="color"
                            bind:value={newLabelData.color}
                            class="w-6 h-6 rounded-full border-2 cursor-pointer opacity-0 absolute inset-0"
                            style="border-color: var(--ds-border);"
                            aria-label={t('testing.customColorPicker')}
                          />
                          <div class="w-6 h-6 rounded-full border-2 cursor-pointer flex items-center justify-center text-xs font-semibold" style="border-color: var(--ds-border); color: var(--ds-text-subtle); background: linear-gradient(45deg, #ff0000 25%, #ffff00 25%, #ffff00 50%, #00ff00 50%, #00ff00 75%, #0000ff 75%);">
                            +
                          </div>
                        </div>
                      </div>
                    </div>
                  </div>
                  <TextField
                    class="flex-2"
                    label={t('common.description')}
                    labelSize="xs"
                    labelClass="mb-1"
                    bind:value={newLabelData.description}
                    placeholder={t('testing.optionalDescription')}
                    size="small"
                  />
                </div>
                <div class="flex gap-2 pt-2">
                  <Button
                    type="submit"
                    variant="primary"
                    size="small"
                  >
                    {t('common.create')}
                  </Button>
                  <Button
                    type="button"
                    variant="default"
                    onclick={() => showCreateLabelForm = false}
                    size="small"
                  >
                    {t('common.cancel')}
                  </Button>
                </div>
              </form>
            </Panel>
          {/if}

          <!-- Labels List -->
          {#if $testLabels && $testLabels.length > 0}
            {@const filtered = filteredLabels($testLabels, labelSearchQuery)}
            {#if filtered.length > 0}
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                {#each filtered as label}
                  {@const isAssigned = isLabelAssigned(label.id)}
                  <button
                    onclick={() => isAssigned ? removeLabelFromTestCase(label.id) : addLabelToTestCase(label.id)}
                    class="flex items-center gap-3 p-3 border rounded transition-all hover:shadow-sm {isAssigned ? 'ring-2 ring-opacity-50' : 'hover:border-ds-border-bold'}"
                    style="
                      border-color: {isAssigned ? label.color : 'var(--ds-border)'};
                      ring-color: {isAssigned ? label.color : 'transparent'};
                      background-color: {isAssigned ? label.color + '10' : 'var(--ds-surface)'};
                    "
                  >
                    <div
                      class="w-4 h-4 rounded-full flex-shrink-0"
                      style="background-color: {label.color};"
                    ></div>
                    <div class="flex-1 text-left">
                      <div style="color: var(--ds-text);">{label.name}</div>
                      {#if label.description}
                        <DescriptionText as="div">{label.description}</DescriptionText>
                      {/if}
                    </div>
                    {#if isAssigned}
                      <div class="text-xs px-2 py-1 rounded" style="background: var(--ds-status-success-bg); color: var(--ds-status-success-text);">
                        {t('testing.assigned')}
                      </div>
                    {:else}
                      <div class="text-xs px-2 py-1 rounded" style="color: var(--ds-text-subtle); background-color: var(--ds-background-neutral);">
                        {t('testing.clickToAssign')}
                      </div>
                    {/if}
                  </button>
                {/each}
              </div>
            {:else}
              <EmptyState
                icon={IconTags}
                title={t('testing.noLabelsMatchSearch')}
                description={t('testing.adjustSearchOrCreate')}
              />
            {/if}
          {:else}
            <EmptyState
              icon={IconTags}
              title={t('testing.noLabelsAvailable')}
              description={t('testing.createFirstLabel')}
            />
          {/if}
        </div>
      </div>

    <!-- Footer -->
    <DialogFooter
      cancelLabel={t('common.done')}
      onCancel={closeLabelsModal}
      class="shrink-0"
    >
      {#snippet extra()}
        <div class="text-sm" style="color: var(--ds-text-subtle);">
          {t('testing.labelsAssigned', { count: selectedTestCaseLabels.length })}
        </div>
      {/snippet}
    </DialogFooter>
  </div>
</Modal>

<style>
  .test-cases :global(tbody:has(tr[data-dragging])) {
    pointer-events: none;
  }

  .test-cases :global(tr[data-dragging]) {
    opacity: 0.5;
  }

  kbd {
    color: var(--ds-text-subtle);
    background: var(--ds-surface);
    border-color: var(--ds-border);
  }
  kbd.shortcut-active {
    color: var(--ds-text-inverse);
    background: var(--ds-interactive);
    border-color: var(--ds-interactive);
  }

  .steps-chip {
    background-color: var(--ds-background-neutral);
    color: var(--ds-text);
  }

  .steps-chip:hover {
    background-color: var(--ds-background-neutral-hovered);
  }
</style>
