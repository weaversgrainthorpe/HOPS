<script lang="ts">
  import { ICON_TOTAL_ABOUT } from '#lib/icons/iconCountWords.ts';
  import { dateStyle, hopsNow } from '#lib/utils/dateTime.ts';
  import { isServerDown } from '#lib/stores/backendStatus.ts';
  import Icon from '@iconify/svelte';
  import { onMount } from 'svelte';
  import Modal from '#lib/components/shared/Modal.svelte';
  import { getAbout, getBackendVersion } from '#lib/utils/api.ts';
  import { offlineCopy, offlineCopyLine } from '#lib/stores/offlineCopy.ts';
  import { isAuthenticated, toldWhy } from '#lib/stores/auth.ts';
  import Button from '#lib/components/shared/Button.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { errorReason } from '#lib/utils/errors.ts';
  import { latestVersion, latestLine, refreshLatestVersion, checkLatestNow } from '#lib/stores/latestVersion.ts';
  import { REPORT_ISSUE_LABEL } from '#lib/utils/reportWhere.ts';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();

  let backendVersion = $state('...');
  /** Why the HOPS server's version couldn't be read (null: read, or still asking). */
  let versionError = $state<{ what: string; error: string } | null>(null);
  let dataDir = $state('...');
  /** Why the data folder couldn't be read (null: read, or still asking). */
  let dataDirError = $state<{ what: string; error: string } | null>(null);
  const frontendVersion = __APP_VERSION__;

  // Can't reach HOPS, or it answered with an error: the shared couldn't-load look, with Retry (tenet 12).
  async function loadVersion() {
    try {
      const data = await getBackendVersion();
      backendVersion = data.version || 'Unknown (the server sent no version)';
      versionError = null;
    } catch (e) {
      backendVersion = '...';
      // Can't reach it, or HOPS's own reason (NO_REASON when it gave none): "Couldn't load … : why" (entry 39).
      versionError = { what: "the HOPS server's version", error: isServerDown(e) ? "the server can't be reached" : errorReason(e) };
    }
  }
  onMount(() => void loadVersion());

  // The data folder is the admin's (GET /api/about is admin-only): About is for everyone (owner, 2026-11-27),
  // but a visitor's never asks for it, and shows no Data folder line. Signing in while About is open asks then.
  // Can't reach HOPS, or its reason: the same couldn't-load look as the version line, with Retry (tenet 12, Task 199).
  async function loadDataDir() {
    try {
      dataDir = (await getAbout()).dataDir;
      dataDirError = null;
    } catch (e) {
      dataDir = '...';
      dataDirError = { what: 'the data folder', error: isServerDown(e) ? "the server can't be reached" : errorReason(e) };
    }
  }
  let askedDataDir = false;
  $effect(() => {
    if (!$isAuthenticated || askedDataDir) return;
    askedDataDir = true;
    void loadDataDir();
  });

  // The latest HOPS on GitHub, as the last Check now found it (this only reads HOPS's memory; HOPS asks GitHub only when Check now is pressed): one line in normal text.
  // A visitor's About says nothing about newer versions (owner, 2026-11-27: "A visitor's About shows which
  // version this is, and nothing about checking for newer versions, which only the admin can do."), and
  // never asks.
  let askedLatest = false;
  $effect(() => {
    if (!$isAuthenticated || askedLatest) return;
    askedLatest = true;
    void refreshLatestVersion();
  });
  let latest = $derived(latestLine($latestVersion, new Date(hopsNow()), $dateStyle));
  let offline = $derived(offlineCopyLine($offlineCopy, $isAuthenticated));
  /** A version split after each dot and dash: it breaks only there, and only when it can't fit one line. */
  const versionParts = (v: string) => (v.match(/[^.-]+[.-]?|[.-]/g) ?? [v]);
  let checkingNow = $state(false);
  let checkNowRefused = $state('');
  async function checkNow() {
    checkingNow = true;
    checkNowRefused = '';
    checkNowRefused = (await checkLatestNow()) ?? '';
    checkingNow = false;
  }
</script>

