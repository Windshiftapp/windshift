<script>
  import Input from '../components/Input.svelte';

  let {
    id,
    label,
    type = 'text',
    value = $bindable(''),
    placeholder,
    icon: Icon,
    disabled = false,
    autofocus = false,
  } = $props();
</script>

<div>
  <label for={id} class="block text-sm mb-2 text-ds-text">
    {label}
  </label>
  <div class="relative">
    <div class="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none">
      <Icon class="h-4 w-4 text-ds-text-subtle" />
    </div>
    <Input
      {id}
      {type}
      dataAutofocus={autofocus}
      bind:value
      {placeholder}
      required
      class="block w-full pl-10 pr-3 py-2.5 rounded-md border border-ds-border bg-ds-surface leading-5 text-ds-text focus:outline-none focus:ring-2"
      {disabled}
    />
  </div>
</div>
