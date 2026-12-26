<script lang="ts">
  /**
   * A tick box with its On / Off word (rulebook 23): its name, then the box and the word, which always says what the
   * box says. The name is the box's accessible name.
   */
  import Icon from '@iconify/svelte';

  interface Props {
    /** The name's element id (unique on the page). */
    id: string;
    label: string;
    checked: boolean;
    /** Drawn before the name. */
    icon?: string;
    /** The id of the line under it that explains it. */
    describedby?: string;
  }
  let { id, label, checked = $bindable(), icon, describedby }: Props = $props();
</script>

<div class="tick-on-off">
  <span class="name" {id}>{#if icon}<Icon {icon} width="18" />{/if}{label}</span>
  <label><input type="checkbox" bind:checked aria-labelledby={id} aria-describedby={describedby} /> {checked ? 'On' : 'Off'}</label>
</div>

<style>
  .tick-on-off {
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.25rem 0.75rem;
  }
  .name,
  label {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    margin: 0;
    font-weight: 400;
    color: var(--text-primary);
  }
</style>
