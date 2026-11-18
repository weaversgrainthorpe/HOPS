<script lang="ts">
  import { isServerDown } from '$lib/stores/backendStatus';
  import Icon from '@iconify/svelte';
  import { onMount } from 'svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import { getAbout, getBackendVersion } from '$lib/utils/api';
  import { offlineCopy, offlineCopyLine } from '$lib/stores/offlineCopy';
  import { isAuthenticated } from '$lib/stores/auth';
  import Button from '$lib/components/shared/Button.svelte';
  import { latestVersion, latestLine, refreshLatestVersion, checkLatestNow } from '$lib/stores/latestVersion';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();

  let backendVersion = $state('...');
  let dataDir = $state('...');
  const frontendVersion = __APP_VERSION__;

  onMount(async () => {
    try {
      const data = await getBackendVersion();
      backendVersion = data.version || 'Unknown (the server sent no version)';
    } catch (e) {
      backendVersion = isServerDown(e) ? "Can't reach the HOPS server" : "Couldn't ask HOPS for its version. Reload the page.";
    }
  });

  onMount(async () => {
    try {
      dataDir = (await getAbout()).dataDir;
    } catch (e) {
      dataDir = "Not known: HOPS didn't say. Reload the page.";
    }
  });

  // The latest HOPS on GitHub, as the last Check now found it (this only reads HOPS's memory; HOPS asks GitHub only when Check now is pressed): one line in normal text.
  onMount(() => {
    void refreshLatestVersion();
  });
  let latest = $derived(latestLine($latestVersion));
  let offline = $derived(offlineCopyLine($offlineCopy, $isAuthenticated));
  let checkingNow = $state(false);
  let checkNowRefused = $state('');
  async function checkNow() {
    checkingNow = true;
    checkNowRefused = '';
    checkNowRefused = (await checkLatestNow()) ?? '';
    checkingNow = false;
  }
</script>

