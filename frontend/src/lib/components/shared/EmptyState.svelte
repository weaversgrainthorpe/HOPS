<script lang="ts">
  /**
   * THE empty and no-match look for a list (Task 67, consistency audit 2 L1), on app.css .empty-state:
   *  - an empty list: "No … yet." and how to add one, optionally with a big picture (`icon`);
   *  - a search or filter with no results: "Nothing matches …" with a Clear search (only a search was
   *    typed) or Clear filters (something was chosen too) button, `clear`, that resets what was typed
   *    or chosen. Never a big picture: the list isn't empty.
   * Either way it is a status, so a screen reader hears it when the list changes to it.
   */
  import Icon from '@iconify/svelte';
  import type { Snippet } from 'svelte';

  interface Props {
    /** The sentence. Or pass `children` for one with markup. */
    text?: string;
    children?: Snippet;
    /** A big picture for an empty list; ignored when `clear` is given. */
    icon?: string;
    /** No match: the button's word and what it resets. */
    clear?: { label: 'Clear search' | 'Clear filters'; onclick: () => void };
    [attr: `data-${string}`]: string | boolean | undefined;
  }

  let { text, children, icon, clear, ...rest }: Props = $props();
</script>

<div class="empty-state" role="status" data-empty={clear ? 'no-match' : 'empty'} {...rest}>
  {#if icon && !clear}<Icon {icon} />{/if}
  <p>{#if children}{@render children()}{:else}{text}{/if}</p>
  {#if clear}
    <button type="button" class="btn-secondary" onclick={clear.onclick}>{clear.label}</button>
  {/if}
</div>
