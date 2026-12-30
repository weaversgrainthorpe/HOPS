<script lang="ts">
  /**
   * The one way a page says a list (or anything else it reads) didn't load: "Couldn't load the X: why.",
   * a Retry button, and, when what was read earlier stays on the page, "The X below were loaded earlier
   * and may be out of date." (dim that list with the shared `.stale-data` class from app.css). Never an
   * empty list in its place: can't read is not the same as nothing there.
   */
  import ActionButton from './ActionButton.svelte';
  import { endSentence, withLead, NO_REASON } from '#lib/utils/errors.ts';

  interface Props {
    /** What didn't load, as it finishes "Couldn't load …": "the icons", "your backgrounds", "this dashboard's settings". */
    what: string;
    /** Why, as HOPS or the browser said it. Null on a dashboard for someone who isn't told why (`toldWhy`, stores/auth). */
    error: string | null;
    /** `error` is already HOPS's whole sentence saying what couldn't be read ("Couldn't count …"): shown as it is. */
    whole?: boolean;
    /** What was read earlier is still shown below it. */
    stale?: boolean;
    /** Says what is out of date when the plain "The <what> below were loaded earlier…" doesn't fit. */
    staleNote?: string;
    /** One more sentence after the reason ("Only the built-in pictures are shown."). */
    note?: string;
    /** Reads it again. A promise keeps the button busy until it settles. */
    onretry: () => unknown;
    /** Only where several Retry buttons share a page ("Retry loading Home"). */
    retryLabel?: string;
  }

  let { what, error, whole = false, stale = false, staleNote, note, onretry, retryLabel }: Props = $props();

  let busy = $state(false);
  async function retry() {
    busy = true;
    try {
      await onretry();
    } finally {
      busy = false;
    }
  }

  const message = $derived(
    error === null
      ? `Couldn't load ${what}. Click Retry in a minute.`
      : endSentence(whole && error ? error : withLead(`Couldn't load ${what}`, error || NO_REASON))
  );
  const plural = $derived(what.replace(/^(the|your|these)\s+/i, ''));
  const outOfDate = $derived(staleNote ?? `The ${plural} below were loaded earlier and may be out of date.`);
</script>

<div class="alert-error load-error" role="alert" data-load-error>
  <p class="load-error-text">
    {message}{#if note}{' '}{note}{/if}
    {#if stale}<br /><span data-stale-note>{outOfDate}</span>{/if}
  </p>
  <ActionButton action="retry" small {busy} ariaLabel={retryLabel} onclick={() => void retry()} />
</div>

<style>
  .load-error {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1rem;
    margin: 0 0 1.25rem;
  }
  .load-error-text {
    flex: 1 1 16rem;
    min-width: 0;
    margin: 0;
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  .load-error :global(.action-btn) {
    flex: none;
  }
</style>
