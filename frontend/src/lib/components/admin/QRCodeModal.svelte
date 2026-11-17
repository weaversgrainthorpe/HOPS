<script lang="ts">
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { buildQrSvg, withNameLabel } from '$lib/utils/qrLogo';
  import Icon from '@iconify/svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import { toast } from '$lib/stores/toast';
  import { copyText, copyFailText } from '$lib/utils/clipboard';
  import { dashboardHref } from '$lib/stores/config';

  interface Props {
    /** The dashboard to generate a QR code for */
    dashboard: { id: string; name: string; path: string };
    onClose: () => void;
  }

  let { dashboard, onClose }: Props = $props();

  // Build the full URL the user's phone will visit. This intentionally uses
  // window.location.origin so it works for any deployment topology — local
  // IP, mDNS hostname, reverse proxy, port forward — without configuration.
  const fullUrl = $derived(
    typeof window !== 'undefined' ? window.location.origin + dashboardHref(dashboard.path) : dashboardHref(dashboard.path)
  );

  let qrSvg = $state('');
  let qrError = $state('');

  // Regenerate the QR code whenever the URL changes (rare, but handles the
  // case where this modal is reused for different dashboards via key prop).
  $effect(() => {
    // Level H with the HOPS bunny in the centre; the bunny is in the SVG, so the
    // download has it too.
    buildQrSvg(fullUrl)
      .then((svg) => {
        qrSvg = svg;
        qrError = '';
      })
      .catch((err: unknown) => {
        qrError = err instanceof Error && err.message ? err.message : 'no reason was given';
      });
  });

  async function handleCopy() {
    try {
      await copyText(fullUrl);
      toast.success('Copied the address');
    } catch (e) {
      toast.error(copyFailText('address', e));
    }
  }

  function handleDownload() {
    if (!qrSvg) return;

    // The download is labelled with the dashboard's name above the code, so a printed copy says
    // what it opens.
    let labelled: string;
    try {
      labelled = withNameLabel(qrSvg, dashboard.name);
    } catch (err) {
      console.error('QR download', err);
      toast.error("Couldn't make the QR code picture. Reload the page and try again.");
      return;
    }
    const blob = new Blob([labelled], { type: 'image/svg+xml' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `qr-${slugify(dashboard.name)}.svg`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  }

  // Convert dashboard name to a safe filename
  function slugify(name: string): string {
    return (
      name
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-+|-+$/g, '') || 'dashboard'
    );
  }
</script>

<Modal
  id="qr-code"
  title="QR code"
  titleIcon="mdi:qrcode"
  onClose={onClose}
  maxWidth="420px"
>
  <div class="qr-content">
    <h3 class="dashboard-name">{dashboard.name}</h3>

    {#if qrError}
      <div class="alert-error">
        <Icon icon="mdi:alert-circle" width="20" />
        Couldn't make the QR code: {qrError}
      </div>
    {:else if qrSvg}
      <!-- The qrcode library's SVG plus the bundled HOPS logo (no user input); safe to render -->
      <div class="qr-frame">
        {@html qrSvg}
      </div>
      <p class="qr-hint">Scan with a phone camera to open this dashboard.</p>
      <div class="url-row">
        <code class="url-text" title={fullUrl}>{fullUrl}</code>
        <button
          type="button"
          class="copy-btn"
          onclick={handleCopy}
          title="Copy address"
          aria-label="Copy address"
        >
          <Icon icon="mdi:content-copy" width="18" />
        </button>
      </div>
    {:else}
      <div class="loading">
        <Icon icon="mdi:loading" width="32" class="spin" />
        <span>Generating QR code…</span>
      </div>
    {/if}
  </div>

  {#snippet footer()}
    <div class="modal-actions">
      <Button variant="secondary" icon="mdi:download" onclick={handleDownload} disabled={!qrSvg}>
        Download QR code
      </Button>
      <ActionButton action="close" onclick={onClose} />
    </div>
  {/snippet}
</Modal>

<style>
  .qr-content {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 1rem;
    padding: 0.5rem 0;
  }

  /* The dashboard name labels the code ("a little bigger"): large and in the
     primary text colour, wrapping rather than truncating a long name. */
  .dashboard-name {
    margin: 0;
    font-size: 1.5rem;
    font-weight: 700;
    line-height: 1.25;
    text-align: center;
    overflow-wrap: anywhere;
    color: var(--text-primary);
  }

  .qr-frame {
    background: white;
    padding: 1rem;
    border-radius: 0.5rem;
    line-height: 0;
    box-shadow: 0 4px 12px rgba(0, 0, 0, 0.15);
  }

  /* Make the SVG QR code fill its container — qrcode lib emits inline width/height */
  .qr-frame :global(svg) {
    display: block;
    width: 100%;
    height: auto;
    max-width: 320px;
  }

  .qr-hint {
    margin: 0;
    font-size: 0.875rem;
    color: var(--text-secondary);
    text-align: center;
  }

  .url-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    width: 100%;
    background: var(--bg-tertiary);
    border-radius: var(--radius-md);
    padding: 0.5rem 0.5rem 0.5rem 0.75rem;
  }

  .url-text {
    flex: 1;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 0.8125rem;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    background: transparent;
  }

  .copy-btn {
    display: flex;
    align-items: center;
    justify-content: center;
    background: transparent;
    border: none;
    cursor: pointer;
    color: var(--text-secondary);
    padding: 0.375rem;
    border-radius: var(--radius-sm);
    transition: all var(--transition-normal);
  }

  .copy-btn:hover {
    background: var(--bg-secondary);
    color: var(--text-primary);
  }

  .loading {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
    padding: 2rem;
    color: var(--text-secondary);
  }

  .modal-actions {
    display: flex;
    gap: 0.75rem;
    justify-content: flex-end;
    width: 100%;
  }

  /* Mobile: stack footer buttons */
  @media (max-width: 480px) {
    .modal-actions {
      flex-direction: column-reverse;
    }
    .modal-actions :global(.btn) {
      width: 100%;
    }
  }
</style>
