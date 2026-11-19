<script lang="ts">
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Modal from '../shared/Modal.svelte';
  import TileIconField from './TileIconField.svelte';
  import { joinOneIcon, splitOneIcon } from '$lib/icons/oneIcon';
  import { type DiscoveryDetector, type DiscoveryDetectorInput, type SiteIconAnswer } from '$lib/utils/api';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import SiteIconPicture from './SiteIconPicture.svelte';
  import SiteIconFromAddress from './SiteIconFromAddress.svelte';
  import { detectorSiteIconUrl, SITE_ICON_USED_ROOT } from '$lib/settings/siteIcon';
  import DiscoveryCategoryField from './DiscoveryCategoryField.svelte';
  import { checkPattern, checkHeaderPattern, checkCertName, MAX_PER_LIST } from '$lib/settings/detectorPatterns';

  interface Props {
    detector: DiscoveryDetector | null;
    onSave: (input: DiscoveryDetectorInput) => void | Promise<void>;
    onCancel: () => void;
  }

  let { detector, onSave, onCancel }: Props = $props();

  // svelte-ignore state_referenced_locally
  let name = $state(detector?.name ?? '');
  // svelte-ignore state_referenced_locally
  let description = $state(detector?.description ?? '');
  // The icon, in the icon editor's two fields (one string on the server: $lib/icons/oneIcon).
  // svelte-ignore state_referenced_locally
  const startIcon = splitOneIcon(detector?.icon);
  let icon = $state<string | undefined>(startIcon.icon);
  let iconUrl = $state<string | undefined>(startIcon.iconUrl);
  // svelte-ignore state_referenced_locally
  let category = $state<string>(detector?.category ?? 'other');
  // svelte-ignore state_referenced_locally
  let portsText = $state((detector?.ports ?? []).join(', '));
  // svelte-ignore state_referenced_locally
  let pathsText = $state((detector?.paths ?? []).join('\n'));
  // svelte-ignore state_referenced_locally
  let urlPath = $state(detector?.urlPath ?? '');
  // svelte-ignore state_referenced_locally
  let bodyText = $state((detector?.bodyContains ?? []).join('\n'));
  // svelte-ignore state_referenced_locally
  let titleText = $state((detector?.titleContains ?? []).join('\n'));
  // svelte-ignore state_referenced_locally
  let headersText = $state((detector?.headerKeys ?? []).join('\n'));
  // svelte-ignore state_referenced_locally
  let bodyPatternsText = $state((detector?.bodyPatterns ?? []).join('\n'));
  // svelte-ignore state_referenced_locally
  let titlePatternsText = $state((detector?.titlePatterns ?? []).join('\n'));
  // svelte-ignore state_referenced_locally
  let headerPatternsText = $state((detector?.headerPatterns ?? []).join('\n'));
  // svelte-ignore state_referenced_locally
  let certNamesText = $state((detector?.certNames ?? []).join('\n'));
  // svelte-ignore state_referenced_locally
  let certPatternsText = $state((detector?.certPatterns ?? []).join('\n'));
  // The site icons it recognises: each an internal key (never shown) and its picture. dataUrl is a
  // picture not saved yet (Get icon, a scan row's seed), sent on save; src is what shows: that, or a stored
  // picture by its admin-only address, loaded lazily (the list never carries pictures). '' when it has none
  // (an older detector's), shown as "Site icon (no picture)".
  // svelte-ignore state_referenced_locally
  const storedPictures = new Set(detector?.faviconPictured ?? []);
  // svelte-ignore state_referenced_locally
  let siteIcons = $state<Array<{ hash: number; dataUrl: string; src: string }>>(
    (detector?.faviconHashes ?? []).map((hash) => {
      const dataUrl = detector?.faviconIcons?.[String(hash)] ?? '';
      const stored = !dataUrl && detector?.id && storedPictures.has(hash) ? detectorSiteIconUrl(detector.id, hash) : '';
      return { hash, dataUrl, src: dataUrl || stored };
    })
  );
  let siteIconInfo = $state('');
  let addingSiteIcon = $state(false);
  let siteIconNote = $state('');
  const MAX_SITE_ICONS = 100;

  function addSiteIcon(a: SiteIconAnswer & { hash: number }) {
    siteIconNote = '';
    if (siteIcons.some((s) => s.hash === a.hash)) {
      siteIconNote = 'That site icon is already in the list.';
      return;
    }
    if (siteIcons.length >= MAX_SITE_ICONS) {
      siteIconNote = `A detector can have at most ${MAX_SITE_ICONS} site icons. Remove one first.`;
      return;
    }
    siteIcons = [...siteIcons, { hash: a.hash, dataUrl: a.dataUrl ?? '', src: a.dataUrl ?? '' }];
    siteIconInfo = a.usedRoot ? SITE_ICON_USED_ROOT : '';
    addingSiteIcon = false;
  }

  function removeSiteIcon(hash: number) {
    siteIconNote = '';
    siteIconInfo = '';
    siteIcons = siteIcons.filter((s) => s.hash !== hash);
  }

  /** The new pictures to save, keyed by the site icon they show (stored ones stay on the server). */
  function siteIconPictures(): Record<string, string> {
    const out: Record<string, string> = {};
    for (const s of siteIcons) if (s.dataUrl) out[String(s.hash)] = s.dataUrl;
    return out;
  }
  // svelte-ignore state_referenced_locally
  let confidence = $state<'high' | 'medium'>(detector?.confidence ?? 'medium');
  // svelte-ignore state_referenced_locally
  let enabled = $state(detector?.enabled ?? true);

  let saving = $state(false);
  let saveError = $state('');
  let showIconEditor = $state(false);

  // The modal handles four distinct flows. They all share the same form
  // but the title and save-button text differ so the admin knows what's
  // about to happen.
  //
  //   - No detector at all → "New detector"            (POST creates user/*)
  //   - detector.id == "" (seeded from a result)  → "New detector"  (POST)
  //   - detector.source == 'user'                 → "Edit detector" (PATCH)
  //   - detector.source == 'bundled' + overridden → "Edit override" (PATCH)
  //   - detector.source == 'bundled' + !overridden→ "Customize"     (PATCH upserts)
  const mode = $derived.by(() => {
    if (!detector?.id) return 'new' as const;
    if (detector.source === 'user') return 'edit-user' as const;
    if (detector.overridden) return 'edit-override' as const;
    return 'customize' as const;
  });
  const modalTitle = $derived(
    mode === 'new' ? 'New detector'
    : mode === 'edit-user' ? `Edit detector — ${detector?.name}`
    : mode === 'edit-override' ? `Edit ${detector?.name} (your changes)`
    : `Customize — ${detector?.name}`
  );

  function splitLines(s: string): string[] {
    return s
      .split('\n')
      .map((x) => x.trim())
      .filter((x) => x.length > 0);
  }

  function parsePorts(s: string): number[] {
    const out: number[] = [];
    for (const piece of s.split(/[,\s]+/)) {
      const p = piece.trim();
      if (!p) continue;
      const n = Number(p);
      if (!Number.isFinite(n) || !Number.isInteger(n) || n < 1 || n > 65535) {
        throw new Error(`Invalid port "${p}" — must be an integer 1-65535`);
      }
      out.push(n);
    }
    return out;
  }

  function validate(): string {
    if (!name.trim()) return 'Give the detector a name.';
    if (name.length > 200) return 'Name must be 200 characters or fewer';
    try {
      const ports = parsePorts(portsText);
      if (ports.length === 0) return 'At least one port is required';
    } catch (e) {
      return e instanceof Error ? e.message : 'Ports invalid';
    }
    for (const path of splitLines(pathsText)) {
      if (!path.startsWith('/')) return `Path "${path}" must start with /`;
      if (path.includes('..')) return `Path "${path}" must not contain ..`;
    }
    if (urlPath && !urlPath.startsWith('/')) return 'Page to open must start with /';
    const body = splitLines(bodyText);
    const title = splitLines(titleText);
    const headers = splitLines(headersText);
    for (const b of body) if (b.length < 4) return `Body signature "${b}" is too short (min 4 chars)`;
    for (const t of title) if (t.length < 3) return `Title signature "${t}" is too short (min 3 chars)`;
    const lists: Array<[string, string[], (p: string) => string | null, string]> = [
      ['body patterns', splitLines(bodyPatternsText), checkPattern, 'Body'],
      ['title patterns', splitLines(titlePatternsText), checkPattern, 'Title'],
      ['header patterns', splitLines(headerPatternsText), checkHeaderPattern, 'Header'],
      ['certificate names', splitLines(certNamesText), checkCertName, ''],
      ['certificate patterns', splitLines(certPatternsText), checkPattern, 'Certificate'],
    ];
    let patternCount = 0;
    for (const [what, items, check, prefix] of lists) {
      if (items.length > MAX_PER_LIST) return `Too many ${what} (max ${MAX_PER_LIST}, got ${items.length})`;
      for (const it of items) {
        const reason = check(it);
        if (reason) {
          // Reasons that already name their list (header, certificate name) just get capitalised.
          const own = reason.startsWith('header pattern') || reason.startsWith('certificate name');
          return prefix && !own ? `${prefix} ${reason}` : reason[0].toUpperCase() + reason.slice(1);
        }
      }
      patternCount += items.length;
    }
    if (body.length + title.length + headers.length + siteIcons.length + patternCount === 0) {
      return 'Add at least one thing to match: page text, page title, header, site icon, pattern or certificate name';
    }
    return '';
  }

  async function handleSave() {
    const err = validate();
    if (err) {
      saveError = err;
      return;
    }
    saveError = '';
    saving = true;
    try {
      const input: DiscoveryDetectorInput = {
        name: name.trim(),
        description: description.trim(),
        icon: joinOneIcon(icon, iconUrl, detector?.icon),
        category,
        ports: parsePorts(portsText),
        paths: splitLines(pathsText),
        urlPath,
        bodyContains: splitLines(bodyText),
        titleContains: splitLines(titleText),
        headerKeys: splitLines(headersText).map((h) => h.toLowerCase()),
        faviconHashes: siteIcons.map((x) => x.hash),
        faviconIcons: siteIconPictures(),
        bodyPatterns: splitLines(bodyPatternsText),
        titlePatterns: splitLines(titlePatternsText),
        headerPatterns: splitLines(headerPatternsText),
        certNames: splitLines(certNamesText),
        certPatterns: splitLines(certPatternsText),
        confidence,
        enabled,
      };
      await onSave(input);
    } catch (e) {
      saveError = e instanceof Error ? e.message : "Couldn't save the detector";
    } finally {
      saving = false;
    }
  }

  function handleBeforeClose(): boolean {
    if (showIconEditor) {
      showIconEditor = false;
      return false;
    }
    return true;
  }
