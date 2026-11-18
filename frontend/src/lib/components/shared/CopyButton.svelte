<script lang="ts">
  import { errorReason, errorReasonInline } from '$lib/utils/errors';
  // A "Copy" button for a line to paste (install, update, move, uninstall). A copy that worked says so
  // with a toast and its icon turns into a tick for a moment, then back; one that failed says why with
  // an error toast and shows no tick (never a silent failure).
  import { onDestroy, tick } from 'svelte';
  import Button from './Button.svelte';
  import { ACTIONS } from './actions';
  import { toast } from '$lib/stores/toast';
  import { copyText } from '$lib/utils/clipboard';
  import { COPIED_SHOW_MS, globalAnimationScope, playCopied } from '$lib/editor/drag/flourishes';

  interface Props {
    /** What is copied. */
    text: string;
    /** What it is, for the toasts ("uninstall line"). */
    what: string;
    disabled?: boolean;
  }

  let { text, what, disabled = false }: Props = $props();
  let copied = $state(false);
  let wrap = $state<HTMLElement | null>(null);
  let timer: ReturnType<typeof setTimeout> | undefined;

  const errText = (e: unknown) => errorReasonInline(e);

  async function copy() {
    try {
      await copyText(text);
    } catch (e) {
      toast.error(`Couldn't copy the ${what}: ${errText(e)}. Select it and copy it instead.`);
      return;
    }
    toast.success(`Copied the ${what}`);
    copied = true;
    clearTimeout(timer);
    timer = setTimeout(() => (copied = false), COPIED_SHOW_MS);
    await tick();
    playCopied(globalAnimationScope(), wrap?.querySelector('svg') ?? null);
  }

  onDestroy(() => clearTimeout(timer));
</script>

<span class="copy-button" bind:this={wrap} data-copied={copied ? 'true' : undefined}>
  <Button variant="secondary" size="small" icon={copied ? 'mdi:check' : ACTIONS.copy.icon} {disabled} onclick={() => void copy()}>{ACTIONS.copy.label}</Button>
</span>

<style>
  .copy-button {
    display: inline-flex;
  }
</style>