{#snippet versionText(v: string)}{#each versionParts(v) as part, i (i)}{part}<wbr />{/each}{/snippet}

<!-- The shared dialog: its backdrop, Escape (only the topmost dialog closes), close button and portal. -->
<Modal id="about" {onClose} size="medium">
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
      {#if versionError}
        <div class="version-item">
          <span class="caption">This page</span>
          <span class="value">{@render versionText(frontendVersion)}</span>
        </div>
      {:else if backendVersion.split('-')[0] === frontendVersion || backendVersion === '...'}
        <div class="version-item">
          <span class="caption">Version</span>
          <span class="value">{@render versionText(backendVersion === '...' ? frontendVersion : backendVersion)}</span>
        </div>
      {:else}
        <div class="version-item">
          <span class="caption">This page</span>
          <span class="value">{@render versionText(frontendVersion)}</span>
        </div>
        <div class="version-item">
          <span class="caption">HOPS server</span>
          <span class="value">{@render versionText(backendVersion)}</span>
        </div>
      {/if}
    </div>

    {#if versionError}
      <LoadError what={versionError.what} error={$toldWhy ? versionError.error : null} onretry={loadVersion} />
    {/if}

    <!-- The newer-version line and Check now: the signed-in admin's only. -->
    {#if $isAuthenticated}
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
        {#if latest.notKept && !checkingNow}
          <p class="not-kept" data-testid="latest-not-kept"><Icon icon="mdi:alert-circle-outline" width="16" class="latest-icon" />{latest.notKept}</p>
        {/if}
        <p class="check-now-row">
          <Button variant="secondary" size="small" icon="mdi:update" loading={checkingNow} onclick={checkNow}>Check now</Button>
          {#if checkNowRefused}<span class="check-now-refused" role="status">{checkNowRefused}</span>{/if}
        </p>
      </div>
    {/if}

    <!-- What the offline copy is and its state, in the latest-version line's normal text, beside the data folder. -->
    <p class="offline-copy" class:error={offline.tone === 'error'} data-testid="offline-copy">
      {#if offline.tone === 'error'}<Icon icon="mdi:alert-circle-outline" width="16" class="line-icon" />{/if}
      <strong>Offline copy:</strong>
      {offline.text}{#if offline.link}{' '}<a href={offline.link.href} target="_blank" rel="noopener noreferrer">{offline.link.label}</a>{/if}
    </p>
    {#if $isAuthenticated}
      {#if dataDirError}
        <LoadError what={dataDirError.what} error={dataDirError.error} onretry={loadDataDir} />
      {:else}
        <p class="data-dir">Data folder: <code>{dataDir}</code></p>
      {/if}
    {/if}

    <div class="features">
      <h2>Features</h2>
      <h3>Build</h3>
      <ul>
        <li><Icon icon="mdi:cog-outline" width="18" /> Everything set in the browser: no config files</li>
        <li><Icon icon="mdi:view-dashboard" width="18" /> Multiple dashboards, each with its own tabs</li>
        <li><Icon icon="mdi:folder-multiple" width="18" /> Folders inside folders, in 7 looks</li>
        <li><Icon icon="mdi:drag" width="18" /> Tiles in 5 sizes: drag and drop, tick several, undo and redo</li>
        <li><Icon icon="mdi:console" width="18" /> Link, SSH, remote script and note tiles</li>
        <li><Icon icon="mdi:script-text-play-outline" width="18" /> Run scripts on your computers through the HOPS helper</li>
        <li><Icon icon="mdi:keyboard" width="18" /> Search every dashboard; keyboard navigation</li>
        <li><Icon icon="mdi:home-switch-outline" width="18" /> Home and away addresses</li>
      </ul>
      <h3>Look</h3>
      <ul>
        <li><Icon icon="mdi:palette" width="18" /> 8 theme presets, dark, light or auto, previewed live</li>
        <li><Icon icon="mdi:image" width="18" /> Backgrounds and slideshows on dashboards, tabs and folders</li>
        <li><Icon icon="mdi:apps" width="18" /> {ICON_TOTAL_ABOUT} built-in icons plus your own, all kept inside HOPS, so they always show, with or without the internet</li>
        <li><Icon icon="mdi:format-size" width="18" /> Text size and Recently used, chosen per browser</li>
        <li><Icon icon="mdi:animation-play" width="18" /> Animations and date style, set once for everyone</li>
      </ul>
      <h3>Find and check</h3>
      <ul>
        <li><Icon icon="mdi:heart-pulse" width="18" /> Status checks you turn on per tile</li>
        <li><Icon icon="mdi:radar" width="18" /> Network discovery of 90+ homelab services</li>
        <li><Icon icon="mdi:link" width="18" /> Dead link and duplicate finder</li>
        <li><Icon icon="mdi:bookmark-plus-outline" width="18" /> Add to HOPS bookmark for any web page</li>
      </ul>
      <h3>Keep and share</h3>
      <ul>
        <li><Icon icon="mdi:backup-restore" width="18" /> Automatic backups; download, upload and restore</li>
        <li><Icon icon="mdi:export" width="18" /> Export and import; tiles from Homer, Dashy and Heimdall</li>
        <li><Icon icon="mdi:cloud-off-outline" width="18" /> An offline copy when HOPS can't be reached (over https)</li>
        <li><Icon icon="mdi:qrcode" width="18" /> Dashboard QR codes and your phone's home screen</li>
        <li><Icon icon="mdi:shield-key" width="18" /> Viewing needs no password; changing anything, and running remote script tiles, needs the admin's (unless a tile lets visitors)</li>
        <li><Icon icon="mdi:update" width="18" /> Check for a newer HOPS when you ask</li>
        <li><Icon icon="mdi:restart" width="18" /> Restart HOPS from Settings</li>
      </ul>
    </div>

    <div class="links">
      <a href="https://github.com/weaversgrainthorpe/HOPS" target="_blank" rel="noopener noreferrer" class="about-link">
        <Icon icon="mdi:github" width="20" />
        GitHub
      </a>
      <a href="https://github.com/weaversgrainthorpe/HOPS/issues" target="_blank" rel="noopener noreferrer" class="about-link">
        <Icon icon="mdi:bug" width="20" />
        {REPORT_ISSUE_LABEL}
      </a>
    </div>

    <div class="credits">
      <p class="authors">Created by Jonathan Brown with Claude (Anthropic)</p>
      <p>Built with SvelteKit 2, Svelte 5, Go, and SQLite</p>
      <!-- What HOPS is built from, each under its own licence: the link downloads THIRD_PARTY_NOTICES.md and
           every licence's text from this HOPS itself (GET /api/licences), so it is no outside link and opens no
           tab. Font Awesome Free's CC BY 4.0 requires its credit to be shown, so it is named under it, with an
           outside link that opens as the links above do (owner 2026-11-24: not as if Font Awesome were the only
           source). -->
      <p data-testid="licence-credits">HOPS includes open-source software, icons and photos, each under its own licence (<a href="/api/licences" download>download the licence texts</a>).</p>
      <p data-testid="fa-credit">Font Awesome icons: <a href="https://fontawesome.com/license/free" target="_blank" rel="noopener noreferrer">Font Awesome Free</a> by Fonticons, Inc., CC BY 4.0</p>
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
    font-size: var(--font-small);
    font-weight: 500;
    margin: 0;
    letter-spacing: 0.05em;
  }

  .tagline {
    color: var(--text-secondary);
    font-size: var(--font-small);
    margin: 0;
  }

  /* Centred, as the rest of About: each box as wide as its version (on one line where there is room). */
  .version-info {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 0.75rem;
    margin-bottom: 1.5rem;
  }

  .version-item {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.25rem;
    min-width: 0;
    max-width: 100%;
    box-sizing: border-box;
    padding: 0.75rem 1rem;
    background: var(--bg-tertiary);
    border-radius: 0.5rem;
  }

  .version-item .caption {
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }

  .version-item .value {
    font-size: 1.25rem;
    font-weight: 600;
    font-family: var(--font-mono);
    color: var(--accent-text);
    text-align: center;
    /* Breaks only after a dot (its <wbr>) or a dash, and only when the line can't fit: never inside a part. */
    overflow-wrap: normal;
    word-break: normal;
  }

  /* The latest-version line: normal body text, never the version-number style above. */
  .latest {
    margin: -0.75rem 0 0.75rem 0;
    font-size: var(--font-small);
    color: var(--text-primary);
    text-align: center;
    overflow-wrap: anywhere;
  }

  .latest p {
    margin: 0;
  }

  .latest.error > p:first-child,
  .latest .not-kept {
    color: var(--color-error-text);
  }

  .latest :global(.latest-icon),
  .offline-copy :global(.line-icon) {
    vertical-align: -0.2em;
    margin-right: 0.25rem;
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
    font-size: var(--font-tiny);
  }

  /* The offline copy line: the latest-version line's normal text (never the version-number style). */
  .offline-copy {
    margin: 0 0 0.5rem 0;
    font-size: var(--font-small);
    color: var(--text-primary);
    text-align: center;
    overflow-wrap: anywhere;
  }

  .offline-copy.error {
    color: var(--color-error-text);
  }


  .data-dir {
    margin: 0 0 1.5rem 0;
    font-size: var(--font-tiny);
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

  .features h3 {
    font-size: var(--font-small);
    margin: 0.75rem 0 0.4rem 0;
    color: var(--text-secondary);
    font-weight: 600;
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
    font-size: var(--font-small);
    color: var(--text-primary);
  }

  .features li :global(svg) {
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .links {
    display: flex;
    justify-content: center;
    gap: 1.5rem;
    margin-bottom: 1.5rem;
  }

  .about-link {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    font-size: var(--font-small);
    font-weight: 500;
  }

  .credits {
    text-align: center;
    border-top: 1px solid var(--border);
    padding-top: 1rem;
  }

  .credits p {
    margin: 0 0 0.5rem 0;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }

  .credits .authors {
    font-size: var(--font-small);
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
