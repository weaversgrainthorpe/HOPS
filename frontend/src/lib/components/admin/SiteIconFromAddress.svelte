<script lang="ts">
  /**
   * Get icon (Task 89): type a site's address and the HOPS server reads that site's icon, as a scan
   * does (POST /api/discovery/site-icon). Used by Add fingerprint and a detector's Add site icon. The
   * row is the "From address" form's (IconFromAddress): the address, a secondary button, the problem
   * under it in the field-error look, then the hint.
   */
  import Button from '$lib/components/shared/Button.svelte';
  import { getSiteIcon, type SiteIconAnswer } from '$lib/utils/api';
  import { errorReason } from '$lib/utils/errors';
  import { siteIconProblemText } from '$lib/settings/siteIcon';

  interface Props {
    /** A site icon was read: its picture (when it has one), its internal key, and who already recognises it. */
    onFound: (icon: SiteIconAnswer & { hash: number }) => void;
    /** Typing a new address, or getting its icon again, forgets the icon read before. */
    onChange?: () => void;
    /** The input's id (a dialog can hold two). */
    id?: string;
  }

  let { onFound, onChange, id = 'site-icon-address' }: Props = $props();

  let address = $state('');
  let busy = $state(false);
  let error = $state('');

  async function get() {
    const a = address.trim();
    error = '';
    onChange?.();
    if (!/^https?:\/\/\S+$/i.test(a)) {
      error = 'Enter the site\'s whole address, starting with http:// or https:// (for example http://192.168.1.20:3000).';
      return;
    }
    busy = true;
    try {
      const r = await getSiteIcon(a);
      const problem = siteIconProblemText(r);
      if (problem) error = problem;
      else onFound(r as SiteIconAnswer & { hash: number });
    } catch (e) {
      error = `Couldn't get the site's icon: ${errorReason(e)}`;
    } finally {
      busy = false;
    }
  }
</script>

<div class="site-icon-from-address" data-testid="site-icon-from-address">
  <form class="row" novalidate onsubmit={(e) => { e.preventDefault(); e.stopPropagation(); void get(); }}>
    <label class="field grow" for={id}>
      <span>Site address</span>
      <input
        {id}
        type="url"
        bind:value={address}
        oninput={() => { error = ''; onChange?.(); }}
        placeholder="e.g. http://192.168.1.20:3000"
        autocomplete="off"
        spellcheck="false"
        aria-invalid={error ? 'true' : undefined}
        aria-describedby={error ? `${id}-error` : `${id}-hint`}
      />
    </label>
    <Button type="submit" variant="secondary" loading={busy} disabled={busy || !address.trim()}>Get icon</Button>
  </form>
  {#if error}<p class="field-error" id="{id}-error" role="alert">{error}</p>{/if}
  <small class="hint" id="{id}-hint">The address you open the site at. HOPS reads the icon of the site's main page, as a scan does.</small>
</div>

<style>
  .site-icon-from-address { display: flex; flex-direction: column; gap: 0.6rem; }
  .row { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 0.6rem; }
  /* The "From address" row's look (IconFromAddress). */
  .field { display: flex; flex-direction: column; gap: 0.25rem; }
  .field.grow { flex: 1 1 14rem; }
  .field input { min-width: 0; }
</style>
