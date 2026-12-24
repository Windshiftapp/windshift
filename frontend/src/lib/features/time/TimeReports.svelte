<script>
  import FragmentSlot from '../../components/FragmentSlot.svelte';
  import { onMount } from 'svelte';
  import { customerOrganisations } from '../../api/portal.js';
  import { time } from '../../api/time.js';
  import Button from '../../components/Button.svelte';
  import Card from '../../components/Card.svelte';
  import DataTable from '../../components/DataTable.svelte';
  import Input from '../../components/Input.svelte';
  import TextField from '../../components/TextField.svelte';
  import BasePicker from '../../pickers/BasePicker.svelte';
  import PageHeader from '../../layout/PageHeader.svelte';
  import Modal from '../../dialogs/Modal.svelte';
  import ModalHeader from '../../dialogs/ModalHeader.svelte';
  import Filter from '@lucide/svelte/icons/filter';
  import Download from '@lucide/svelte/icons/download';
  import FileText from '@lucide/svelte/icons/file-text';
  import Save from '@lucide/svelte/icons/save';
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import Clock from '@lucide/svelte/icons/clock';
  import Hash from '@lucide/svelte/icons/hash';
  import TrendingUp from '@lucide/svelte/icons/trending-up';
  import Briefcase from '@lucide/svelte/icons/briefcase';
  import Users from '@lucide/svelte/icons/users';
  import PieChart from '@lucide/svelte/icons/pie-chart';
  import StatCard from '../../components/StatCard.svelte';
  import { formatDurationMinutes } from '../../utils/timeUtils.js';
  import Chart from '../../widgets/Chart.svelte';
  import { t } from '../../stores/i18n.svelte.js';
  import { surfaceError, successToast } from '../../stores/toasts.svelte.js';
  import { savedTimeReports } from '../../stores/savedTimeReports.svelte.js';
  import { currentRoute, navigate } from '../../router.js';
  import { customerDisplayName, customerOrganisationName } from '../../utils/customerLabel.js';
  import { formatDateOnly, getUserTimezone } from '../../utils/dateFormatter.js';
  import { formatAuthenticatedInstant } from '../../utils/authenticatedDateFormatter.js';
  import { authStore } from '../../stores/auth.svelte.js';
  import { dateKeyInZone, monthBoundsInZone } from '../../utils/worklogTimezone.js';
  import { openMarkdownPrintView } from '../print/markdownPrintWindow.js';
  import { buildTimeReportMarkdown } from './timeReportMarkdown.js';
  import { buildSummary, buildMemberBreakdown, buildDailyChartData } from './timeReportAggregates.js';
  import { defaultSavedReportName, savedReportFilterDescription } from './savedTimeReportFilters.js';
  import SavedReportsPanel from './SavedReportsPanel.svelte';
  import { timeReportChatContext } from '../chat/chatContext.js';

  // Reports group and label worklogs by civil date in the reporting timezone,
  // derived from the stored timestamps and split at local midnight.
  const reportTimezone = $derived(getUserTimezone(authStore?.currentUser));

  // Raw entries are paged (WI-1449): statistics derive from the server
  // aggregate, the tables mount a bounded window, and exports fetch the
  // remaining pages on demand.
  const ENTRY_PAGE_SIZE = 100;
  const EXPORT_PAGE_SIZE = 1000;
  let worklogs = $state([]);
  let entryTotal = $state(0);
  let loadingMoreEntries = $state(false);
  let customers = $state([]);
  let projects = $state([]);
  let loading = $state(false);
  let exportLoading = $state(false);

  // Mode: 'personal' or 'project'
  let mode = $state('personal');

  // Personal mode filters
  let filters = $state({
    customer_id: '',
    project_id: '',
    date_from: '',
    date_to: '',
    description_filter: ''
  });

  // Project mode state
  let selectedProjectId = $state('');
  let projectDateFrom = $state('');
  let projectDateTo = $state('');
  let projectAggregate = $state({ daily: [], totals: [] });
  let projectLoading = $state(false);

  let lastPersonalQueryKey = $state(null);
  let appliedPersonalQuery = $state.raw(null);
  let lastProjectQueryKey = $state(null);
  let appliedProjectQuery = $state.raw(null);
  let submittedPersonalQueryKey = $state(null);
  let submittedProjectQueryKey = $state(null);
  let saveModalOpen = $state(false);
  let saveName = $state('');
  let saveError = $state('');
  let savingReport = $state(false);
  let appliedReportQuery = $state(null);
  let handledRunRequest = $state(savedTimeReports.runRequest.nonce);
  let personalLoadGeneration = 0;
  let projectLoadGeneration = 0;
  let projectsLoaded = $state(false);

  $effect(() => {
    const query = mode === 'project' ? appliedProjectQuery : appliedPersonalQuery;
    if (!query) return;
    const context = {
      project_id: query.project_id,
      date_from: query.date_from,
      date_to: query.date_to,
      ...(mode === 'personal' ? { customer_id: query.customer_id, mine_only: true } : {}),
    };
    timeReportChatContext.current = context;
    return () => {
      if (timeReportChatContext.current === context) timeReportChatContext.current = null;
    };
  });

  // Summary data (personal mode)
  let summary = $state({
    totalHours: 0,
    totalEntries: 0,
    averageHoursPerDay: 0,
    topProject: null,
    topCustomer: null
  });

  // Derived: managed projects
  const managedProjects = $derived(projects.filter(p => p.is_manager));
  const hasManagerAccess = $derived(managedProjects.length > 0);

  // Derived: selected project details
  const reportProject = $derived(managedProjects.find(p => p.id === Number(appliedProjectQuery?.project_id)));

  // Project mode computed data
  const projectSummary = $derived.by(() => {
    if (projectAggregate.totals.length === 0) {
      return { totalHours: 0, budgetPercent: null, budgetLabel: '', contributors: 0, avgPerDay: 0 };
    }

    const totalMinutes = projectAggregate.totals.reduce((sum, t) => sum + t.duration_minutes, 0);
    const totalHours = Math.round((totalMinutes / 60) * 100) / 100;

    // All-time total hours from the project catalog (unaffected by date filters)
    const allTimeTotal = reportProject?.total_hours
      ? Math.round(reportProject.total_hours * 100) / 100
      : totalHours;

    // Budget from project settings
    let budgetPercent = null;
    let budgetLabel = '';
    const maxHours = reportProject?.settings?.max_hours;
    if (maxHours && maxHours > 0) {
      budgetPercent = Math.round((allTimeTotal / maxHours) * 100);
      budgetLabel = `${allTimeTotal} / ${maxHours}h (${budgetPercent}%)`;
    }

    // Unique contributors
    const uniqueUsers = new Set(projectAggregate.totals.map(t => t.user_id).filter(Boolean));
    const contributors = uniqueUsers.size;

    // Avg hours per day
    let avgPerDay = 0;
    if (appliedProjectQuery) {
      const { date_from, date_to } = appliedProjectQuery;
      const daysDiff = Math.ceil((Date.parse(date_to) - Date.parse(date_from)) / 86400000) + 1;
      avgPerDay = Math.round((totalHours / daysDiff) * 100) / 100;
    }

    return { totalHours, budgetPercent, budgetLabel, contributors, avgPerDay };
  });

  // Member breakdown derives from the server aggregate (duration totals per
  // user; active days from the day-split groups).
  const memberBreakdown = $derived(buildMemberBreakdown(projectAggregate.daily, projectAggregate.totals));

  // Daily hours chart data from the day-split aggregate groups.
  const dailyChartData = $derived(buildDailyChartData(projectAggregate.daily));

  const memberColumns = $derived([
    { key: 'user_name', label: t('time.reports.member') },
    { key: 'hours', label: t('time.reports.hoursLogged'), render: (m) => `${m.hours}h` },
    { key: 'entries', label: t('time.reports.entries') },
    { key: 'avgPerDay', label: t('time.reports.avgPerDay'), render: (m) => `${m.avgPerDay}h` }
  ]);

  const reportColumns = $derived([
    { key: 'date', label: t('common.date'), render: (w) => formatDateOnly(dateKeyInZone(w.start_time, reportTimezone)) },
    { key: 'customer_name', label: t('time.reports.customer'), render: (w) => customerDisplayName(w.customer_name, w.customer_builtin_key, t) },
    { key: 'project_name', label: t('time.reports.project'), slot: 'project' },
    { key: 'description', label: t('common.description') },
    { key: 'time', label: t('common.time'), slot: 'time' },
    { key: 'duration_minutes', label: t('time.duration'), slot: 'duration' }
  ]);

  onMount(async () => {
    void savedTimeReports.ensureLoaded();
    await Promise.all([loadCustomers(), loadProjects()]);

    const routedId = $currentRoute.query?.report;
    if (routedId) {
      await savedTimeReports.ensureLoaded();
      const routedReport = savedTimeReports.reports.find(
        (report) => String(report.id) === String(routedId)
      );
      if (routedReport) {
        setDefaultDateRange({
          personal: routedReport.mode !== 'personal',
          project: routedReport.mode !== 'project',
        });
        return;
      }
    }
    setDefaultDateRange();
    await loadReports();
  });

  function setDefaultDateRange({ personal = true, project = true } = {}) {
    const { from, to } = monthBoundsInZone(reportTimezone);
    if (personal) {
      filters.date_from = from;
      filters.date_to = to;
    }
    if (project) {
      projectDateFrom = from;
      projectDateTo = to;
    }
  }

  function loadDefaultReport() {
    setDefaultDateRange();
    void loadReports();
  }

  function ensurePersonalReportLoaded() {
    if (lastPersonalQueryKey !== null) return;
    if (!filters.date_from || !filters.date_to) loadDefaultReport();
    else void loadReports();
  }

  async function loadCustomers() {
    try {
      customers = (await customerOrganisations.getAll()) || [];
    } catch (error) {
      console.error('Failed to load customers:', error);
      customers = [];
    }
  }

  async function loadProjects() {
    try {
      projects = (await time.projects.getAll()) || [];
    } catch (error) {
      console.error('Failed to load projects:', error);
      projects = [];
    } finally {
      projectsLoaded = true;
    }
  }

  async function loadReports({ submitted = false } = {}) {
    if (!filters.date_from || !filters.date_to) {
      return;
    }
    const queryKey = personalQueryKey();
    const generation = ++personalLoadGeneration;
    loading = true;
    try {
      const query = { ...filters, timezone: reportTimezone, mine: true };
      const [aggregate, page] = await Promise.all([
        time.worklogs.aggregate(query),
        time.worklogs.getPage({ ...query, page_size: ENTRY_PAGE_SIZE, page: 1 }),
      ]);
      if (generation !== personalLoadGeneration) return;
      summary = buildSummary(aggregate?.totals, { dateFrom: query.date_from, dateTo: query.date_to });
      worklogs = page?.data || [];
      entryTotal = page?.pagination?.total_items ?? page?.pagination?.total ?? worklogs.length;
      appliedPersonalQuery = query;
      lastPersonalQueryKey = queryKey;
      if (submitted) submittedPersonalQueryKey = queryKey;
    } catch (error) {
      console.error('Failed to load reports:', error);
    } finally {
      if (generation === personalLoadGeneration) loading = false;
    }
  }

  async function loadMoreEntries() {
    if (loading || loadingMoreEntries || !appliedPersonalQuery) return;
    const generation = personalLoadGeneration;
    const nextPage = Math.floor(worklogs.length / ENTRY_PAGE_SIZE) + 1;
    loadingMoreEntries = true;
    try {
      const page = await time.worklogs.getPage(
        { ...appliedPersonalQuery, page_size: ENTRY_PAGE_SIZE, page: nextPage }
      );
      if (generation !== personalLoadGeneration) return;
      worklogs = [...worklogs, ...(page?.data || [])];
      entryTotal = page?.pagination?.total_items ?? page?.pagination?.total ?? entryTotal;
    } catch (error) {
      console.error('Failed to load more worklogs:', error);
    } finally {
      loadingMoreEntries = false;
    }
  }

  // Fetches every remaining entry page (server-side paging, large pages) for
  // the CSV/PDF exports, which keep their full raw-entry contract.
  async function fetchReportEntries(query) {
    const seen = new Set();
    const rows = [];
    let page = 1;
    let totalPages = 1;
    while (page <= totalPages) {
      const params = { ...query, page_size: EXPORT_PAGE_SIZE, page };
      const document = query.mine
        ? await time.worklogs.getPage(params)
        : await time.projects.getWorklogsPage(query.project_id, params);
      for (const row of document?.data || []) {
        const key = row.id ?? `${row.user_id}:${row.start_time}:${row.end_time}:${row.description}`;
        if (seen.has(key)) continue;
        seen.add(key);
        rows.push(row);
      }
      totalPages = document?.pagination?.total_pages || 1;
      page += 1;
    }
    return rows;
  }

  async function loadProjectWorklogs({ submitted = false } = {}) {
    if (!selectedProjectId) {
      projectAggregate = { daily: [], totals: [] };
      return;
    }
    if (!projectDateFrom || !projectDateTo) {
      return;
    }
    const queryKey = projectQueryKey();
    const generation = ++projectLoadGeneration;
    projectLoading = true;
    try {
      const dateFilters = {
        timezone: reportTimezone,
        project_id: selectedProjectId,
        date_from: projectDateFrom,
        date_to: projectDateTo,
      };
      const aggregate = await time.worklogs.aggregate(dateFilters);
      if (generation !== projectLoadGeneration) return;
      appliedProjectQuery = dateFilters;
      projectAggregate = aggregate || { daily: [], totals: [] };
      lastProjectQueryKey = queryKey;
      if (submitted) submittedProjectQueryKey = queryKey;
    } catch (error) {
      console.error('Failed to load project worklogs:', error);
    } finally {
      if (generation === projectLoadGeneration) projectLoading = false;
    }
  }

  /** @returns {string} */
  function personalQueryKey() {
    return JSON.stringify({
      customer_id: filters.customer_id ?? '',
      project_id: filters.project_id ?? '',
      date_from: filters.date_from,
      date_to: filters.date_to,
    });
  }

  function projectQueryKey() {
    return JSON.stringify({
      project_id: selectedProjectId ?? '',
      date_from: projectDateFrom,
      date_to: projectDateTo,
    });
  }

  async function applySavedReport(report) {
    if (report.mode === 'project') {
      if (projectsLoaded && !hasManagerAccess) {
        mode = 'personal';
        ensurePersonalReportLoaded();
        return;
      }
      mode = 'project';
      selectedProjectId = report.project_id ?? '';
      projectDateFrom = report.date_from;
      projectDateTo = report.date_to;
      await loadProjectWorklogs();
      return;
    }
    mode = 'personal';
    filters = {
      customer_id: report.customer_id ?? '',
      project_id: report.project_id ?? '',
      date_from: report.date_from,
      date_to: report.date_to,
      description_filter: report.description_filter ?? '',
    };
    await loadReports();
  }

  $effect(() => {
    if (!savedTimeReports.loaded) return;
    const raw = $currentRoute.query?.report;
    if (!raw) {
      appliedReportQuery = null;
      return;
    }
    if (raw === appliedReportQuery) return;
    const report = savedTimeReports.reports.find((entry) => String(entry.id) === String(raw));
    if (!report) {
      if (!filters.date_from && mode === 'personal') loadDefaultReport();
      return;
    }
    appliedReportQuery = raw;
    void applySavedReport(report);
  });

  $effect(() => {
    const request = savedTimeReports.runRequest;
    if (!request?.id || request.nonce === handledRunRequest) return;
    if (!savedTimeReports.loaded) return;
    if (String($currentRoute.query?.report) !== String(request.id)) return;
    const report = savedTimeReports.reports.find((entry) => String(entry.id) === String(request.id));
    if (!report) return;
    handledRunRequest = request.nonce;
    void applySavedReport(report);
  });

  $effect(() => {
    if (projectsLoaded && mode === 'project' && !hasManagerAccess) {
      mode = 'personal';
      ensurePersonalReportLoaded();
    }
  });

  /**
   * @returns {null | {
   *   mode: 'personal' | 'project',
   *   customer_id: number | null,
   *   customer_name: string,
   *   project_id: number | null,
   *   project_name: string,
   *   date_from: string,
   *   date_to: string,
   *   description_filter: string,
   * }}
   */
  function currentReportDefinition() {
    if (mode === 'project') {
      if (!selectedProjectId || !projectDateFrom || !projectDateTo) return null;
      return {
        mode: 'project',
        customer_id: null,
        customer_name: '',
        project_id: Number(selectedProjectId),
        project_name: reportProject?.name ?? '',
        date_from: projectDateFrom,
        date_to: projectDateTo,
        description_filter: '',
      };
    }
    if (!filters.date_from || !filters.date_to) return null;
    const customer = customers.find(
      (entry) => String(entry.id) === String(filters.customer_id)
    );
    const project = projects.find((entry) => String(entry.id) === String(filters.project_id));
    return {
      mode: 'personal',
      customer_id: filters.customer_id ? Number(filters.customer_id) : null,
      customer_name: customer ? customerOrganisationName(customer, t) : '',
      project_id: filters.project_id ? Number(filters.project_id) : null,
      project_name: project?.name ?? '',
      date_from: filters.date_from,
      date_to: filters.date_to,
      description_filter: filters.description_filter ?? '',
    };
  }

  function openSaveDialog() {
    const definition = currentReportDefinition();
    if (!definition) return;
    saveName = defaultSavedReportName(definition, t);
    saveError = '';
    saveModalOpen = true;
  }

  async function saveReport() {
    const name = saveName.trim();
    if (!name) {
      saveError = t('time.reports.reportNameRequired');
      return;
    }
    const definition = currentReportDefinition();
    if (!definition) return;

    savingReport = true;
    saveError = '';
    try {
      await savedTimeReports.create({ ...definition, name });
      saveModalOpen = false;
      successToast(t('time.reports.savedReportCreated'));
    } catch (error) {
      saveError = error.message || t('time.reports.failedToSaveReport');
    } finally {
      savingReport = false;
    }
  }

  async function applyFilters() {
    await loadReports({ submitted: true });
  }

  async function applyProjectFilters() {
    await loadProjectWorklogs({ submitted: true });
  }

  function clearFilters() {
    submittedPersonalQueryKey = null;
    const { from, to } = monthBoundsInZone(reportTimezone);
    filters = {
      customer_id: '',
      project_id: '',
      date_from: from,
      date_to: to,
      description_filter: ''
    };
    loadReports();
  }

  function formatDuration(minutes) {
    return formatDurationMinutes(minutes);
  }

  function formatTime(unixTimestamp) {
    return formatAuthenticatedInstant(unixTimestamp * 1000, { hour: '2-digit', minute: '2-digit', hour12: false });
  }

  function worklogCustomerName(worklog) {
    return customerDisplayName(worklog.customer_name, worklog.customer_builtin_key, t);
  }

  function topCustomerName() {
    return summary.topCustomer
      ? customerDisplayName(summary.topCustomer.name, summary.topCustomer.builtinKey, t)
      : '';
  }

  // Export functions
  async function exportToCSV() {
    exportLoading = true;
    try {
      if (mode === 'project') await exportProjectCSV();
      else await exportPersonalCSV();
    } catch (error) {
      surfaceError(error, { context: 'exportTimeReportCsv' });
    } finally {
      exportLoading = false;
    }
  }

  async function exportPersonalCSV() {
    const query = appliedPersonalQuery;
    const allEntries = await fetchReportEntries(query);
    if (query !== appliedPersonalQuery) return;
    const headers = ['Date', 'Customer', 'Project', 'Description', 'Start Time', 'End Time', 'Duration (hours)'];
    /** @type {(string | number)[][]} */
    const csvData = [headers];

    allEntries.forEach(worklog => {
      csvData.push([
        dateKeyInZone(worklog.start_time, reportTimezone),
        worklogCustomerName(worklog),
        worklog.project_name,
        worklog.description,
        formatTime(worklog.start_time),
        formatTime(worklog.end_time),
        (worklog.duration_minutes / 60).toFixed(2)
      ]);
    });

    csvData.push([]);
    csvData.push(['Summary']);
    csvData.push(['Total Hours', '', '', '', '', '', summary.totalHours]);
    csvData.push(['Total Entries', '', '', '', '', '', summary.totalEntries]);
    if (summary.topProject) {
      csvData.push(['Top Project', '', summary.topProject.name, '', '', '', summary.topProject.hours]);
    }
    if (summary.topCustomer) {
      csvData.push(['Top Customer', topCustomerName(), '', '', '', '', summary.topCustomer.hours]);
    }

    downloadCSV(csvData, `time-report-${query.date_from}-to-${query.date_to}.csv`);
  }

  async function exportProjectCSV() {
    const query = appliedProjectQuery;
    const allEntries = await fetchReportEntries(query);
    if (query !== appliedProjectQuery) return;
    const headers = ['Date', 'Member', 'Customer', 'Project', 'Description', 'Start Time', 'End Time', 'Duration (hours)'];
    /** @type {(string | number)[][]} */
    const csvData = [headers];

    allEntries.forEach(worklog => {
      csvData.push([
        dateKeyInZone(worklog.start_time, reportTimezone),
        worklog.user_name || 'Unknown',
        worklogCustomerName(worklog),
        worklog.project_name,
        worklog.description,
        formatTime(worklog.start_time),
        formatTime(worklog.end_time),
        (worklog.duration_minutes / 60).toFixed(2)
      ]);
    });

    csvData.push([]);
    csvData.push(['Summary']);
    csvData.push(['Total Hours', '', '', '', '', '', '', projectSummary.totalHours]);
    csvData.push(['Contributors', '', '', '', '', '', '', projectSummary.contributors]);

    csvData.push([]);
    csvData.push(['Member Breakdown']);
    csvData.push(['Member', 'Hours', 'Entries', 'Avg/Day']);
    memberBreakdown.forEach(m => {
      csvData.push([m.user_name, m.hours, m.entries, m.avgPerDay]);
    });

    const projectName = reportProject?.name || 'project';
    downloadCSV(csvData, `project-report-${projectName}-${query.date_from}-to-${query.date_to}.csv`);
  }

  function downloadCSV(csvData, filename) {
    const csvContent = csvData.map(row => row.map(field => `"${field}"`).join(',')).join('\n');
    const blob = new Blob([csvContent], { type: 'text/csv;charset=utf-8;' });
    const link = document.createElement('a');
    const url = URL.createObjectURL(blob);
    link.setAttribute('href', url);
    link.setAttribute('download', filename);
    link.style.visibility = 'hidden';
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);
  }

  async function exportToPDF() {
    exportLoading = true;

    try {
      if (mode === 'project') {
        await exportProjectPDF();
      } else {
        await exportPersonalPDF();
      }
    } catch (error) {
      surfaceError(error, { context: 'exportTimeReportPdf' });
    } finally {
      exportLoading = false;
    }
  }

  async function exportPersonalPDF() {
    const query = appliedPersonalQuery;
    const allEntries = await fetchReportEntries(query);
    if (query !== appliedPersonalQuery) return;
    const report = buildTimeReportMarkdown({
      title: 'Time Tracking Report',
      period: {
        from: query.date_from,
        to: query.date_to,
      },
      generated: formatAuthenticatedInstant(new Date(), { year: 'numeric', month: 'short', day: 'numeric' }),
      summary: [
        { label: 'Total Hours', value: `${summary.totalHours}h` },
        { label: 'Total Entries', value: summary.totalEntries },
        { label: 'Average Hours per Day', value: `${summary.averageHoursPerDay}h` },
        { label: 'Top Project', value: `${summary.topProject?.name || 'N/A'} (${summary.topProject?.hours || 0}h)` },
        { label: 'Top Customer', value: `${topCustomerName() || 'N/A'} (${summary.topCustomer?.hours || 0}h)` },
      ],
      entries: allEntries.map((worklog) => ({
        heading: `${formatDateOnly(dateKeyInZone(worklog.start_time, reportTimezone))} — ${worklog.project_name}`,
        fields: [
          { label: 'Customer', value: worklogCustomerName(worklog) },
          { label: 'Duration', value: formatDuration(worklog.duration_minutes) },
          { label: 'Description', value: worklog.description },
          { label: 'Time', value: `${formatTime(worklog.start_time)} – ${formatTime(worklog.end_time)}` },
        ],
      })),
      totalSummary: `Grand Total: ${summary.totalHours} hours across ${summary.totalEntries} entries.`,
    });

    openTimeReport(report, 'Time Tracking Report');
  }

  async function exportProjectPDF() {
    const query = appliedProjectQuery;
    const allEntries = await fetchReportEntries(query);
    if (query !== appliedProjectQuery) return;
    const projectName = reportProject?.name || 'Project';
    const summaryRows = [
      { label: 'Total Hours', value: `${projectSummary.totalHours}h` },
      { label: 'Contributors', value: projectSummary.contributors },
      { label: 'Avg Hours/Day', value: `${projectSummary.avgPerDay}h` },
    ];
    if (projectSummary.budgetLabel) {
      summaryRows.push({ label: 'Budget', value: projectSummary.budgetLabel });
    }

    const report = buildTimeReportMarkdown({
      title: `Project Time Report: ${projectName}`,
      period: {
        from: query.date_from,
        to: query.date_to,
      },
      generated: formatAuthenticatedInstant(new Date(), { year: 'numeric', month: 'short', day: 'numeric' }),
      summary: summaryRows,
      team: memberBreakdown.map((member) => ({
        name: member.user_name,
        hours: `${member.hours}h`,
        entries: member.entries,
        average: `${member.avgPerDay}h`,
      })),
      entries: allEntries.map((worklog) => ({
        heading: `${formatDateOnly(dateKeyInZone(worklog.start_time, reportTimezone))} — ${worklog.user_name || 'Unknown'}`,
        fields: [
          { label: 'Duration', value: formatDuration(worklog.duration_minutes) },
          { label: 'Description', value: worklog.description },
          { label: 'Time', value: `${formatTime(worklog.start_time)} – ${formatTime(worklog.end_time)}` },
        ],
      })),
    });

    openTimeReport(report, `Project Time Report - ${projectName}`);
  }

  function openTimeReport(content, title) {
    if (!openMarkdownPrintView('/time/worklogs/print', 'time-report', { content, title })) {
      throw new Error('The browser blocked the report window');
    }
  }

  // Reactive filtering for projects based on selected customer
  const filteredProjects = $derived(filters.customer_id
    ? projects.filter(p => p.customer_id === parseInt(filters.customer_id))
    : projects);

  // Filter worklogs by description if filter is set
  const filteredWorklogs = $derived(filters.description_filter
    ? worklogs.filter(w => w.description?.toLowerCase().includes(filters.description_filter.toLowerCase()))
    : worklogs);

  // Current export data source
  const currentExportDisabled = $derived(
    mode === 'personal' ? entryTotal === 0 : projectAggregate.totals.length === 0
  );

  const showAllReports = $derived($currentRoute.query?.reports === 'all');
  const querySubmitted = $derived.by(() => {
    const currentKey = mode === 'personal' ? personalQueryKey() : projectQueryKey();
    const submittedKey =
      mode === 'personal' ? submittedPersonalQueryKey : submittedProjectQueryKey;
    const loadedKey = mode === 'personal' ? lastPersonalQueryKey : lastProjectQueryKey;
    return submittedKey !== null && submittedKey === currentKey && loadedKey === currentKey;
  });
  const canSaveReport = $derived(!showAllReports && querySubmitted);
  const headerTitle = $derived(
    showAllReports ? t('time.reports.savedReports') : t('time.reports.title')
  );
  const headerSubtitle = $derived(
    showAllReports
      ? t('time.reports.savedReportsSubtitle')
      : mode === 'project'
        ? t('time.reports.projectReports')
        : t('time.reports.subtitle')
  );