</script>

<Modal
  id="detector-edit-modal"
  title={modalTitle}
  titleIcon="mdi:radar"
  onClose={onCancel}
  onBeforeClose={handleBeforeClose}
  size="large"
>
  <div class="form">
    <div class="row">
      <label for="d-name">Name <span class="req">*</span></label>
      <input id="d-name" type="text" bind:value={name} placeholder="e.g. My self-hosted app" />
    </div>

    <div class="row">
      <label for="d-desc">Description</label>
      <input id="d-desc" type="text" bind:value={description} placeholder="e.g. Media server" />
    </div>

    <div class="row">
      <label for="d-cat">Category</label>
      <DiscoveryCategoryField id="d-cat" bind:value={category} manageLink />
    </div>

    <div class="row">
      <span class="label-text">Icon</span>
      <!-- THE icon field: Edit icon opens the one icon editor (a detector stores one icon, no background colour). -->
      <TileIconField bind:icon bind:iconUrl bind:open={showIconEditor} emptyIsNoIcon background={false} ownerName={name} />
    </div>

    <div class="row row-split">
      <div>
        <label for="d-ports">Ports <span class="req">*</span></label>
        <input id="d-ports" type="text" bind:value={portsText} placeholder="80, 443, 8080" />
        <p class="hint">Comma- or space-separated. Each port 1-65535.</p>
      </div>
      <div>
        <label for="d-urlpath">Page to open</label>
        <input id="d-urlpath" type="text" bind:value={urlPath} placeholder="/" />
        <p class="hint">Where the dashboard tile opens. Blank = root.</p>
      </div>
    </div>

    <div class="row">
      <label for="d-paths">Extra pages to check (one per line)</label>
      <textarea id="d-paths" bind:value={pathsText} rows="3" placeholder="/login&#10;/api/status"></textarea>
      <p class="hint">Pages to check when the main page doesn't match. Each must start with /. Optional.</p>
    </div>

    <fieldset class="signatures">
      <legend>Match signatures <span class="req">*</span> <span class="hint inline">— at least one across these</span></legend>

      <div class="row">
        <label for="d-body">Page text contains (one per line)</label>
        <textarea id="d-body" bind:value={bodyText} rows="3" placeholder="MyApp&#10;myapp-version"></textarea>
        <p class="hint">Exact text (capitals matter) found in the page. At least 4 characters each.</p>
      </div>

      <div class="row">
        <label for="d-title">Title contains (one per line)</label>
        <textarea id="d-title" bind:value={titleText} rows="2" placeholder="MyApp"></textarea>
        <p class="hint">Case-insensitive substring match against the &lt;title&gt; element. Min 3 chars each.</p>
      </div>

      <div class="row">
        <label for="d-headers">Response headers present (one per line)</label>
        <textarea id="d-headers" bind:value={headersText} rows="2" placeholder="e.g. x-served-by"></textarea>
        <p class="hint">Any of these response headers being present counts as a match.</p>
      </div>

      <div class="row">
        <label for="d-body-pat">Page text patterns (one per line)</label>
        <textarea id="d-body-pat" bind:value={bodyPatternsText} rows="2" placeholder="pi-?hole.*admin"></textarea>
        <p class="hint">Patterns are regular expressions (a text-matching language), capitals ignored, matched against the page text. Min 4 chars, max 200, up to 20. A pattern that matches nothing in particular (such as <code>.*</code>) is refused.</p>
      </div>

      <div class="row">
        <label for="d-title-pat">Title patterns (one per line)</label>
        <textarea id="d-title-pat" bind:value={titlePatternsText} rows="2" placeholder="^my ?app"></textarea>
        <p class="hint">Regular expressions matched against the &lt;title&gt; element. Same limits as page text patterns.</p>
      </div>

      <div class="row">
        <label for="d-header-pat">Header patterns (one per line)</label>
        <textarea id="d-header-pat" bind:value={headerPatternsText} rows="2" placeholder="server: ^FTL"></textarea>
        <p class="hint">Each line is <code>name: regexp</code>: the header name, then a regular expression for its value. To match on a header being present at all, use Response headers present.</p>
      </div>

      <div class="row">
        <label for="d-cert-names">Certificate names (one per line)</label>
        <textarea id="d-cert-names" bind:value={certNamesText} rows="2" placeholder="pve-ssl"></textarea>
        <p class="hint">Text found in the names in the site's HTTPS certificate (capitals ignored). Min 4 chars. A certificate match on its own gives medium confidence.</p>
      </div>

      <div class="row">
        <label for="d-cert-pat">Certificate patterns (one per line)</label>
        <textarea id="d-cert-pat" bind:value={certPatternsText} rows="2" placeholder="^pihole\."></textarea>
        <p class="hint">Regular expressions matched against the certificate's common name and alternative names.</p>
      </div>

      <div class="row">
        <span class="label-text" id="d-site-icons-label">Site icons</span>
        {#if siteIcons.length > 0}
          <ul class="chips" aria-labelledby="d-site-icons-label" data-testid="detector-site-icons">
            {#each siteIcons as s, i (s.hash)}
              <li class="chip">
                <SiteIconPicture src={s.src} size={24} />
                {#if !s.src}<span>Site icon (no picture)</span>{/if}
                <button type="button" class="chip-remove" onclick={() => removeSiteIcon(s.hash)} title="Remove" aria-label="Remove site icon {i + 1}">
                  <Icon icon="mdi:close" width="14" />
                </button>
              </li>
            {/each}
          </ul>
        {/if}
        {#if addingSiteIcon}
          <SiteIconFromAddress id="d-site-icon-address" onFound={addSiteIcon} onChange={() => (siteIconNote = '')} />
          <div><ActionButton action="cancel" small onclick={() => { addingSiteIcon = false; siteIconNote = ''; }} /></div>
        {:else}
          <div><Button variant="secondary" size="small" icon="mdi:plus" onclick={() => { addingSiteIcon = true; siteIconNote = ''; }}>Add site icon</Button></div>
        {/if}
        {#if siteIconNote}<p class="field-error" role="alert">{siteIconNote}</p>{/if}
        {#if siteIconInfo}<p class="hint" data-testid="detector-used-root">{siteIconInfo}</p>{/if}
        <p class="hint">
          HOPS recognises a site by its icon (the small picture in a browser tab), which rarely changes
          between versions. Add a site icon from the site's address. If HOPS already recognises a site
          by its icon but names it wrongly, add that site's icon here: your detector wins.
        </p>
      </div>
    </fieldset>

    <div class="row row-split">
      <div>
        <label for="d-conf">Confidence</label>
        <select id="d-conf" bind:value={confidence}>
          <option value="high">High — ticked for you in the scan results</option>
          <option value="medium">Medium — not ticked</option>
        </select>
      </div>
      <div class="enabled-row">
        <label class="check">
          <input type="checkbox" bind:checked={enabled} />
          <span>On</span>
        </label>
        <p class="hint">A detector that is Off stays in the list but doesn't match during scans.</p>
      </div>
    </div>

    {#if saveError}
      <div class="error">{saveError}</div>
    {/if}
  </div>

  {#snippet footer()}
    <div class="footer">
      <ActionButton action="cancel" onclick={onCancel} disabled={saving} />
      <ActionButton action={mode === 'new' ? 'create' : 'save'} onclick={handleSave} busy={saving} />
    </div>
  {/snippet}
</Modal>


<style>
  .form { display: flex; flex-direction: column; gap: 1rem; }
  .row { display: flex; flex-direction: column; gap: 0.3rem; }
  .row-split { flex-direction: row; gap: 1rem; }
  /* Phones: one field per line, so a field's words are never cut short. */
  @media (max-width: 640px) { .row-split { flex-direction: column; } }
  .row-split > div { flex: 1; display: flex; flex-direction: column; gap: 0.3rem; }
  input[type="text"], select, textarea {
    width: 100%; box-sizing: border-box;
  }
  textarea { resize: vertical; font-family: var(--font-mono); }
  .hint { margin: 0.1rem 0 0; }
  .hint.inline { display: inline; font-weight: 400; }
  .req { color: var(--color-error-text); }
  fieldset.signatures {
    border: 1px solid var(--border); border-radius: 0.5rem;
    padding: 0.8rem 1rem 1rem; display: flex; flex-direction: column; gap: 0.8rem;
  }
  fieldset.signatures legend { padding: 0 0.5rem; }
  .check { display: inline-flex; gap: 0.4rem; align-items: center; cursor: pointer; }
  .enabled-row { display: flex; flex-direction: column; gap: 0.3rem; justify-content: center; }
  .error {
    background: color-mix(in srgb, var(--color-error) 10%, transparent); color: var(--color-error-text);
    border: 1px solid color-mix(in srgb, var(--color-error) 35%, transparent);
    border-radius: 0.4rem; padding: 0.5rem 0.8rem;
    font-size: var(--font-small);
  }
  .footer { display: flex; justify-content: flex-end; gap: 0.5rem; padding-top: 0.5rem; }
  /* Site icons: the "Addresses to scan" chips (Settings › Discovery › New scan), each with its remove ×. */
  .chips { list-style: none; margin: 0; padding: 0.5rem; display: flex; flex-wrap: wrap; gap: 0.35rem; background: var(--bg-secondary); border: 1px solid var(--border); border-radius: var(--radius-md); }
  .chip { display: inline-flex; align-items: center; gap: 0.3rem; background: var(--bg-tertiary); border: 1px solid var(--border); border-radius: 999px; padding: 0.2rem 0.55rem 0.2rem 0.5rem; font-size: var(--font-small); }
  .chip-remove { background: transparent; border: none; color: var(--text-secondary); cursor: pointer; display: inline-flex; align-items: center; border-radius: 50%; padding: 0.05rem; }
  .chip-remove:hover { background: color-mix(in srgb, var(--color-error) 15%, transparent); color: var(--color-error); }
</style>
