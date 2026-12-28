<script>
  import PortalModal from '../dialogs/PortalModal.svelte';
  import AlertBox from './AlertBox.svelte';
  import DialogFooter from '../dialogs/DialogFooter.svelte';

  let {
    isOpen,
    isDarkMode,
    title,
    subtitle,
    success = false,
    successMessage,
    error = '',
    onClose,
    onConfirm,
    confirmLabel,
    submitting = false,
    loadingLabel,
    children,
  } = $props();
</script>

{#if isOpen}
  <PortalModal
    {isOpen}
    {isDarkMode}
    maxWidth="max-w-2xl"
    {title}
    {subtitle}
    onClose={onClose}
    bodyClass="px-6 py-4 max-h-[60vh] overflow-y-auto"
  >
    {#if success}
      <div class="mb-4">
        <AlertBox variant="success" message={successMessage} />
      </div>
    {:else}
      {#if error}
        <AlertBox variant="error" message={error} class="mb-4" />
      {/if}

      <div class="space-y-4">
        {@render children()}
      </div>

      <DialogFooter
        onCancel={onClose}
        onConfirm={onConfirm}
        {confirmLabel}
        loading={submitting}
        {loadingLabel}
        class="mt-6 -mx-6 -mb-4"
      />
    {/if}
  </PortalModal>
{/if}
