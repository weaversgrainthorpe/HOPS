<script lang="ts">
  import Icon from '@iconify/svelte';
  import { focusTrap } from '$lib/utils/focusTrap';
  import { dialogContentKeydown, dialogWindowEscape } from '$lib/utils/dialogKeys';
  import { safeFrameUrl, safeOpenUrl } from '$lib/utils/url';

  interface Props {
    url: string;
    title: string;
    onClose: () => void;
  }

  let { url, title, onClose }: Props = $props();

  // Defence-in-depth: the rendered anchors' href is set only if the URL
  // passes scheme validation (no javascript:/data:/vbscript:). If invalid,
  // href falls back to "#" so a click can never navigate into a dangerous
  // scheme even if the onclick handler somehow doesn't fire (right-click
  // open-in-new-tab, ctrl-click, prefetch, etc.). The visible URL text in
  // the modal still shows whatever the admin typed.
  // The popup offers only http(s) addresses.
  let webUrl = $derived(safeFrameUrl(url));
  let safeHref = $derived(webUrl ?? '#');

  let dialogEl = $state<HTMLElement>();
  // Escape: the content element handles it (dialogKeys); window is the fallback for focus outside.
  function handleKeydown(e: KeyboardEvent) {
    dialogWindowEscape(e, dialogEl, onClose);
  }

  function openInNewTab() {
    if (webUrl) safeOpenUrl(webUrl, '_blank');
    onClose();
  }

  function open(target: '_blank' | '_self', e: MouseEvent) {
    e.preventDefault();
    if (webUrl) safeOpenUrl(webUrl, target);
    onClose();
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
    aria-labelledby="popup-modal-title"
    tabindex="-1"
    use:focusTrap
  >
    <div class="modal-header">
      <h2 id="popup-modal-title">{title}</h2>
      <div class="header-actions">
        <button class="action-btn" onclick={openInNewTab} title="Open in new tab">
          <Icon icon="mdi:open-in-new" width="20" />
        </button>
        <button class="close-btn" onclick={onClose} title="Close (Esc)" aria-label="Close">
          <Icon icon="mdi:close" width="24" />
        </button>
      </div>
    </div>

    <div class="modal-body">
      <div class="info-box">
        <Icon icon="mdi:information-outline" width="24" />
        <div>
          <p><strong>Opening:</strong> {title}</p>
          <p style="margin-top: 0.5rem; color: var(--text-secondary);">{url}</p>
          {#if !webUrl}
            <p role="alert" style="margin-top: 0.5rem;">This address can't be opened from here: only web addresses (http:// or https://) can. Edit the tile and set "When clicked, open" to In a new tab.</p>
          {/if}
        </div>
      </div>

      <div class="action-buttons">
        <a href={safeHref} target="_blank" class="btn-primary" onclick={(e) => open('_blank', e)}>
          <Icon icon="mdi:open-in-new" width="20" />
          Open in new tab
        </a>
        <a href={safeHref} class="btn-secondary" onclick={(e) => open('_self', e)}>
          <Icon icon="mdi:link" width="20" />
          Open in this tab
        </a>
      </div>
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
    background: var(--bg-primary);
    border-radius: 0.75rem;
    box-shadow: 0 10px 40px var(--shadow);
    width: 100%;
    max-width: 600px;
    display: flex;
    flex-direction: column;
  }

  .modal-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 1rem 1.5rem;
    border-bottom: 1px solid var(--border);
  }

  .modal-header h2 {
    margin: 0;
    font-size: 1.25rem;
    color: var(--text-primary);
  }

  .header-actions {
    display: flex;
    gap: 0.5rem;
  }

  .action-btn {
    background: none;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0.5rem;
    border-radius: 0.375rem;
    transition: all 0.2s;
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .action-btn:hover {
    background: var(--bg-tertiary);
    color: var(--text-primary);
  }

  .close-btn {
    background: none;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0.5rem;
    border-radius: 0.375rem;
    transition: all 0.2s;
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .close-btn:hover {
    background: var(--bg-tertiary);
    color: var(--text-primary);
  }

  .modal-body {
    padding: 2rem 1.5rem;
  }

  .info-box {
    display: flex;
    gap: 1rem;
    padding: 1rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    margin-bottom: 2rem;
  }

  .info-box p {
    margin: 0;
    color: var(--text-primary);
  }

  .action-buttons {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  /* PopupModal uses larger buttons with rounded corners for prominent popup actions.
     Base .btn-primary, .btn-secondary styles are defined globally in app.css. */
  .btn-primary,
  .btn-secondary {
    padding: 0.875rem 1.5rem;
    border-radius: 0.5rem;
    border: 1px solid;
    text-decoration: none;
  }

  .btn-primary {
    border-color: var(--accent);
  }

  .btn-primary:hover {
    border-color: var(--accent-hover);
  }

  .btn-secondary {
    background: var(--bg-secondary);
    border-color: var(--border);
  }

  .btn-secondary:hover {
    border-color: var(--accent);
  }
</style>
