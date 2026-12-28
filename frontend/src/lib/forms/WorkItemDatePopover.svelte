<script>
  import { melt } from '@melt-ui/svelte';
  import DatePicker from '../pickers/DatePicker.svelte';
  import { createOwnedPopup } from '../utils/overlayScope.js';

  const ownedPopup = createOwnedPopup();

  let {
    content,
    open = false,
    value = $bindable(''),
    dataTestid,
    ariaLabel,
    onclose,
  } = $props();
</script>

{#if open}
  <div
    use:melt={content}
    use:ownedPopup={{ close: onclose }}
    class="z-[70] rounded-lg border border-ds-border bg-ds-surface-raised p-3 shadow-lg"
  >
    <DatePicker
      inline
      autoOpen
      bind:value
      {dataTestid}
      {ariaLabel}
    />
  </div>
{/if}
