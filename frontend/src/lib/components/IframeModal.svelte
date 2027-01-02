<script lang="ts">
  import CloseButton from '#lib/components/shared/CloseButton.svelte';
  import { focusTrap } from '#lib/utils/focusTrap.ts';
  import { dialogContentKeydown, dialogWindowEscape } from '#lib/utils/dialogKeys.ts';
  import Button from '#lib/components/shared/Button.svelte';
  import { safeFrameUrl } from '#lib/utils/url.ts';
  import { portal } from '#lib/utils/portal.ts';
  import { backdropClose } from '#lib/utils/backdropClose.ts';
  import { FRAME_BLANK_HINT } from '#lib/utils/frameCheck.ts';

  interface Props {
    url: string;
    title: string;
    onClose: () => void;
    /** Open in a new tab (the "Blank?" line): the caller opens the tile's own address there, and closes this window. */
    onNewTab: () => void;
  }

  let { url, title, onClose, onNewTab }: Props = $props();
  // Only an http(s) address is ever framed: javascript:, data:,
  // ssh:, ftp: and the rest are refused here, whatever the caller passed.
  const frameSrc = $derived(safeFrameUrl(url));

  // A site that doesn't let other pages show it leaves the window blank, and the page can't tell: one line says
  // so, with the way out (the tile's own address in a new tab, as its "In a new tab" setting would open it). Only
  // for a site outside HOPS: HOPS never opens itself in a new tab (R8).
  // safeFrameUrl gives either a HOPS page ('/…') or an http(s) address it has already read.
  const outside = $derived(
    !!frameSrc && !frameSrc.startsWith('/') && new URL(frameSrc).origin !== location.origin
  );

  let dialogEl = $state<HTMLElement>();
  // Escape: the content element handles it (dialogKeys); window is the fallback for focus outside.
  function handleKeydown(e: KeyboardEvent) {
    dialogWindowEscape(e, dialogEl, onClose);
  }
</script>

<svelte:window onkeydown={handleKeydown} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<!-- Drawn at the top of the page (use:portal, as the shared dialogs are), over the header and the tab bar. -->
<div class="modal-backdrop" use:backdropClose={onClose} use:portal>
  <div
    bind:this={dialogEl}
    class="modal-content"
    onclick={(e) => e.stopPropagation()}
    onkeydown={(e) => dialogContentKeydown(e, onClose)}
    role="dialog"
    aria-modal="true"
    aria-labelledby="iframe-modal-title"
    tabindex="-1"
    use:focusTrap
  >
    <div class="modal-header">
      <h2 id="iframe-modal-title">{title}</h2>
      <CloseButton onclick={onClose} />
    </div>

    {#if outside}
      <p class="blank-hint" data-testid="frame-blank-hint">
        <span>{FRAME_BLANK_HINT}</span>
        <Button variant="secondary" size="small" onclick={onNewTab}>Open in a new tab</Button>
      </p>
    {/if}
    <div class="iframe-container">
      {#if frameSrc}
        <iframe src={frameSrc} title={title} sandbox="allow-same-origin allow-scripts allow-forms allow-popups"></iframe>
        <!-- Tab from the last thing in the page lands here, and goes round to Close (focusTrap). -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <span class="page-end" tabindex="0" aria-hidden="true" data-trap-end></span>
      {:else}
        <p class="frame-refused" role="alert">This tile's address can't be shown here: only web addresses (http:// or https://) can open inside HOPS. Edit the tile and set "When clicked, open" to In a new tab.</p>
      {/if}
    </div>
  </div>
</div>

<style>
  .modal-backdrop {
    position: fixed;
    top: 0;
    left: 0;
    right: 0;
    bottom: 0;
    background: rgba(0, 0, 0, 0.7);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: var(--z-modal-overlay);
    padding: 1rem;
  }

  .modal-content {
    background: var(--bg-secondary);
    border-radius: 0.75rem;
    box-shadow: 0 10px 40px var(--shadow);
    width: 100%;
    max-width: 1400px;
    height: 90vh;
    display: flex;
    flex-direction: column;
  }

  .modal-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 1rem 1.5rem;
    border-bottom: 1px solid var(--border);
    flex-shrink: 0;
  }

  .modal-header h2 {
    margin: 0;
    font-size: 1.25rem;
    color: var(--text-primary);
  }

  .iframe-container {
    flex: 1;
    position: relative;
    overflow: hidden;
    border-radius: 0 0 0.75rem 0.75rem;
  }

  /* Takes no room beside the page, so nothing scrolls to it. */
  .page-end {
    position: absolute;
    top: 0;
    left: 0;
  }

  .blank-hint {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem 0.75rem;
    margin: 0;
    padding: 0.4rem 1.5rem;
    border-bottom: 1px solid var(--border);
    font-size: var(--font-small);
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .frame-refused {
    margin: 1.5rem;
    color: var(--text-primary);
  }

  iframe {
    width: 100%;
    height: 100%;
    border: none;
    background: white;
  }
</style>
