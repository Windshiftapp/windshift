import { formatDateOnly } from '../../utils/dateFormatter.js';

/**
 * Human-readable filter summary for a saved time report. Labels are the
 * snapshots stored with the report, so a renamed or deleted project still
 * explains what was saved.
 *
 * @param {{
 *   mode: 'personal' | 'project',
 *   customer_id: number | null,
 *   customer_name: string,
 *   project_id: number | null,
 *   project_name: string,
 *   date_from: string,
 *   date_to: string,
 *   description_filter: string,
 * }} report
 * @param {(key: string) => string} t
 */
export function savedReportFilterDescription(report, t) {
  const parts = [
    report.mode === 'project' ? t('time.reports.project') : t('time.reports.personal'),
  ];

  if (report.mode === 'project') {
    parts.push(report.project_name || t('time.reports.allProjects'));
  } else {
    parts.push(
      report.customer_id
        ? report.customer_name || t('time.reports.allCustomers')
        : t('time.reports.allCustomers')
    );
    parts.push(
      report.project_id
        ? report.project_name || t('time.reports.allProjects')
        : t('time.reports.allProjects')
    );
    if (report.description_filter) {
      parts.push(`“${report.description_filter}”`);
    }
  }

  if (report.date_from || report.date_to) {
    const from = formatDateOnly(report.date_from) || report.date_from;
    const to = formatDateOnly(report.date_to) || report.date_to;
    parts.push(from && to ? `${from} – ${to}` : from || to);
  }

  return parts.join(' · ');
}

/**
 * Default name offered in the save dialog. The full filter summary is shown in
 * the saved-reports list, so the name only needs to identify the mode and span.
 *
 * @param {{ mode: 'personal' | 'project', date_from: string, date_to: string }} report
 * @param {(key: string) => string} t
 */
export function defaultSavedReportName(report, t) {
  const mode = report.mode === 'project' ? t('time.reports.project') : t('time.reports.personal');
  const from = formatDateOnly(report.date_from) || report.date_from;
  const to = formatDateOnly(report.date_to) || report.date_to;
  return from && to ? `${mode} · ${from} – ${to}` : mode;
}
