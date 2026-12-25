<script>
  import InlineEditorActions from './InlineEditorActions.svelte';
  import InlineEditorError from './InlineEditorError.svelte';

  let { error, saving, commit, cancel, markAction, children } = $props();
</script>

<div class="inline-flex items-center gap-1 w-full">
  <div class="flex-1 relative">
    {@render children()}
    <InlineEditorError {error} />
  </div>
  <div class="flex items-center gap-1">
    <InlineEditorActions
      {saving}
      onsave={() => markAction(commit)}
      oncancel={() => markAction(cancel)}
    />
  </div>
</div>
