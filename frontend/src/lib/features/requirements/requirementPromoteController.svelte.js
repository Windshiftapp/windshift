import { pages } from '../../api/pages.js';
import { requirements } from '../../api/requirements.js';
import { t } from '../../stores/i18n.svelte.js';
import {
  applyStarterTemplate,
  DEFAULT_REQUIREMENT_STATUS,
  DEFAULT_REQUIREMENT_TYPE,
} from './requirementFormHelpers.js';
import { requirementStatusOptions } from './requirementStatuses.js';
import { requirementTypeOptions } from './requirementTypes.js';

export class RequirementPromoteController {
  requirementType = $state(DEFAULT_REQUIREMENT_TYPE);
  status = $state(DEFAULT_REQUIREMENT_STATUS);
  ownerId = $state(null);
  saving = $state(false);
  error = $state('');
  pageContent = $state('');
  pageTitle = $state('');
  pageLoading = $state(false);
  insertTemplate = $state(true);
  types = $state([]);
  loadSeq = 0;

  typeOptions = $derived(requirementTypeOptions(t, this.types));
  statusOptions = $derived(requirementStatusOptions(t));
  pageIsEmpty = $derived(!this.pageContent.trim());

  #getWorkspaceId;
  #getPageId;
  #getOpen;
  #setOpen;
  #onPromoted;
  #onOpen;
  #onClose;

  constructor({
    getWorkspaceId,
    getPageId,
    getOpen,
    setOpen,
    onPromoted,
    onOpen = null,
    onClose = null,
  }) {
    this.#getWorkspaceId = getWorkspaceId;
    this.#getPageId = getPageId;
    this.#getOpen = getOpen;
    this.#setOpen = setOpen;
    this.#onPromoted = onPromoted;
    this.#onOpen = onOpen;
    this.#onClose = onClose;
  }

  sync() {
    if (this.#getOpen() && this.#getWorkspaceId() && this.#getPageId()) {
      this.types = [];
      this.status = DEFAULT_REQUIREMENT_STATUS;
      this.ownerId = null;
      this.error = '';
      void this.loadPage();
      this.#onOpen?.();
    }
    if (!this.#getOpen()) {
      this.loadSeq += 1;
      this.error = '';
      this.pageContent = '';
      this.pageTitle = '';
      this.pageLoading = false;
      this.insertTemplate = true;
      this.#onClose?.();
    }
  }

  async loadPage() {
    const workspaceId = this.#getWorkspaceId();
    const pageId = this.#getPageId();
    const seq = ++this.loadSeq;
    this.pageLoading = true;
    this.error = '';
    try {
      const [page, settings] = await Promise.all([
        pages.getPage(workspaceId, pageId),
        requirements.typeSettings(workspaceId),
      ]);
      if (seq !== this.loadSeq) return;
      this.types = settings.types;
      this.requirementType = this.types.find((type) => type.default).id;
      this.pageContent = page?.content ?? '';
      this.pageTitle = page?.title ?? '';
      this.insertTemplate = !this.pageContent.trim();
    } catch (err) {
      if (seq !== this.loadSeq) return;
      this.error = err?.message || t('requirements.loadError');
      this.pageContent = '';
      this.insertTemplate = true;
    } finally {
      if (seq === this.loadSeq) this.pageLoading = false;
    }
  }

  async submit() {
    const workspaceId = this.#getWorkspaceId();
    const pageId = this.#getPageId();
    this.saving = true;
    this.error = '';
    try {
      if (this.pageIsEmpty && this.insertTemplate) {
        const template = applyStarterTemplate(this.requirementType, t, this.types);
        if (template) {
          await pages.updatePage(workspaceId, pageId, {
            title: this.pageTitle,
            content: template,
          });
        }
      }
      const promoted = await requirements.promote(workspaceId, pageId, {
        requirement_type: this.requirementType,
        status: this.status,
        owner_id: this.ownerId,
      });
      this.#setOpen(false);
      this.#onPromoted(promoted);
    } catch (err) {
      this.error = err?.message || t('requirements.promoteError');
    } finally {
      this.saving = false;
    }
  }
}