</script>

<!-- Header -->
<PageHeader
  title={headerTitle}
  subtitle={headerSubtitle}
>
  {#snippet actions()}
    <div class="flex gap-3">
      {#if !showAllReports && (mode === 'project' ? appliedProjectQuery : appliedPersonalQuery)}
        {@const range = mode === 'project' ? appliedProjectQuery : appliedPersonalQuery}
        <FragmentSlot point="time.report.actions" context={{mode,startDate:range?.date_from,endDate:range?.date_to,reportId:$currentRoute.query?.report}} />
      {/if}
      {#if showAllReports}
        <Button
          variant="default"
          onclick={() => navigate('/time/worklogs')}
          icon={ArrowLeft}
          size="medium"
          dataTestid="time-saved-reports-back"
        >
          {t('time.reports.backToReports')}
        </Button>
      {:else}
        <Button
          variant="default"
          onclick={openSaveDialog}
          disabled={!canSaveReport || savingReport}
          icon={Save}
          size="medium"
          dataTestid="time-report-save"
        >
          {t('time.reports.saveReport')}
        </Button>
        <Button
          variant="default"
          onclick={exportToCSV}
          disabled={exportLoading || currentExportDisabled}
          loading={exportLoading}
          icon={Download}
          size="medium"
          dataTestid="time-report-export-csv"
        >
          {t('time.reports.exportCSV')}
        </Button>
        <Button
          variant="default"
          onclick={exportToPDF}
          disabled={exportLoading || currentExportDisabled}
          loading={exportLoading}
          icon={FileText}
          size="medium"
          dataTestid="time-report-export-pdf"
        >
          {t('time.reports.exportPDF')}
        </Button>
      {/if}
    </div>
  {/snippet}
</PageHeader>

{#if showAllReports}
  <SavedReportsPanel />
{:else}
<!-- Mode Toggle -->
{#if hasManagerAccess}
  <div class="mb-6">
    <div class="inline-flex rounded-lg p-1" style="background-color: var(--ds-background-neutral);">
      <button
        class="px-4 py-2 text-sm rounded-md transition-colors"
        class:mode-active={mode === 'personal'}
        class:mode-inactive={mode !== 'personal'}
        onclick={() => mode = 'personal'}
      >
        {t('time.reports.personal')}
      </button>
      <button
        class="px-4 py-2 text-sm rounded-md transition-colors"
        class:mode-active={mode === 'project'}
        class:mode-inactive={mode !== 'project'}
        onclick={() => mode = 'project'}
      >
        {t('time.reports.project')}
      </button>
    </div>
  </div>
{/if}

{#if mode === 'personal'}
  <!-- PERSONAL MODE -->

  <!-- Filters -->
  <Card rounded="xl" shadow padding="spacious" class="mb-8">
    <h3 class="text-sm font-medium mb-4" style="color: var(--ds-text);">{t('time.reports.filters')}</h3>
    <div class="grid grid-cols-1 md:grid-cols-3 gap-4 mb-4">
      <div>
        <label for="report-customer-picker" class="block text-xs mb-2" style="color: var(--ds-text-subtle);">{t('time.reports.customer')}</label>
        <BasePicker
          id="report-customer-picker"
          bind:value={filters.customer_id}
          items={customers}
          placeholder={t('time.reports.allCustomers')}
          showUnassigned={true}
          unassignedLabel={t('time.reports.allCustomers')}
          getValue={(item) => item.id}
          getLabel={(item) => customerOrganisationName(item, t)}
        />
      </div>
      <div>
        <label for="report-project-picker" class="block text-xs mb-2" style="color: var(--ds-text-subtle);">{t('time.reports.project')}</label>
        <BasePicker
          id="report-project-picker"
          bind:value={filters.project_id}
          items={filteredProjects}
          placeholder={t('time.reports.allProjects')}
          showUnassigned={true}
          unassignedLabel={t('time.reports.allProjects')}
          getValue={(item) => item.id}
          getLabel={(item) => item.name}
        />
      </div>
      <div>
        <label for="report-description-filter" class="block text-xs mb-2" style="color: var(--ds-text-subtle);">{t('time.reports.descriptionFilter')}</label>
        <Input id="report-description-filter" bind:value={filters.description_filter} placeholder={t('time.reports.searchDescriptions')} size="small" />
      </div>
    </div>
    <div class="grid grid-cols-1 md:grid-cols-2 gap-4 mb-4">
      <div>
        <label for="report-date-from" class="block text-xs mb-2" style="color: var(--ds-text-subtle);">{t('time.reports.fromDate')}</label>
        <Input id="report-date-from" type="date" bind:value={filters.date_from} size="small" dataTestid="time-report-date-from" />
      </div>
      <div>
        <label for="report-date-to" class="block text-xs mb-2" style="color: var(--ds-text-subtle);">{t('time.reports.toDate')}</label>
        <Input id="report-date-to" type="date" bind:value={filters.date_to} size="small" />
      </div>
    </div>
    <div class="flex gap-3">
      <Button
        variant="primary"
        onclick={applyFilters}
        disabled={loading}
        loading={loading}
        icon={Filter}
        size="medium"
        dataTestid="time-report-apply-filters"
      >
        {t('time.reports.applyFilters')}
      </Button>
      <Button
        variant="default"
        onclick={clearFilters}
        size="medium"
      >
        {t('common.clear')}
      </Button>
    </div>
  </Card>

  <!-- Summary Cards -->
  <div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-6 mb-8">
    <StatCard icon={Clock} label={t('time.reports.totalHours')} value="{summary.totalHours}h" color="blue" />
    <StatCard icon={Hash} label={t('time.reports.totalEntries')} value={summary.totalEntries} color="green" />
    <StatCard icon={TrendingUp} label={t('time.reports.averagePerDay')} value="{summary.averageHoursPerDay}h" color="purple" />
    <StatCard icon={Briefcase} label={t('time.reports.topProject')} value={summary.topProject?.name ?? t('common.noData')} color="orange" />
  </div>

  <!-- Results Table -->
  <Card rounded="xl" shadow padding="none" class="overflow-hidden">
    <DataTable
      columns={reportColumns}
      data={filteredWorklogs}
      keyField="id"
      {loading}
      emptyMessage={t('time.reports.noEntriesFound')}
      pagination={true}
      pageSize={25}
      class="rounded-none border-0 shadow-none overflow-hidden"
    >
      {#snippet project(worklog)}
        <span class="text-sm" style="color: var(--ds-text);">{worklog.project_name}</span>
      {/snippet}

      {#snippet time(worklog)}
        <span class="text-sm font-mono" style="color: var(--ds-text-subtle);">
          {formatTime(worklog.start_time)} – {formatTime(worklog.end_time)}
        </span>
      {/snippet}

      {#snippet duration(worklog)}
        <span class="text-sm" style="color: var(--ds-text);">
          {formatDuration(worklog.duration_minutes)}
        </span>
      {/snippet}
    </DataTable>

    <!-- Summary Footer -->
    {#if filteredWorklogs.length > 0}
      <div class="px-6 py-4 border-t" style="background-color: var(--ds-surface); border-color: var(--ds-border);">
        <div class="text-sm font-medium" style="color: var(--ds-text);">
          {t('time.reports.totalTime')}: {summary.totalHours}h
          <span class="ml-2 font-normal" style="color: var(--ds-text-subtle);">({t('time.reports.entriesShown', { count: filteredWorklogs.length })}{worklogs.length < entryTotal ? ` · ${entryTotal}` : ''})</span>
        </div>
      </div>
    {/if}

    {#if worklogs.length < entryTotal}
      <div class="flex justify-center py-4 border-t" style="border-color: var(--ds-border);">
        <Button
          variant="secondary"
          size="small"
          dataTestid="time-report-load-more"
          disabled={loading || loadingMoreEntries}
          onclick={loadMoreEntries}
        >
          {loadingMoreEntries ? t('common.loading') : t('common.loadMore')}
        </Button>
      </div>
    {/if}
  </Card>

{:else}
  <!-- PROJECT MODE -->

  <!-- Project Picker & Date Range -->
  <Card rounded="xl" shadow padding="spacious" class="mb-8">
    <h3 class="text-sm font-medium mb-4" style="color: var(--ds-text);">{t('time.reports.filters')}</h3>
    <div class="grid grid-cols-1 md:grid-cols-3 gap-4 mb-4">
      <div>
        <label for="project-report-picker" class="block text-xs mb-2" style="color: var(--ds-text-subtle);">{t('time.reports.project')}</label>
        <BasePicker
          id="project-report-picker"
          bind:value={selectedProjectId}
          items={managedProjects}
          placeholder={t('time.reports.selectProject')}
          showUnassigned={false}
          getValue={(item) => item.id}
          getLabel={(item) => item.name}
        />
      </div>
      <div>
        <label for="project-date-from" class="block text-xs mb-2" style="color: var(--ds-text-subtle);">{t('time.reports.fromDate')}</label>
        <Input id="project-date-from" type="date" bind:value={projectDateFrom} size="small" dataTestid="project-report-date-from" />
      </div>
      <div>
        <label for="project-date-to" class="block text-xs mb-2" style="color: var(--ds-text-subtle);">{t('time.reports.toDate')}</label>
        <Input id="project-date-to" type="date" bind:value={projectDateTo} size="small" />
      </div>
    </div>
    <div class="flex gap-3">
      <Button
        variant="primary"
        onclick={applyProjectFilters}
        disabled={projectLoading || !selectedProjectId}
        loading={projectLoading}
        icon={Filter}
        size="medium"
        dataTestid="project-report-apply-filters"
      >
        {t('time.reports.applyFilters')}
      </Button>
    </div>
  </Card>

  {#if !selectedProjectId}
    <Card rounded="xl" shadow padding="spacious">
      <div class="text-center py-12" style="color: var(--ds-text-subtle);">
        <Briefcase class="w-12 h-12 mx-auto mb-4 opacity-40" />
        <p class="text-sm">{t('time.reports.noProjectSelected')}</p>
      </div>
    </Card>
  {:else if projectAggregate.totals.length === 0 && !projectLoading}
    <Card rounded="xl" shadow padding="spacious">
      <div class="text-center py-12" style="color: var(--ds-text-subtle);">
        <p class="text-sm">{t('time.reports.noEntriesFound')}</p>
      </div>
    </Card>
  {:else}
    <!-- Summary Cards -->
    <div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-6 mb-8">
      <StatCard icon={Clock} label={t('time.reports.totalHours')} value="{projectSummary.totalHours}h" color="blue" />
      <StatCard
        icon={PieChart}
        label={t('time.reports.budgetUsage')}
        value={projectSummary.budgetLabel || t('time.reports.noBudgetSet')}
        color="green"
      />
      <StatCard icon={Users} label={t('time.reports.contributors')} value={projectSummary.contributors} color="purple" />
      <StatCard icon={TrendingUp} label={t('time.reports.avgPerDay')} value="{projectSummary.avgPerDay}h" color="orange" />
    </div>

    <!-- Daily Hours Chart -->
    {#if dailyChartData.length > 1}
      <Card rounded="xl" shadow padding="spacious" class="mb-8">
        <h3 class="text-sm font-medium mb-4" style="color: var(--ds-text);">{t('time.reports.dailyHours')}</h3>
        <Chart
          type="line"
          series={[{ key: 'hours', label: t('time.reports.hoursLogged'), color: 'var(--ds-accent-blue)', values: dailyChartData.map(d => d.count ?? 0) }]}
          categories={dailyChartData.map(d => d.label)}
          valueFormat={(v) => `${v}h`}
          showYAxis={true}
          yAxisFormat={(v) => `${Math.round(v)}h`}
          minHeight={140}
          maxHeight={260}
        />
      </Card>
    {/if}

    <!-- Member Breakdown -->
    <Card rounded="xl" shadow padding="none" class="mb-8 overflow-hidden">
      <div class="px-6 py-4 border-b" style="border-color: var(--ds-border);">
        <h3 class="text-sm font-medium" style="color: var(--ds-text);">{t('time.reports.memberBreakdown')}</h3>
      </div>
      <DataTable
        columns={memberColumns}
        data={memberBreakdown}
        keyField="user_name"
        loading={projectLoading}
        emptyMessage={t('time.reports.noEntriesFound')}
        pagination={false}
        class="rounded-none border-0 shadow-none overflow-hidden"
      />
      {#if memberBreakdown.length > 0}
        <div class="px-6 py-4 border-t" style="background-color: var(--ds-surface); border-color: var(--ds-border);">
          <div class="text-sm font-medium" style="color: var(--ds-text);">
            {t('time.reports.totalTime')}: {projectSummary.totalHours}h
            <span class="ml-2 font-normal" style="color: var(--ds-text-subtle);">({t('time.reports.contributors')}: {projectSummary.contributors})</span>
          </div>
        </div>
      {/if}
    </Card>
  {/if}
{/if}
{/if}

<Modal
  isOpen={saveModalOpen}
  maxWidth="max-w-md"
  onclose={() => (saveModalOpen = false)}
  onSubmit={saveReport}
  submitDisabled={savingReport}
  closeOnBackdropClick={false}
>
  <ModalHeader
    title={t('time.reports.saveReport')}
    subtitle={t('time.reports.saveReportHint')}
    onClose={() => (saveModalOpen = false)}
  />
  <div class="px-6 py-4">
    <TextField
      label={t('time.reports.reportName')}
      bind:value={saveName}
      maxlength={120}
      required
      placeholder={t('time.reports.reportNamePlaceholder')}
      error={saveError}
      dataTestid="time-report-name"
    />
    {#if currentReportDefinition()}
      <p class="mt-3 text-xs text-ds-text-subtle">
        {savedReportFilterDescription(currentReportDefinition(), t)}
      </p>
    {/if}
  </div>
  <div class="flex justify-end gap-3 border-t border-ds-border px-6 py-3">
    <Button variant="ghost" onclick={() => (saveModalOpen = false)}>{t('common.cancel')}</Button>
    <Button
      variant="primary"
      loading={savingReport}
      onclick={saveReport}
      dataTestid="time-report-save-confirm"
    >
      {t('common.save')}
    </Button>
  </div>
</Modal>

<style>
  .mode-active {
    background-color: var(--ds-surface-selected);
    color: var(--ds-text);
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.05);
  }
  .mode-inactive {
    background-color: transparent;
    color: var(--ds-text-subtle);
  }
  .mode-inactive:hover {
    color: var(--ds-text);
  }
</style>
