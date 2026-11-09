<script lang="ts">
  import { isServerDown } from '$lib/stores/backendStatus';
  import Icon from '@iconify/svelte';
  import { onMount } from 'svelte';
  import { focusTrap } from '$lib/utils/focusTrap';
  import { getAbout, getBackendVersion } from '$lib/utils/api';
  import { offlineCopy, type OfflineCopyState } from '$lib/stores/offlineCopy';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();

  let backendVersion = $state('...');
  let dataDir = $state('...');
  const frontendVersion = __APP_VERSION__;
  const OFFLINE_COPY_TEXT: Record<OfflineCopyState, string> = {
    checking: 'Setting up…',
    ready: 'Ready',
    'needs-https': 'Needs https:// or localhost',
    unavailable: 'Not available in this browser',
    failed: "Couldn't be saved",
    'update-failed': "Couldn't be updated; the previous version is still kept"
  };

  onMount(async () => {
    try {
      const data = await getBackendVersion();
      backendVersion = data.version || 'Unknown (the server sent no version)';
    } catch (e) {
      backendVersion = isServerDown(e) ? "Can't reach the server" : 'Error';
    }
  });

  onMount(async () => {
    try {
      dataDir = (await getAbout()).dataDir;
    } catch (e) {
      dataDir = `Not known: ${e instanceof Error ? e.message : String(e)}`;
    }
  });

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      onClose();
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="modal-overlay" onclick={onClose} onkeydown={(e) => e.key === 'Escape' && onClose()} role="dialog" aria-modal="true" aria-labelledby="about-title" tabindex="-1">
  <div class="modal-content" onclick={(e) => e.stopPropagation()} role="presentation" use:focusTrap>
    <button class="close-btn" onclick={onClose} aria-label="Close">
      <Icon icon="mdi:close" width="24" />
    </button>

    <div class="about-header">
      <div class="logo">
        <img src="/logo.svg" alt="" width="64" height="64" />
      </div>
      <h1 id="about-title">HOPS</h1>
      <p class="acronym">Home Operations Portal System</p>
      <p class="tagline">A modern, self-hosted homepage dashboard</p>
    </div>

    <div class="version-info">
      <div class="version-item">
        <span class="label">Frontend</span>
        <span class="value">{frontendVersion}</span>
      </div>
      <div class="version-item">
        <span class="label">Backend</span>
        <span class="value">{backendVersion}</span>
      </div>
      <div class="version-item">
        <span class="label">Offline copy</span>
        <span class="value">{OFFLINE_COPY_TEXT[$offlineCopy]}</span>
      </div>
    </div>

    <p class="data-dir">Data folder: <code>{dataDir}</code></p>

    <div class="features">
      <h2>Features</h2>
      <ul>
        <li><Icon icon="mdi:view-dashboard" width="18" /> Multiple dashboards</li>
        <li><Icon icon="mdi:tab" width="18" /> Tabbed organization</li>
        <li><Icon icon="mdi:drag" width="18" /> Drag-and-drop editing</li>
        <li><Icon icon="mdi:image" width="18" /> Backgrounds & slideshows</li>
        <li><Icon icon="mdi:palette" width="18" /> 8 theme presets</li>
        <li><Icon icon="mdi:heart-pulse" width="18" /> Status checks, per tile, with on/off switches above</li>
        <li><Icon icon="mdi:upload" width="18" /> Custom icon uploads</li>
        <li><Icon icon="mdi:import" width="18" /> Homer / Dashy / Heimdall import</li>
        <li><Icon icon="mdi:qrcode" width="18" /> Dashboard QR codes</li>
        <li><Icon icon="mdi:backup-restore" width="18" /> Automatic safety backups</li>
        <li><Icon icon="mdi:shield-key" width="18" /> CSRF + bcrypt security</li>
        <li><Icon icon="mdi:format-size" width="18" /> Text size controls</li>
        <li><Icon icon="mdi:folder-multiple" width="18" /> Folders (nested, paged)</li>
        <li><Icon icon="mdi:radar" width="18" /> Network discovery</li>
        <li><Icon icon="mdi:bookmark-plus-outline" width="18" /> Add to HOPS from any web page</li>
        <li><Icon icon="mdi:home-export-outline" width="18" /> Home & away addresses</li>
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
  </div>
</div>

<style>
  .modal-overlay {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.5);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: var(--z-modal);
    padding: 1rem;
  }

  .modal-content {
    background: var(--bg-secondary);
    border-radius: 1rem;
    padding: 2rem;
    max-width: 480px;
    width: 100%;
    max-height: 90vh;
    overflow-y: auto;
    position: relative;
    box-shadow: 0 25px 50px -12px rgba(0, 0, 0, 0.25);
  }

  .close-btn {
    position: absolute;
    top: 1rem;
    right: 1rem;
    background: transparent;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0.5rem;
    border-radius: 0.5rem;
    transition: all 0.2s;
  }

  .close-btn:hover {
    background: var(--bg-tertiary);
    color: var(--text-primary);
  }

  .about-header {
    text-align: center;
    margin-bottom: 1.5rem;
  }

  .logo {
    margin-bottom: 0.5rem;
  }

  .logo img {
    display: block;
    margin: 0 auto;
  }

  .about-header h1 {
    font-size: 2rem;
    margin: 0 0 0.25rem 0;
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
    margin: 0 0 0.25rem 0;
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

  .data-dir {
    margin: -0.75rem 0 1.5rem 0;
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
