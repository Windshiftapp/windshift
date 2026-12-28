import { t } from '../stores/i18n.svelte.js';

const KNOWN_STATUSES = new Set(['completed', 'running', 'failed', 'data_deleted', 'queued']);
const KNOWN_PHASES = new Set([
  'admission_waiting',
  'initializing',
  'importing_project',
  'completed',
  'running',
]);

/**
 * @param {string|null|undefined} status
 * @returns {string|undefined}
 */
export function importStatusLabel(status) {
  if (status === 'completed_with_errors') return t('jiraImport.import.completeWithErrors');
  return KNOWN_STATUSES.has(status)
    ? t(`systemImport.statuses.${status}`)
    : status?.replaceAll('_', ' ');
}

/**
 * @param {Array<{status: string}>} conflicts
 * @returns {string}
 */
export function importConflictMessage(conflicts) {
  const active = conflicts.some(({ status }) => status === 'queued' || status === 'running');
  return t(active ? 'jiraImport.import.conflictActive' : 'jiraImport.import.conflictImported');
}

/**
 * @param {string|null|undefined} phase
 * @returns {string|undefined}
 */
export function importPhaseLabel(phase) {
  return KNOWN_PHASES.has(phase) ? t(`systemImport.phases.${phase}`) : phase?.replaceAll('_', ' ');
}
