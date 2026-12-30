<script lang="ts">
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import Modal from '../shared/Modal.svelte';
  import { editTitle } from '#lib/utils/editTitle.ts';
  import TileIconField from './TileIconField.svelte';
  import { addFoundIcon } from '#lib/utils/api.ts';
  import type { DetectorSave, ListedDetector, PictureEntry } from '#lib/generated/wire.ts';
  import type { DetectorRuleKind } from '#lib/generated/lists.ts';
  import DiscoveryCategoryField from './DiscoveryCategoryField.svelte';
  import {
    detectorRefusal, parsePorts, type DetectorSeed,
    MAX_PATTERN_LEN, MIN_PATTERN_LEN, MIN_TITLE_TEXT_LEN, MAX_PER_LIST,
  } from '#lib/settings/detectorPatterns.ts';
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';
  import { errorReasonShort } from '#lib/utils/errors.ts';

  interface Props {
    /** The detector Edit… opened, as the list sent it; null for a new one (Add detector, or made from a result). */
    detector: ListedDetector | null;
    /** A new one made from a scan's result: the form opens filled in with it. */
    seed?: DetectorSeed;
    onSave: (input: DetectorSave) => void | Promise<void>;
    onCancel: () => void;
  }

  let { detector, seed, onSave, onCancel }: Props = $props();

  // The length and count rules every pattern and certificate field shares, as its refusal says them (review 3.7b R2).
  const limits = `At least ${countWords(MIN_PATTERN_LEN, 'character')} and at most ${formatCount(MAX_PATTERN_LEN)} each, up to ${countWords(MAX_PER_LIST, 'line')}.`;

  // svelte-ignore state_referenced_locally
  const from = { rules: detector?.rules ?? seed?.rules ?? {} };
  const lines = (kind: DetectorRuleKind) => ((from.rules as Partial<Record<string, string[]>>)[kind] ?? []).join('\n');

  // svelte-ignore state_referenced_locally
  let name = $state(detector?.name ?? seed?.name ?? '');
  // svelte-ignore state_referenced_locally
  let description = $state(detector?.description ?? '');
  // The icon: ONE pointer (as a tab's or a folder's: iconPointer.ts), held and saved as it is.
  // svelte-ignore state_referenced_locally
  let icon = $state<string | undefined>(detector?.icon || undefined);
  /** The entry of the icon picked for it (one of yours is drawn from it). */
  let iconEntry = $state<PictureEntry | undefined>(undefined);
  /** The page's own icon a scan found (a seed's): offered while no icon is chosen, kept as one of your icons on Save. */
  // svelte-ignore state_referenced_locally
  let found = $state(seed?.found ?? '');
  const foundOffered = $derived(found !== '' && !(icon ?? '').trim());
  // svelte-ignore state_referenced_locally
  let category = $state<string>(detector?.category || seed?.category || 'other');
  // svelte-ignore state_referenced_locally
  let portsText = $state((detector?.ports ?? seed?.ports ?? []).join(', '));
  let pathsText = $state(lines('path'));
  // svelte-ignore state_referenced_locally
  let urlPath = $state(detector?.urlPath ?? '');
  let bodyText = $state(lines('body-contains'));
  let titleText = $state(lines('title-contains'));
  let headersText = $state(lines('header-key'));
  let bodyPatternsText = $state(lines('body-pattern'));
  let titlePatternsText = $state(lines('title-pattern'));
  let headerPatternsText = $state(lines('header-pattern'));
  let certNamesText = $state(lines('cert-name'));
  let certPatternsText = $state(lines('cert-pattern'));
  // svelte-ignore state_referenced_locally
  let confidence = $state<'high' | 'medium'>(detector?.confidence === 'high' || (!detector && seed?.confidence === 'high') ? 'high' : 'medium');
  // svelte-ignore state_referenced_locally
  let enabled = $state(detector?.enabled ?? true);

  let saving = $state(false);
  let saveError = $state('');
  let showIconEditor = $state(false);

  // The modal handles four flows. They all share the same form but the title and save-button text differ so the
  // admin knows what's about to happen:
  //   - no detector (Add detector, or made from a result) → "New detector" (POST: one of yours)
  //   - one of yours                                      → "Edit detector: <name>" (PUT)
  //   - a built-in you changed                            → "Edit detector: <name>" (PUT), a line says you changed it
  //   - a built-in as HOPS has it                         → "Edit detector: <name>" (PUT makes your copy, unless only On
  //                                                         changed: then it is only switched), a line says so
  const mode = $derived.by(() => {
    if (!detector) return 'new' as const;
    if (!detector.builtIn) return 'edit-user' as const;
    if (detector.changed) return 'edit-override' as const;
    return 'customize' as const;
  });
  // The title names the detector as the dialog opened, as every edit dialog does (Task 124):
  // "Edit detector: Proxmox" or "New detector". Whether it is built-in, or a built-in you changed,
  // is the line at the top of the body (builtInNote).
  const heading = $derived(mode === 'new' ? editTitle('detector', '', true) : editTitle('detector', detector?.name));
  const builtInNote = $derived(
    mode === 'customize' ? 'This is a built-in detector. Saving keeps your changes as your own copy of it. Ticking or unticking On alone only switches it on or off.'
    : mode === 'edit-override' ? "You've changed this built-in detector. Reset to built-in, on the Detectors list, puts back HOPS's version."
    : ''
  );

  function splitLines(s: string): string[] {
    return s
      .split('\n')
      .map((x) => x.trim())
      .filter((x) => x.length > 0);
  }

  /** The save's rules, from the boxes: one per line, blank lines left out. */
  function rulesNow(): Record<DetectorRuleKind, string[]> {
    return {
      path: splitLines(pathsText),
      'body-contains': splitLines(bodyText),
      'title-contains': splitLines(titleText),
      'header-key': splitLines(headersText).map((h) => h.toLowerCase()),
      'body-pattern': splitLines(bodyPatternsText),
      'title-pattern': splitLines(titlePatternsText),
      'header-pattern': splitLines(headerPatternsText),
      'cert-name': splitLines(certNamesText),
      'cert-pattern': splitLines(certPatternsText),
    };
  }

  /**
   * The server's checks, in its words (detectorRefusal, one wording for each rule): '' when it would be saved. A
   * saved detector of yours that is Off may have nothing to match (one that only had site icons, no longer used),
   * so it can still be renamed or kept off; turning it On needs a rule.
   */
  function validate(): string {
    return detectorRefusal({ name, urlPath, enabled, ports: parsePorts(portsText), rules: rulesNow() }, mode === 'edit-user');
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
      // The page's own icon (a seed's), kept as one of your icons first: the detector holds the answer's pointer. A
      // failure is said here and the dialog stays open (choose another icon, or No icon), as the tile dialog does.
      if (foundOffered) {
        try {
          const kept = await addFoundIcon(found, name.trim());
          icon = kept.entry.ref;
          iconEntry = kept.entry;
          found = '';
        } catch (e) {
          saveError = `Not saved: ${e instanceof Error && e.message ? errorReasonShort(e) : "the page's icon couldn't be added to your icons"}. Choose another icon, or No icon, and save again.`;
          return;
        }
      }
      const input: DetectorSave = {
        name: name.trim(),
        description: description.trim(),
        icon: (icon ?? '').trim(),
        category,
        urlPath,
        confidence,
        enabled,
        ports: parsePorts(portsText),
        rules: rulesNow(),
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
  title={heading.title}
  titleName={heading.titleName}
  titleIcon="mdi:radar"
  onClose={onCancel}
  onBeforeClose={handleBeforeClose}
  size="large"
>
  <div class="form">
    {#if builtInNote}
      <p class="hint" data-testid="detector-built-in-note">{builtInNote}</p>
    {/if}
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
      <!-- THE icon field: Edit icon opens the one icon editor (a detector holds one icon pointer, no background colour). -->
      <TileIconField bind:pointer={icon} bind:entry={iconEntry} pointerFor="this detector" bind:open={showIconEditor}
        emptyIsNoIcon background={false} ownerName={name} found={foundOffered ? found : undefined} />
      {#if seed?.foundNote && !(icon ?? '').trim()}
        <p class="hint" data-testid="found-icon-not-offered">{seed.foundNote}</p>
      {/if}
    </div>

    <div class="row row-split">
      <div>
        <label for="d-ports">Ports <span class="req">*</span></label>
        <input id="d-ports" type="text" bind:value={portsText} placeholder="80, 443, 8080" />
        <p class="hint">Separate them with commas or spaces, for example 80, 443. Each a number from 1 to 65535, listed only once.</p>
        {#if detector?.anyPort}
          <!-- Task 110: the built-in's any-port rule isn't a field here; a customised copy keeps it. -->
          <p class="hint" data-testid="any-port-hint">HOPS also recognises this app on any other port, by a mark only its own page has. Your copy keeps that.</p>
        {/if}
      </div>
      <div>
        <label for="d-urlpath">Page to open</label>
        <input id="d-urlpath" type="text" bind:value={urlPath} placeholder="/" />
        <p class="hint">The page the tile opens. It starts with /. Leave it empty for the main page.</p>
      </div>
    </div>

    <div class="row">
      <label for="d-paths">Extra pages to check (one per line)</label>
      <textarea id="d-paths" bind:value={pathsText} rows="3" placeholder="/login&#10;/api/status"></textarea>
      <p class="hint">Pages to check when the main page doesn't match. Each starts with / and can't contain "..". Optional.</p>
    </div>

    <fieldset class="signatures">
      <legend>Things to match <span class="req">*</span> <span class="hint inline">— at least 1 across these</span></legend>

      <div class="row">
        <label for="d-body">Page text contains (one per line)</label>
        <textarea id="d-body" bind:value={bodyText} rows="3" placeholder="MyApp&#10;myapp-version"></textarea>
        <p class="hint">Exact text (capitals matter) found in the page. At least {countWords(MIN_PATTERN_LEN, 'character')} each.</p>
      </div>

      <div class="row">
        <label for="d-title">Title contains (one per line)</label>
        <textarea id="d-title" bind:value={titleText} rows="2" placeholder="MyApp"></textarea>
        <p class="hint">Text in the page's title (capitals ignored). At least {countWords(MIN_TITLE_TEXT_LEN, 'character')} each.</p>
      </div>

      <div class="row">
        <label for="d-headers">Response headers present (one per line)</label>
        <textarea id="d-headers" bind:value={headersText} rows="2" placeholder="e.g. x-served-by"></textarea>
        <p class="hint">Any of these response headers being present counts as a match.</p>
      </div>

      <div class="row">
        <label for="d-body-pat">Page text patterns (one per line)</label>
        <textarea id="d-body-pat" bind:value={bodyPatternsText} rows="2" placeholder="pi-?hole.*admin"></textarea>
        <p class="hint">Patterns (regular expressions, a text-matching language) matched against the page's text, capitals ignored. {limits} A pattern that matches every page, such as <code>.*</code>, is refused.</p>
      </div>

      <div class="row">
        <label for="d-title-pat">Title patterns (one per line)</label>
        <textarea id="d-title-pat" bind:value={titlePatternsText} rows="2" placeholder="^my ?app"></textarea>
        <p class="hint">Patterns matched against the page's title, capitals ignored. {limits}</p>
      </div>

      <div class="row">
        <label for="d-header-pat">Header patterns (one per line)</label>
        <textarea id="d-header-pat" bind:value={headerPatternsText} rows="2" placeholder="server: ^FTL"></textarea>
        <p class="hint">Each line is a header's name, a colon, then a pattern for its value, such as <code>server: nginx</code>. Each pattern has at least {countWords(MIN_PATTERN_LEN, 'character')} and at most {formatCount(MAX_PATTERN_LEN)}, up to {countWords(MAX_PER_LIST, 'line')}. To match a header being there at all, use "Response headers present".</p>
      </div>

      <div class="row">
        <label for="d-cert-names">Certificate names (one per line)</label>
        <textarea id="d-cert-names" bind:value={certNamesText} rows="2" placeholder="pve-ssl"></textarea>
        <p class="hint">Text found in the names in the site's HTTPS certificate (capitals ignored). {limits} A certificate match on its own gives medium confidence.</p>
      </div>

      <div class="row">
        <label for="d-cert-pat">Certificate patterns (one per line)</label>
        <textarea id="d-cert-pat" bind:value={certPatternsText} rows="2" placeholder="^pihole\."></textarea>
        <p class="hint">Patterns matched against the names in the site's HTTPS certificate, capitals ignored. {limits}</p>
      </div>

    </fieldset>

    <div class="row row-split">
      <div class="fits-choice">
        <label for="d-conf">Confidence</label>
        <select id="d-conf" bind:value={confidence}>
          <option value="high">High — ticked for you in the scan results</option>
          <option value="medium">Medium — not ticked</option>
        </select>
      </div>
      <div class="enabled-row">
        <label class="check">
          <input type="checkbox" bind:checked={enabled} />
          <span>{enabled ? 'On' : 'Off'}</span>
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
  .row-split > div { flex: 1; display: flex; flex-direction: column; gap: 0.3rem; }
  /* A drop-down's chosen words are never cut short: beside another field, its column is at least as wide
     as its longest choice (at 720 px the even split was too narrow); the other column takes what's left. */
  .row-split > .fits-choice { min-width: max-content; }
  @media (max-width: 480px) { .row-split { flex-direction: column; } .row-split > .fits-choice { min-width: 0; } }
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
</style>
