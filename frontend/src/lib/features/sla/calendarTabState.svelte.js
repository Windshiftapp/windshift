import Edit from '@lucide/svelte/icons/edit';
import Eye from '@lucide/svelte/icons/eye';
import Trash2 from '@lucide/svelte/icons/trash-2';
import { confirm } from '../../composables/useConfirm.js';
import { t } from '../../stores/i18n.svelte.js';
import { errorToast, successToast } from '../../stores/toasts.svelte.js';

export class CalendarTabState {
  calendars = $state([]);
  loading = $state(true);
  error = $state(null);
  showEditor = $state(false);
  editing = $state(null);

  #api;
  #messages;

  constructor({ api, messages }) {
    this.#api = api;
    this.#messages = messages;
  }

  async loadCalendars() {
    try {
      this.loading = true;
      this.error = null;
      this.calendars = (await this.#api.load()) ?? [];
    } catch (err) {
      this.error = err?.message || t(this.#messages.loadFailed);
    } finally {
      this.loading = false;
    }
  }

  startCreate() {
    this.editing = null;
    this.showEditor = true;
  }

  startEdit(calendar) {
    this.editing = calendar;
    this.showEditor = true;
  }

  async save(payload) {
    if (this.editing) {
      await this.#api.update(this.editing.id, payload);
      successToast(t(this.#messages.updated));
    } else {
      await this.#api.create(payload);
      successToast(t(this.#messages.created));
    }
    await this.loadCalendars();
  }

  async remove(calendar) {
    const ok = await confirm({
      title: t(this.#messages.deleteTitle),
      message: t(this.#messages.deleteConfirm, { name: calendar.name }),
      confirmText: t('common.delete'),
      variant: 'danger',
    });
    if (!ok) return;
    try {
      await this.#api.remove(calendar.id);
      successToast(t(this.#messages.deleted));
      await this.loadCalendars();
    } catch (err) {
      errorToast(err?.message || t(this.#messages.deleteBlocked));
    }
  }

  closeEditor() {
    this.showEditor = false;
    this.editing = null;
  }
}

export function calendarEditAction(calendar, onClick, testidPrefix) {
  return {
    id: 'edit',
    testid: `${testidPrefix}-edit-${calendar.id}`,
    type: 'regular',
    icon: Edit,
    title: t('common.edit'),
    onClick,
  };
}

export function calendarDeleteAction(calendar, onClick, testidPrefix) {
  return {
    id: 'delete',
    testid: `${testidPrefix}-delete-${calendar.id}`,
    type: 'regular',
    icon: Trash2,
    title: t('common.delete'),
    color: 'var(--ds-text-danger)',
    hoverClass: 'hover-danger',
    onClick,
  };
}

export function calendarImpactAction(calendar, onClick, testidPrefix) {
  return {
    id: 'impact',
    testid: `${testidPrefix}-impact-${calendar.id}`,
    type: 'regular',
    icon: Eye,
    title: t('teams.serviceHours.previewImpact'),
    onClick,
  };
}
