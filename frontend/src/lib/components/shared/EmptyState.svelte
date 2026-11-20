<script lang="ts">
  /**
   * THE empty and no-match look for a list (Task 67, consistency audit 2 L1), on app.css .empty-state:
   *  - an empty list: "No … yet." and how to add one, optionally with a big picture (`icon`);
   *  - a search or filter with no results: "Nothing matches …" with a Clear search (only a search was
   *    typed) or Clear filters (something was chosen too) button, `clear`, that resets what was typed
   *    or chosen. Never a big picture: the list isn't empty.
   * It carries role="status": a screen reader that reads live regions as they appear says it, but many
   * don't announce one created with its words, so it is not relied on (the list's own heading and the
   * search box stay where they were). Clearing puts keyboard focus back where the person was searching
   * (`clear.focus`, usually the Search box): the button itself goes away as the list comes back.
   */
  import Icon from '@iconify/svelte';
  import Button from './Button.svelte';
  import { tick, type Snippet } from 'svelte';

  interface Props {
    /** The sentence. Or pass `children` for one with markup. */
    text?: string;
    children?: Snippet;
    /** A big picture for an empty list; ignored when `clear` is given. */
    icon?: string;
    /** An empty list's one way onwards (a primary button, "Create your first dashboard"); not with `clear`. */
    action?: Snippet;
    /** No match: the button's word and what it resets. */
    clear?: { label: 'Clear search' | 'Clear filters'; onclick: () => void; focus?: () => HTMLElement | null | undefined };
    [attr: `data-${string}`]: string | boolean | undefined;
  }

  let { text, children, icon, action, clear, ...rest }: Props = $props();

  async function doClear() {
    if (!clear) return;
    const { onclick, focus } = clear;
    onclick();
    await tick();
    focus?.()?.focus();
  }
</script>

<div class="empty-state" role="status" data-empty={clear ? 'no-match' : 'empty'} {...rest}>
  {#if icon && !clear}<Icon {icon} />{/if}
  <p>{#if children}{@render children()}{:else}{text}{/if}</p>
  {#if clear}
    <Button variant="secondary" onclick={() => void doClear()}>{clear.label}</Button>
  {:else if action}
    {@render action()}
  {/if}
</div>
