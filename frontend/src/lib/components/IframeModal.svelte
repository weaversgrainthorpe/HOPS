<script lang="ts">
  import CloseButton from '$lib/components/shared/CloseButton.svelte';
  import { focusTrap } from '$lib/utils/focusTrap';
  import { dialogContentKeydown, dialogWindowEscape } from '$lib/utils/dialogKeys';
  import { safeFrameUrl } from '$lib/utils/url';

  interface Props {
    url: string;
    title: string;
    onClose: () => void;
  }

  let { url, title, onClose }: Props = $props();
  // Only an http(s) address is ever framed: javascript:, data:,
  // ssh:, ftp: and the rest are refused here, whatever the caller passed.
  const frameSrc = $derived(safeFrameUrl(url));

  let dialogEl = $state<HTMLElement>();
  // Escape: the content element handles it (dialogKeys); window is the fallback for focus outside.
  function handleKeydown(e: KeyboardEvent) {
    dialogWindowEscape(e, dialogEl, onClose);
  }
</script>

<svelte:window onkeydown={handleKeydown} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="modal-backdrop" onclick={onClose}>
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

    <div class="iframe-container">
      {#if frameSrc}
        <iframe src={frameSrc} title={title} sandbox="allow-same-origin allow-scripts allow-forms allow-popups"></iframe>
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
