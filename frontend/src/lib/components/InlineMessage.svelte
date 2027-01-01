<script>
  let { message, code = {}, strong = {} } = $props();
</script>

{#each message.split(/\{(\w+)\}/) as part, index}
  {#if index % 2 === 0}
    {part}
  {:else if Object.hasOwn(code, part)}
    <code>{code[part]}</code>
  {:else if Object.hasOwn(strong, part)}
    <strong>{strong[part]}</strong>
  {:else}
    {`{${part}}`}
  {/if}
{/each}
