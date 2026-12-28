<script>
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import DialogFooter from '../dialogs/DialogFooter.svelte';
  import Modal from '../dialogs/Modal.svelte';
  import ModalHeader from '../dialogs/ModalHeader.svelte';
  import { t } from '../stores/i18n.svelte.js';
  import { safeHref } from '../utils/sanitize';

  let { job, onClose } = $props();

  const rowClass = 'grid grid-cols-[minmax(0,1fr)_7rem_7rem_1rem] items-center gap-3 px-3 py-2.5';

  const progress = $derived(job.progress ?? {});
  const errors = $derived(progress.errors ?? []);
  const rows = $derived(
    [
      { id: 'project', label: t('systemImport.projects'), failed: progress.failed_projects },
      { id: 'issue', label: t('systemImport.scopes.workItems'), imported: progress.imported_issues, failed: progress.failed_issues },
      { id: 'test_case', label: t('jiraImport.preview.xrayTests'), imported: progress.imported_tests, failed: progress.failed_tests },
      { id: 'comment', label: t('common.comments'), imported: progress.imported_comments, failed: progress.failed_comments },
      { id: 'worklog', label: t('systemImport.worklogs'), imported: progress.imported_worklogs, failed: progress.failed_worklogs },
      { id: 'attachment', label: t('common.attachments'), imported: progress.imported_attachments, failed: progress.failed_attachments },
    ]
      .filter((row) => row.failed > 0)
      .map((row) => ({ ...row, errors: errors.filter((error) => error.entity_type === row.id) }))
  );
  const linkErrors = $derived(errors.filter((error) => error.entity_type === 'link'));

  function jiraIssueUrl(key) {
    return safeHref(`${job.instance_url?.replace(/\/+$/, '')}/browse/${encodeURIComponent(key)}`);
  }
</script>

{#snippet counts(row)}
  <span class="text-ds-text">{row.label}</span>
  <span class="text-end text-ds-text">{row.imported ?? '—'}</span>
  <span class="text-end text-ds-text-warning">{row.failed}</span>
{/snippet}

{#snippet reason(message)}
  <p class="mt-0.5 text-xs text-ds-text-subtle wrap-anywhere" dir="auto">{message}</p>
{/snippet}

<Modal isOpen={true} onclose={onClose}>
  <ModalHeader title={t('systemImport.importErrors')} subtitle={job.project_keys?.join(', ')} {onClose} />
  <div class="px-6 py-5 space-y-4 text-sm" data-testid="jira-import-errors">
    {#if rows.length}
      <div class="rounded-lg border border-ds-border divide-y divide-ds-border overflow-hidden">
        <div class="{rowClass} text-xs font-medium text-ds-text">
          <span>{t('common.type')}</span>
          <span class="text-end">{t('systemImport.imported')}</span>
          <span class="text-end">{t('systemImport.notImported')}</span>
        </div>
        {#each rows as row (row.id)}
          {#if row.errors.length}
            <details class="group" data-testid={`jira-import-errors-${row.id}`}>
              <summary class="{rowClass} cursor-pointer list-none hover:bg-ds-background-neutral-hovered">
                {@render counts(row)}
                <ChevronDown class="h-4 w-4 text-ds-text-subtle transition-transform group-open:rotate-180" />
              </summary>
              <ul class="max-h-64 space-y-3 overflow-y-auto border-t border-ds-border px-3 py-3">
                {#each row.errors as error}
                  <li>
                    <p class="wrap-anywhere text-ds-text">
                      {#if error.jira_key}
                        <a class="me-1 text-ds-text-link hover:underline" href={jiraIssueUrl(error.jira_key)} target="_blank" rel="noopener noreferrer">{error.jira_key}</a>
                      {/if}
                      {#if error.name}<bdi>{error.name}</bdi>{/if}
                    </p>
                    {@render reason(error.error)}
                  </li>
                {/each}
                {#if row.failed > row.errors.length}
                  <li class="text-ds-text-subtle">+{row.failed - row.errors.length}</li>
                {/if}
              </ul>
            </details>
          {:else}
            <div class={rowClass} data-testid={`jira-import-errors-${row.id}`}>
              {@render counts(row)}
            </div>
          {/if}
        {/each}
      </div>
    {/if}
    {#if progress.failed_links > 0}
      <div data-testid="jira-import-errors-link">
        <p class="text-ds-text-warning">{t('jiraImport.import.linksFailed')}</p>
        {#each linkErrors as error}
          {@render reason(error.error)}
        {/each}
      </div>
    {/if}
  </div>
  <DialogFooter cancelLabel={t('common.close')} onCancel={onClose} showKeyboardHint={true} />
</Modal>
