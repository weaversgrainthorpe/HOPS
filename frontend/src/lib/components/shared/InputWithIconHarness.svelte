<script lang="ts">
  import InputWithIcon from './InputWithIcon.svelte';
  let { value = $bindable(''), onclick }: { value?: string; onclick?: () => void } = $props();
</script>

<InputWithIcon bind:value ariaLabel="Address">
  <button type="button" class="field-icon" aria-label="Open thing" {onclick}>o</button>
</InputWithIcon>
