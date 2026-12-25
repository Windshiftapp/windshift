<script>
  import Calendar from '@lucide/svelte/icons/calendar';
  import InlineFieldEditor from '../../editors/InlineFieldEditor.svelte';
  import { formatDateOnly } from '../../utils/dateFormatter.js';

  let { item, field, placeholder, canEdit, onitemUpdated, onupdateError } = $props();
</script>

{#if canEdit}
  <InlineFieldEditor
    {item}
    {field}
    fieldType="date"
    {placeholder}
    onitemUpdated={(detail) => onitemUpdated?.(detail)}
    onupdateError={(detail) => onupdateError?.(detail)}
  />
{:else}
  <div class="flex items-center gap-1 text-sm whitespace-nowrap text-ds-text-subtle">
    <Calendar class="w-4 h-4 flex-shrink-0" />
    {item[field] ? formatDateOnly(item[field]) : '-'}
  </div>
{/if}
