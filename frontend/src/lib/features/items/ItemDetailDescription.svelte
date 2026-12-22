<script>
  import { itemContext } from '../../services/fragments.js';
  import Link2 from '@lucide/svelte/icons/link-2';
  import Plus from '@lucide/svelte/icons/plus';
  import Paperclip from '@lucide/svelte/icons/paperclip';
  import IconGraph from '@tabler/icons-svelte-runes/icons/graph';
  import Zap from '@lucide/svelte/icons/zap';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import Text from '../../components/Text.svelte';
  import FileInput from '../../components/FileInput.svelte';
  import MilkdownEditor from '../../editors/LazyMilkdownEditor.svelte';
  import ItemDetailDescriptionEditor from './ItemDetailDescriptionEditor.svelte';
  import AttachmentDiagramList from '../assets/AttachmentDiagramList.svelte';
  import AIActionsDropdown from './itemdetailview/AIActionsDropdown.svelte';
  import { toLogical } from '../../runtime/contextPath.js';
  import { t } from '../../stores/i18n.svelte.js';
  import { attachmentStatus } from '../../stores/attachmentStatus.svelte.js';
  import { aiStore } from '../../stores/aiStore.svelte.js';
  import { isExternalRequest } from '../../utils/requestOrigin.js';
  import { onClickOutside } from 'runed';

  let {
    item,
    editingDescription = $bindable(false),
    personal = false,
    editDescription = $bindable(''),
    saving = false,
    availableSubIssueTypes = [],
    attachments = [],
    diagrams = [],
    showLinkButton = true,
    showDiagramButton = true,
    showAIActions = true,
    manualActions = [],
    canCreate = false,
    // Write affordances (edit description, add link, attach, diagram) are
    // offered only when the user may edit the item; personal tasks stay
    // editable via the default.
    canEdit = true,
    onsavefield = undefined,
    oncanceledit = undefined,
    onstartEditingDescription = undefined,
    onshowAddLink = undefined,
    oncreateSubIssue = undefined,
    onimageuploaded = undefined,
    onattachmentUpload = undefined,
    onattachmentUploadFiles = undefined,
    onattachmentDelete = undefined,
    onattachmentToggleVisibility = undefined,
    onnewDiagram = undefined,
    oneditDiagram = undefined,
    ondeleteDiagram = undefined,
    onexecuteAction = undefined,
    onaiaction = undefined,
    // Optional per-screen hint shown as the description editor's placeholder.
    descriptionHint = '',
    // Optional section label. The item detail sets it when long-form custom
    // fields share the main column, so every section there is labelled alike.
    label = null,
    // Optional content rendered between the description and the action row
    // (main-column custom fields), keeping the actions as the section footer.
    afterContent = undefined,
  } = $props();

  let milkdownEditor = $state(null);
  let attachmentList = $state(null);
  let showActionsMenu = $state(false);
  let actionsMenuRef = $state(null);

  // Portal visibility only applies to customer requests, where the portal can
  // read the item; direct agent-created items have no portal audience.
  const canToggleAttachmentVisibility = $derived(canEdit && isExternalRequest(item));

  // Handle image insertions from attachments or uploads
  export function insertImage(imageData) {
    // If not currently editing, start editing first
    if (!editingDescription) {
      startEditingDescription();
      // Wait for editor to be ready, then insert
      setTimeout(() => {
        if (milkdownEditor) {
          milkdownEditor.insertImage(imageData.src, imageData.alt || 'image', imageData.title);
        }
      }, 150);
    } else {
      // Editor is already active, insert at cursor position
      if (milkdownEditor) {
        milkdownEditor.insertImage(imageData.src, imageData.alt || 'image', imageData.title);
      }
    }
  }

  // Handle image uploaded via editor
  function handleImageInsert(attachment) {
    // Dispatch to parent to refresh attachment list
    onimageuploaded?.({ attachment });
  }

  function startEditingDescription() {
    onstartEditingDescription?.();
  }

  // Nested links and editor recovery controls own their interactions. Entering
  // edit mode here would remove them before their action can complete.
  function isInteractiveTarget(event) {
    return !!event.target?.closest?.('a[href], button, input, textarea, select');
  }

  function previewDescriptionImage(event) {
    if (isInteractiveTarget(event)) return false;
    const image = event.target?.closest?.('img');
    const src = toLogical(image?.getAttribute('src'));
    const id = Number(src?.match(/^\/api\/(?:v2\/)?attachments\/(\d+)\//)?.[1]);
    if (!id) return false;
    attachmentList?.openLightbox(
      attachments.find((attachment) => attachment.id === id)
        ?? { id, original_filename: image.alt || 'image', mime_type: 'image/*' }
    );
    return true;
  }

  function handleDescriptionClick(event) {
    if (previewDescriptionImage(event) || isInteractiveTarget(event)) return;
    startEditingDescription();
  }

  function handleDescriptionKeydown(event) {
    if (event.key !== 'Enter' || isInteractiveTarget(event)) return;
    startEditingDescription();
  }

  function handleDeleteAttachment(attachment) {
    onattachmentDelete?.(attachment);
  }

  function handleToggleAttachmentVisibility(attachment) {
    onattachmentToggleVisibility?.(attachment);
  }

  function handleNewDiagram() {
    onnewDiagram?.();
  }

  function handleEditDiagram(diagram) {
    oneditDiagram?.(diagram);
  }

  function handleDeleteDiagram(diagram) {
    ondeleteDiagram?.(diagram);
  }

  // Handle click outside using runed
  onClickOutside(
    () => actionsMenuRef,
    () => { showActionsMenu = false; }
  );

  function handleExecuteAction(action) {
    onexecuteAction?.(action);
    showActionsMenu = false;
  }
</script>

<div class="pt-2">
  {#if label}
    <div class="mb-1.5" data-testid="item-description-label">
      <Text weight="medium" size="sm">{label}</Text>
    </div>
  {/if}
  {#if editingDescription}
    {#key item.id}
      <ItemDetailDescriptionEditor
        bind:this={milkdownEditor}
        {item}
        initialValue={editDescription}
        {descriptionHint}
        {saving}
        onImageInsert={handleImageInsert}
        onsave={(value) => onsavefield?.({ field: 'description', value })}
        oncancel={() => oncanceledit?.({ field: 'description' })}
      />
    {/key}
  {:else if item.description}
    {#if canEdit}
      <div
        onclick={handleDescriptionClick}
        onkeydown={handleDescriptionKeydown}
        role="button"
        tabindex="0"
        class="description-content description-hover text-start rounded cursor-pointer transition-colors duration-150"
        dir="auto"
        style="color: var(--ds-text);"
        title={t('items.clickToEditDescription')}
        data-testid="item-description-display"
      >
        <MilkdownEditor content={item.description} readonly={true} showToolbar={false} workspaceId={item.workspace_id} />
      </div>
    {:else}
      <div
        onclick={previewDescriptionImage}
        role="presentation"
        class="description-content text-start rounded"
        dir="auto"
        style="color: var(--ds-text);"
        data-testid="item-description-display"
      >
        <MilkdownEditor content={item.description} readonly={true} showToolbar={false} workspaceId={item.workspace_id} />
      </div>
    {/if}
  {:else if canEdit}
    <button
      data-testid="item-description-empty"
      onclick={startEditingDescription}
      class="description-empty text-start text-[0.875rem] transition-colors cursor-pointer"
      title={t('items.clickToAddDescription')}
    >
      {t('items.noDescriptionProvided')}
    </button>
  {:else}
    <p
      data-testid="item-description-empty"
      class="text-start w-full py-2 text-[0.875rem]"
      style="color: var(--ds-text-subtle);"
    >
      {t('items.noDescriptionProvided')}
    </p>
  {/if}
  
  {@render afterContent?.()}

  <!-- Action buttons - icon only, label slides in on hover. The row's -mx-2
       compensates the buttons' px-2: icons sit on the text column edge and
       the leftmost button's hover chip lines up with the title/description
       hover pills (8px outset). Each button keeps its own hover chip. -->
  <div class="mt-5 flex gap-1 -mx-2">
    {#if showLinkButton && canEdit}
      <button
        data-testid="add-link-button"
        class="action-btn inline-flex items-center gap-1.5 px-2 py-1.5 rounded text-xs transition-all"
        style="color: var(--ds-text-subtle);"
        onclick={() => onshowAddLink?.()}
        title={t('items.addLink')}
      >
        <Link2 class="w-4 h-4 flex-shrink-0" />
        <span class="action-label">{t('common.link')}</span>
      </button>
    {/if}
    {#if canCreate && availableSubIssueTypes.length > 0}
      <button
        data-testid="item-create-child"
        class="action-btn inline-flex items-center gap-1.5 px-2 py-1.5 rounded text-xs transition-all"
        style="color: var(--ds-text-subtle);"
        onclick={() => oncreateSubIssue?.()}
        title={t('items.createChild')}
      >
        <Plus class="w-4 h-4 flex-shrink-0" />
        <span class="action-label">{t('items.child')}</span>
      </button>
    {/if}
    {#if attachmentStatus.enabled && canEdit}
      <label
        data-testid="item-attachment-upload"
        class="action-btn inline-flex items-center gap-1.5 px-2 py-1.5 rounded text-xs transition-all cursor-pointer"
        style="color: var(--ds-text-subtle);"
        title={t('items.attachFile')}
      >
        <Paperclip class="w-4 h-4 flex-shrink-0" />
        <span class="action-label">{t('items.attach')}</span>
        <FileInput
          class="hidden"
          multiple
          onchange={(e) => {
            const files = e.currentTarget.files;
            if (files?.length) {
              onattachmentUploadFiles?.({ files: Array.from(files) });
            }
            e.currentTarget.value = '';
          }}
        />
      </label>
      {#if showDiagramButton && canEdit}
        <button
          class="action-btn inline-flex items-center gap-1.5 px-2 py-1.5 rounded text-xs transition-all"
          style="color: var(--ds-text-subtle);"
          onclick={handleNewDiagram}
          title={t('items.newDiagram')}
        >
          <IconGraph class="w-4 h-4 flex-shrink-0" />
          <span class="action-label">{t('items.diagram')}</span>
        </button>
      {/if}
    {/if}
    {#if manualActions.length > 0}
      <div class="relative" bind:this={actionsMenuRef}>
        <button
          class="action-btn inline-flex items-center gap-1.5 px-2 py-1.5 rounded text-xs transition-all"
          style="color: var(--ds-text-subtle);"
          onclick={(e) => { e.stopPropagation(); showActionsMenu = !showActionsMenu; }}
          title={t('actions.title')}
        >
          <Zap class="w-4 h-4 flex-shrink-0" />
          <span class="action-label">{t('actions.title')}</span>
          <ChevronDown class="w-3 h-3 ml-0.5" />
        </button>

        {#if showActionsMenu}
          <div class="absolute left-0 top-full mt-1 z-50 min-w-[200px] rounded-md shadow-lg py-1" style="background-color: var(--ds-surface-raised); border: 1px solid var(--ds-border);">
            {#each manualActions as action}
              <button
                class="manual-action w-full px-3 py-2 text-left text-sm flex items-center gap-2 transition-colors"
                onclick={() => handleExecuteAction(action)}
              >
                <Zap class="w-4 h-4 text-ds-accent-yellow flex-shrink-0" />
                {action.name}
              </button>
            {/each}
          </div>
        {/if}
      </div>
    {/if}
    {#if showAIActions && aiStore.available}
      <AIActionsDropdown
        {item}
        {availableSubIssueTypes}
        {canCreate}
        onaiaction={(data) => onaiaction?.(data)}
      />
    {/if}
  </div>

  <!-- Attachments & Diagrams list -->
  <div class="mt-4">
    <AttachmentDiagramList
      bind:this={attachmentList}
      fragmentContext={personal ? null : itemContext(item, canEdit)}
      canDelete={canEdit}
      {attachments}
      {diagrams}
      canToggleVisibility={canToggleAttachmentVisibility}
      ondelete={handleDeleteAttachment}
      ontogglevisibility={handleToggleAttachmentVisibility}
      oneditdiagram={handleEditDiagram}
      ondeletediagram={handleDeleteDiagram}
    />
  </div>
</div>

<style>
  .description-hover {
    /* constant padding with compensating negative margin: hover must only
       repaint — a padding change on hover resizes the box and re-wraps the
       description text, which reads as a wiggle */
    width: calc(100% + 1rem);
    padding: 0.5rem;
    margin: -0.5rem;
    border-radius: 0.25rem;
  }
  /* Same pill as the title hover: 8px outset in the neutral hover token. */
  .description-hover:hover,
  .description-empty:hover {
    background-color: var(--ds-background-neutral-hovered);
  }
  .description-content :global(img[src^="/"]:is([src*="/api/attachments/"], [src*="/api/v2/attachments/"]):not(a img)) {
    cursor: zoom-in;
  }
  .action-btn {
    overflow: hidden;
    color: var(--ds-text-subtle);
  }
  /* Lucide glyphs draw ~0.7px inside their box at 16px (24-unit viewBox with
     round caps), which reads as a right-shift against the text column at
     high zoom. Compensate so the icon ink sits on the column edge. */
  .action-btn > :global(svg) {
    margin-left: -0.5px;
  }
  .action-btn:hover {
    color: var(--ds-text-subtle);
    background-color: var(--ds-background-neutral-hovered);
  }
  .action-label {
    max-width: 0;
    opacity: 0;
    overflow: hidden;
    transform: translateX(-0.25rem);
    white-space: nowrap;
    transition: opacity 0.2s ease, transform 0.2s ease;
  }
  .action-btn:hover .action-label {
    max-width: 80px;
    opacity: 1;
    transform: translateX(0);
  }
  .description-empty {
    /* Same 8px-outset pill geometry as .description-hover above. */
    width: calc(100% + 1rem);
    margin: 0 -0.5rem;
    padding: 0.5rem;
    border-radius: 0.25rem;
    color: var(--ds-text-subtle);
  }

  .description-empty:hover {
    color: var(--ds-text);
  }

  .manual-action {
    color: var(--ds-text);
  }

  .manual-action:hover {
    background-color: var(--ds-background-neutral-hovered);
  }
</style>
