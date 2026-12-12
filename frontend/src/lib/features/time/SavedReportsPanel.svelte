<script>
  import Bookmark from '@lucide/svelte/icons/bookmark';
  import Button from '../../components/Button.svelte';
  import Card from '../../components/Card.svelte';
  import EmptyState from '../../components/EmptyState.svelte';
  import Spinner from '../../components/Spinner.svelte';
  import { confirm } from '../../composables/useConfirm.js';
  import { navigate } from '../../router.js';
  import { savedTimeReports } from '../../stores/savedTimeReports.svelte.js';
  import { t } from '../../stores/i18n.svelte.js';
  import { surfaceError, successToast } from '../../stores/toasts.svelte.js';
  import { formatAuthenticatedInstant } from '../../utils/authenticatedDateFormatter.js';
  import { savedReportFilterDescription } from './savedTimeReportFilters.js';

  let deletingId = $state(null);

  function runReport(report) {
    navigate(`/time/worklogs?report=${report.id}`);
  }

  async function deleteReport(report) {
    const confirmed = await confirm({
      title: t('time.reports.deleteSavedReport'),
      message: t('time.reports.confirmDeleteSavedReport', { name: report.name }),
      confirmText: t('common.delete'),
      cancelText: t('common.cancel'),
    });
    if (!confirmed) return;

    deletingId = report.id;
    try {
      await savedTimeReports.remove(report.id);
      successToast(t('time.reports.savedReportDeleted'));
    } catch (error) {
      surfaceError(error, { context: 'deleteSavedTimeReport' });
    } finally {
      deletingId = null;
    }
  }
</script>

{#if savedTimeReports.loading && savedTimeReports.reports.length === 0}
  <div class="flex justify-center py-12">
    <Spinner />
  </div>
{:else if savedTimeReports.reports.length === 0}
  <Card rounded="xl" shadow padding="spacious">
    <EmptyState
      icon={Bookmark}
      title={t('time.reports.noSavedReports')}
      description={t('time.reports.noSavedReportsHint')}
    />
  </Card>
{:else}
  <Card rounded="xl" shadow padding="none" class="overflow-hidden" dataTestid="saved-time-reports-list">
    {#each savedTimeReports.reports as report (report.id)}
      <div
        class="flex flex-col gap-3 border-b border-ds-border px-6 py-4 last:border-b-0 sm:flex-row sm:items-center sm:justify-between"
        data-testid="saved-time-report-row"
      >
        <div class="min-w-0">
          <button
            type="button"
            class="text-left text-sm font-medium text-ds-text hover:underline"
            onclick={() => runReport(report)}
          >
            {report.name}
          </button>
          <p class="mt-1 text-xs text-ds-text-subtlest">
            {t('common.createdAt')}: {formatAuthenticatedInstant(report.created_at * 1000, {
              year: 'numeric',
              month: 'short',
              day: 'numeric',
            })}
          </p>
          <p class="mt-1 text-sm text-ds-text-subtle">
            {savedReportFilterDescription(report, t)}
          </p>
        </div>
        <div class="flex flex-shrink-0 items-center gap-2">
          <Button
            variant="secondary"
            size="small"
            onclick={() => runReport(report)}
            dataTestid="saved-time-report-run"
          >
            {t('time.reports.runReport')}
          </Button>
          <Button
            variant="danger-ghost"
            size="small"
            loading={deletingId === report.id}
            disabled={deletingId !== null && deletingId !== report.id}
            onclick={() => deleteReport(report)}
            dataTestid="saved-time-report-delete"
          >
            {t('common.delete')}
          </Button>
        </div>
      </div>
    {/each}
  </Card>
{/if}
