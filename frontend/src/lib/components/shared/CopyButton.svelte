<script lang="ts">
  // THE Copy button (UI rulebook 56, same-job audit D13): every copy to the clipboard in HOPS. A copy that
  // worked says so with a toast ("Copied the X") and its icon turns into a tick for a moment; one that
  // failed says why, with the one failure sentence (copyFailText), and shows no tick (never silent).
  // Where the result has a place on screen (Add to HOPS' note), `onresult` shows it there instead of a toast.
  import { onDestroy, tick } from 'svelte';
  import Button from './Button.svelte';
  import { ACTIONS } from './actions';
  import { toast } from '$lib/stores/toast';
  import { copyText, copyFailText } from '$lib/utils/clipboard';
  import { COPIED_SHOW_MS, globalAnimationScope, playCopied } from '$lib/editor/drag/flourishes';

  interface Props {
    /** What is copied (or a function that makes it when clicked). */
    text: string | (() => string);
    /** What it is, for the messages ("address", "uninstall line"). */
    what: string;
    /** The button's word (default "Copy"): "Copy name", "Copy the details". */
    label?: string;
    /** The word for it in the failure sentence's "Select it" ("them" for the details). */
    pronoun?: string;
    /** The success toast, when it says more than "Copied the <what>" ("Copied 40 log lines"). */
    copiedText?: () => string;
    /** A sentence added after the failure ("Or click Download text to save the lines as a file."). */
    failExtra?: string;
    /** The result in a place on screen instead of a toast. */
    onresult?: (ok: boolean, message: string) => void;
    /** The icon alone (a row of actions), with `ariaLabel` saying which row. */
    iconOnly?: boolean;
    ariaLabel?: string;
    title?: string;
    size?: 'small' | 'medium';
    disabled?: boolean;
    class?: string;
  }

  let {
    text, what, label = ACTIONS.copy.label, pronoun = 'it', copiedText, failExtra, onresult,
    iconOnly = false, ariaLabel, title, size = 'small', disabled = false, class: className = ''
  }: Props = $props();
  let copied = $state(false);
  let wrap = $state<HTMLElement | null>(null);
  let timer: ReturnType<typeof setTimeout> | undefined;

  function say(ok: boolean, message: string) {
    if (onresult) onresult(ok, message);
    else if (ok) toast.success(message);
    else toast.error(message);
  }

  async function copy() {
    try {
      // Made inside the try: a builder that fails is said like any other failure (never silent).
      const value = typeof text === 'function' ? text() : text;
      await copyText(value);
    } catch (e) {
      say(false, copyFailText(what, e, pronoun) + (failExtra ? ` ${failExtra}` : ''));
      return;
    }
    say(true, copiedText ? copiedText() : `Copied the ${what}`);
    copied = true;
    clearTimeout(timer);
    timer = setTimeout(() => (copied = false), COPIED_SHOW_MS);
    await tick();
    playCopied(globalAnimationScope(), wrap?.querySelector('svg') ?? null);
  }

  onDestroy(() => clearTimeout(timer));
</script>

<span class="copy-button" bind:this={wrap} data-copied={copied ? 'true' : undefined}>
  <Button
    variant="secondary"
    {size}
    class={`${iconOnly ? 'btn-icon' : ''} ${className}`.trim()}
    icon={copied ? 'mdi:check' : ACTIONS.copy.icon}
    data-action="copy"
    {disabled}
    ariaLabel={ariaLabel ?? (iconOnly ? label : undefined)}
    title={title ?? (iconOnly ? label : undefined)}
    onclick={() => void copy()}
  >{#if !iconOnly}{label}{/if}</Button>
</span>

<style>
  .copy-button {
    display: inline-flex;
  }
</style>
