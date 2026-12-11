import { time } from '../api/time.js';
import { authStore } from './auth.svelte.js';
import { surfaceError } from './toasts.svelte.js';

/**
 * @typedef {{
 *   id: number,
 *   name: string,
 *   mode: 'personal' | 'project',
 *   customer_id: number | null,
 *   customer_name: string,
 *   project_id: number | null,
 *   project_name: string,
 *   date_from: string,
 *   date_to: string,
 *   description_filter: string,
 *   created_at: number,
 *   updated_at: number,
 * }} SavedTimeReport
 */

/** @type {number} */
export const SAVED_REPORT_NAV_LIMIT = 10;

class SavedTimeReportsStore {
  /** @type {SavedTimeReport[]} */
  reports = $state([]);
  loading = $state(false);
  loaded = $state(false);
  /** @type {{ id: number | null, nonce: number }} */
  runRequest = $state({ id: null, nonce: 0 });

  #generation = 0;
  #loadPromise = null;
  #userId = null;

  /**
   * Load the signed-in user's saved reports once. Repeated calls share the
   * in-flight request; a reset invalidates stale responses.
   * @returns {Promise<void>}
   */
  ensureLoaded() {
    const userId = authStore.currentUser?.id ?? null;
    if (userId != null && this.#userId != null && this.#userId !== userId) {
      this.reset();
    }
    if (userId != null) this.#userId = userId;
    if (this.loaded) return Promise.resolve();
    if (this.#loadPromise) return this.#loadPromise;

    const generation = this.#generation;
    this.loading = true;
    const promise = time.savedReports
      .getAll()
      .then((reports) => {
        if (generation !== this.#generation) return;
        this.reports = Array.isArray(reports) ? reports : [];
        this.loaded = true;
      })
      .catch((error) => {
        if (generation !== this.#generation) return;
        surfaceError(error, { context: 'loadSavedTimeReports', silent: true });
      })
      .finally(() => {
        if (generation !== this.#generation) return;
        this.loading = false;
        if (this.#loadPromise === promise) this.#loadPromise = null;
      });

    this.#loadPromise = promise;
    return promise;
  }

  /**
   * Persist a report definition and put it at the front of the local list.
   * @param {Omit<SavedTimeReport, 'id' | 'created_at' | 'updated_at'>} input
   * @returns {Promise<SavedTimeReport>}
   */
  async create(input) {
    const report = await time.savedReports.create(input);
    if (report) {
      this.reports = [report, ...this.reports.filter((entry) => entry.id !== report.id)];
      if (!this.loaded) await this.ensureLoaded();
    }
    return report;
  }

  /**
   * Delete one of the user's reports.
   * @param {number} id
   * @returns {Promise<void>}
   */
  async remove(id) {
    await time.savedReports.delete(id);
    this.reports = this.reports.filter((report) => report.id !== id);
  }

  /** @param {number} id */
  requestRun(id) {
    this.runRequest = { id, nonce: this.runRequest.nonce + 1 };
  }

  /** @returns {void} */
  reset() {
    this.#generation += 1;
    this.#loadPromise = null;
    this.reports = [];
    this.loading = false;
    this.loaded = false;
    this.runRequest = { id: null, nonce: 0 };
    this.#userId = null;
  }
}

export const savedTimeReports = new SavedTimeReportsStore();
