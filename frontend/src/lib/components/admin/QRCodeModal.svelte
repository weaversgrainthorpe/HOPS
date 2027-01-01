<script lang="ts">
  import CopyButton from '#lib/components/shared/CopyButton.svelte';
  import { downloadBlob, downloadName } from '#lib/utils/download.ts';
  import { buildQrSvg, withNameLabel } from '#lib/utils/qrLogo.ts';
  import Icon from '@iconify/svelte';
  import Modal from '#lib/components/shared/Modal.svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import { toast } from '#lib/stores/toast.ts';
  import { dashboardHref } from '#lib/stores/config.ts';
  import { opensOnlyOnThisComputer } from '#lib/utils/thisComputer.ts';

  interface Props {
    /** The dashboard to generate a QR code for */
    dashboard: { id: string; name: string; path: string; adminOnly?: boolean };
    onClose: () => void;
  }

  let { dashboard, onClose }: Props = $props();

  // Build the full URL the user's phone will visit. This intentionally uses
  // window.location.origin so it works for any deployment topology — local
  // IP, mDNS hostname, reverse proxy, port forward — without configuration.
  const fullUrl = $derived(
    typeof window !== 'undefined' ? window.location.origin + dashboardHref(dashboard.path) : dashboardHref(dashboard.path)
  );

  // Who can't open the code: said in place of "Scan with a phone camera" (Task 8.35).
  const here = typeof window !== 'undefined' ? window.location.hostname : '';
  const warnings = $derived([
    ...(opensOnlyOnThisComputer(here)
      ? [
          `Only this computer can open this code: HOPS is open here at ${here}, which on a phone means the phone itself. ` +
            'Open HOPS by the address other computers use, such as "http://192.168.1.10:8080", and show the QR code there.'
        ]
      : []),
    ...(dashboard.adminOnly === true
      ? ["This dashboard is Admin only: a phone doesn't show it, and a tablet or computer does only once you are signed in there."]
      : [])
  ]);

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
    downloadBlob(new Blob([labelled], { type: 'image/svg+xml' }), downloadName(`qr ${dashboard.name}`, 'svg'));
  }

  // Convert dashboard name to a safe filename
</script>

<Modal
  id="qr-code"
  title="QR code"
  titleIcon="mdi:qrcode"
  onClose={onClose}
  size="small"
>
  <div class="qr-content">
    <h3 class="dashboard-name">{dashboard.name}</h3>

    {#if qrError}
      <div class="alert-error">
        <Icon icon="mdi:alert-circle-outline" width="20" />
        Couldn't make the QR code: {qrError}
      </div>
    {:else if qrSvg}
      {#each warnings as warning (warning)}
        <div class="alert-warning qr-warning" role="status" data-testid="qr-warning">
          <Icon icon="mdi:alert-outline" width="20" />
          <p>{warning}</p>
        </div>
      {/each}
      <!-- The qrcode library's SVG plus the bundled HOPS logo (no user input); safe to render -->
      <div class="qr-frame">
        {@html qrSvg}
      </div>
      {#if warnings.length === 0}
        <p class="qr-hint">Scan with a phone camera to open this dashboard.</p>
      {/if}
      <div class="url-row">
        <code class="url-text" title={fullUrl}>{fullUrl}</code>
        <CopyButton text={fullUrl} what="address" label="Copy address" iconOnly />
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

  /* The look is app.css .alert-warning; this only lays it out, as the Export dialog's unsaved note. */
  .qr-warning {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    width: 100%;
    box-sizing: border-box;
  }
  .qr-warning :global(svg) {
    flex: none;
  }
  .qr-warning p {
    flex: 1;
    margin: 0;
    overflow-wrap: anywhere;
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
    font-size: var(--font-small);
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
    font-family: var(--font-mono);
    font-size: var(--font-tiny);
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    background: transparent;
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