<!-- The shared dialog: its backdrop, Escape (only the topmost dialog closes), close button and portal. -->
<Modal id="about" {onClose} maxWidth="480px">
  {#snippet header()}
    <div class="about-header">
      <img class="logo" src="/logo.svg" alt="" width="48" height="48" />
      <div>
        <h2 id="about-title">HOPS</h2>
        <p class="acronym">Home Operations Portal System</p>
        <p class="tagline">A modern, self-hosted homepage dashboard</p>
      </div>
    </div>
  {/snippet}

    <!-- One version line; this page's and the HOPS server's only when they differ (VersionMismatchBanner explains). -->
    <div class="version-info">
      <!-- The same comparison as the mismatch banner (uiVersionMismatch): a pre-release label ("-rc1") is the
           server's only, so 3.2.0-rc1 and 3.2.0 are one version, shown with its label. -->
      {#if backendVersion.split('-')[0] === frontendVersion || backendVersion === '...'}
        <div class="version-item">
          <span class="label">Version</span>
          <span class="value">{backendVersion === '...' ? frontendVersion : backendVersion}</span>
        </div>
      {:else}
        <div class="version-item">
          <span class="label">This page</span>
          <span class="value">{frontendVersion}</span>
        </div>
        <div class="version-item">
          <span class="label">HOPS server</span>
          <span class="value">{backendVersion}</span>
        </div>
      {/if}
    </div>

    <div class="latest" class:error={latest.tone === 'error' && !checkingNow} data-testid="latest-version">
      <p>
        {#if checkingNow}
          Checking GitHub…
        {:else}
          {#if latest.tone === 'error'}<Icon icon="mdi:alert-circle-outline" width="16" class="latest-icon" />{/if}
          {latest.text}{#if latest.version}<strong>{latest.version}</strong>{'. '}{/if}{#if latest.link}<a
              href={latest.link.href}
              target={latest.link.newTab ? '_blank' : undefined}
              rel={latest.link.newTab ? 'noopener noreferrer' : undefined}
              onclick={latest.link.newTab ? undefined : onClose}>{latest.link.label}</a
            >{/if}{#if latest.note}{' '}<span class="latest-note">{latest.note}</span>{/if}
        {/if}
      </p>
      {#if latest.lastKnown && !checkingNow}
        <p class="last-known">{latest.lastKnown}</p>
      {/if}
      {#if $isAuthenticated}
        <p class="check-now-row">
          <Button variant="secondary" size="small" icon="mdi:update" loading={checkingNow} onclick={checkNow}>Check now</Button>
          {#if checkNowRefused}<span class="check-now-refused" role="status">{checkNowRefused}</span>{/if}
        </p>
      {/if}
    </div>

    <!-- What the offline copy is and its state, in the latest-version line's normal text, beside the data folder. -->
    <p class="offline-copy" class:error={offline.tone === 'error'} data-testid="offline-copy">
      {#if offline.tone === 'error'}<Icon icon="mdi:alert-circle-outline" width="16" class="line-icon" />{/if}
      <strong>Offline copy:</strong>
      {offline.text}{#if offline.link}{' '}<a href={offline.link.href} target="_blank" rel="noopener noreferrer">{offline.link.label}</a>{/if}
    </p>
    <p class="data-dir">Data folder: <code>{dataDir}</code></p>

    <div class="features">
      <h2>Features</h2>
      <ul>
        <li><Icon icon="mdi:view-dashboard" width="18" /> Multiple dashboards</li>
        <li><Icon icon="mdi:tab" width="18" /> Tabbed organisation</li>
        <li><Icon icon="mdi:drag" width="18" /> Drag-and-drop editing</li>
        <li><Icon icon="mdi:image" width="18" /> Backgrounds & slideshows</li>
        <li><Icon icon="mdi:palette" width="18" /> 8 theme presets</li>
        <li><Icon icon="mdi:heart-pulse" width="18" /> Status checks, per tile, with on/off switches above</li>
        <li><Icon icon="mdi:upload" width="18" /> Custom icon uploads</li>
        <li><Icon icon="mdi:import" width="18" /> Homer / Dashy / Heimdall import</li>
        <li><Icon icon="mdi:qrcode" width="18" /> Dashboard QR codes</li>
        <li><Icon icon="mdi:backup-restore" width="18" /> Automatic safety backups</li>
        <li><Icon icon="mdi:shield-key" width="18" /> Secure sign-in</li>
        <li><Icon icon="mdi:format-size" width="18" /> Text size controls</li>
        <li><Icon icon="mdi:folder-multiple" width="18" /> Folders (nested, paged)</li>
        <li><Icon icon="mdi:radar" width="18" /> Network discovery</li>
        <li><Icon icon="mdi:bookmark-plus-outline" width="18" /> Add to HOPS from any web page</li>
        <li><Icon icon="mdi:home-switch-outline" width="18" /> Home & away addresses</li>
        <li><Icon icon="mdi:console" width="18" /> SSH and note tiles</li>
        <li><Icon icon="mdi:link" width="18" /> Dead link & duplicate finder</li>
        <li><Icon icon="mdi:keyboard" width="18" /> Search & keyboard navigation</li>
        <li><Icon icon="mdi:undo-variant" width="18" /> Undo / redo while editing</li>
        <li><Icon icon="mdi:cellphone-arrow-down" width="18" /> Add to your phone's home screen</li>
        <li><Icon icon="mdi:animation-play" width="18" /> Animations (optional)</li>
      </ul>
    </div>

    <div class="links">
      <a href="https://github.com/weaversgrainthorpe/HOPS" target="_blank" rel="noopener noreferrer" class="link-btn">
        <Icon icon="mdi:github" width="20" />
        GitHub
      </a>
      <a href="https://github.com/weaversgrainthorpe/HOPS/issues" target="_blank" rel="noopener noreferrer" class="link-btn">
        <Icon icon="mdi:bug" width="20" />
        Report issue
      </a>
    </div>

    <div class="credits">
      <p class="authors">Created by Jonathan Brown with Claude (Anthropic)</p>
      <p>Built with SvelteKit 2, Svelte 5, Go, and SQLite</p>
      <p class="heart-text">Made with <Icon icon="mdi:heart" width="14" class="heart" /> for the self-hosted community</p>
    </div>

</Modal>

<style>
  .about-header {
    display: flex;
    align-items: center;
    gap: 0.75rem;
  }

  .logo {
    display: block;
    flex: none;
  }

  .about-header h2 {
    font-size: 1.5rem;
    font-weight: 600;
    margin: 0;
    /* Solid stops: --accent is itself a gradient on three presets, and a gradient of gradients is invalid. */
    background: linear-gradient(135deg, var(--accent-solid), var(--accent-solid-hover));
    -webkit-background-clip: text;
    -webkit-text-fill-color: transparent;
    background-clip: text;
  }

  .acronym {
    color: var(--accent-text);
    font-size: 0.85rem;
    font-weight: 500;
    margin: 0;
    letter-spacing: 0.05em;
  }

  .tagline {
    color: var(--text-secondary);
    font-size: 0.9rem;
    margin: 0;
  }

  .version-info {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.75rem;
    margin-bottom: 1.5rem;
  }

  .version-item {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.25rem;
    padding: 0.75rem;
    background: var(--bg-tertiary);
    border-radius: 0.5rem;
  }

  .version-item .label {
    font-size: 0.75rem;
    color: var(--text-secondary);
  }

  .version-item .value {
    font-size: 1.25rem;
    font-weight: 600;
    font-family: monospace;
    color: var(--accent-text);
  }

  /* The latest-version line: normal body text, never the version-number style above. */
  .latest {
    margin: -0.75rem 0 0.75rem 0;
    font-size: 0.85rem;
    color: var(--text-primary);
    text-align: center;
    overflow-wrap: anywhere;
  }

  .latest p {
    margin: 0;
  }

  .latest.error > p:first-child {
    color: var(--color-error-text);
  }

  .latest :global(.latest-icon),
  .offline-copy :global(.line-icon) {
    vertical-align: -0.2em;
    margin-right: 0.25rem;
  }

  .latest a {
    color: var(--accent-text);
  }

  .latest-note,
  .last-known {
    color: var(--text-secondary);
  }

  .last-known {
    font-style: italic;
  }

  .check-now-row {
    display: flex;
    justify-content: center;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.5rem !important;
  }

  .check-now-refused {
    color: var(--color-error-text);
    font-size: 0.8rem;
  }

  /* The offline copy line: the latest-version line's normal text (never the version-number style). */
  .offline-copy {
    margin: 0 0 0.5rem 0;
    font-size: 0.85rem;
    color: var(--text-primary);
    text-align: center;
    overflow-wrap: anywhere;
  }

  .offline-copy.error {
    color: var(--color-error-text);
  }

  .offline-copy a {
    color: var(--accent-text);
  }

  .data-dir {
    margin: 0 0 1.5rem 0;
    font-size: 0.8rem;
    color: var(--text-secondary);
    text-align: center;
    overflow-wrap: anywhere;
  }

  .data-dir code {
    color: var(--text-primary);
  }

  .features {
    margin-bottom: 1.5rem;
  }

  .features h2 {
    font-size: 1rem;
    margin: 0 0 0.75rem 0;
    color: var(--text-secondary);
    font-weight: 500;
  }

  .features ul {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.5rem;
    list-style: none;
    padding: 0;
    margin: 0;
  }

  .features li {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.875rem;
    color: var(--text-primary);
  }

  .features li :global(svg) {
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .links {
    display: flex;
    gap: 0.75rem;
    margin-bottom: 1.5rem;
  }

  .link-btn {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.5rem;
    padding: 0.75rem;
    background: var(--bg-tertiary);
    border-radius: 0.5rem;
    color: var(--text-primary);
    text-decoration: none;
    font-size: 0.875rem;
    font-weight: 500;
    transition: all 0.2s;
  }

  .link-btn:hover {
    background: var(--accent-solid);
    color: var(--on-accent);
  }

  .credits {
    text-align: center;
    border-top: 1px solid var(--border);
    padding-top: 1rem;
  }

  .credits p {
    margin: 0 0 0.5rem 0;
    font-size: 0.75rem;
    color: var(--text-secondary);
  }

  .credits .authors {
    font-size: 0.85rem;
    color: var(--text-primary);
    font-weight: 500;
  }

  .heart-text {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.25rem;
  }

  .credits :global(.heart) {
    color: var(--color-error-text);
  }
</style>
