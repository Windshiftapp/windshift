import { formatAuthenticatedInstant } from './authenticatedDateFormatter.js';
import { escapeHtml } from './sanitize.ts';

export function buildWorkItemColumns({ itemUrl, lastColumn }) {
  return [
    {
      key: 'display_key',
      label: 'Key',
      width: 'w-28',
      html: true,
      render: (item) =>
        `<a href="${itemUrl(item)}" class="text-xs font-mono px-1.5 py-0.5 rounded whitespace-nowrap no-underline" style="color: var(--ds-text-subtle); background-color: var(--ds-interactive-subtle);">${escapeHtml(item.display_key)}</a>`,
    },
    {
      key: 'title',
      label: 'Title',
      html: true,
      render: (item) =>
        `<a href="${itemUrl(item)}" class="block truncate text-sm no-underline" style="color: inherit;" title="${escapeHtml(item.title)}">${escapeHtml(item.title) || '—'}</a>`,
    },
    {
      key: 'workspace_name',
      label: 'Workspace',
      width: 'w-36',
      html: true,
      render: (item) =>
        `<span class="block truncate" title="${escapeHtml(item.workspace_name)}">${escapeHtml(item.workspace_name) || '—'}</span>`,
    },
    {
      key: 'status_name',
      label: 'Status',
      width: 'w-28',
      slot: 'status',
    },
    {
      key: 'priority_name',
      label: 'Priority',
      width: 'w-24',
      slot: 'priority',
    },
    lastColumn,
    { key: 'actions', label: '', width: 'w-12' },
  ];
}

/** Updated column with a caller-supplied label for SearchPage. */
export function updatedAtColumn(label) {
  return {
    key: 'updated_at',
    label,
    width: 'w-28',
    html: true,
    render: (item) =>
      `<span class="whitespace-nowrap">${formatAuthenticatedInstant(item.updated_at, { year: 'numeric', month: '2-digit', day: '2-digit' }) || '—'}</span>`,
  };
}
