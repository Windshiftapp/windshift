<script>
  import Panel from '../components/Panel.svelte';

  let { icon: Icon, title, description, spaced = true, action = undefined, children = undefined } = $props();
</script>

<div class:mt-4={spaced}>
  <Panel padding="spacious">
    <div class="flex items-start gap-4">
      <div class="p-2 rounded-lg bg-ds-background-neutral">
        <Icon class="w-5 h-5 text-ds-icon" />
      </div>
      <div class="min-w-0 flex-1">
        <div class="flex items-center justify-between gap-4">
          <div class="min-w-0">
            <h3 class="text-base text-ds-text">{title}</h3>
            <p class="text-sm mt-1 text-ds-text-subtle">{description}</p>
          </div>
          {@render action?.()}
        </div>
        {@render children?.()}
      </div>
    </div>
  </Panel>
</div>
