<script lang="ts">
  import Button from '$lib/components/shared/Button.svelte';
  import { onMount } from 'svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Icon from '@iconify/svelte';
  import FingerprintModal from '$lib/components/FingerprintModal.svelte';
  import { fingerprintSeedFromResult, resolveKnownCached, invalidateKnown, onKnownInvalidated, knownLink, LOOKUP_FAILED, type KnownResolution } from '$lib/settings/addIconSeed';
  import { toast } from '$lib/stores/toast';
  import type { DiscoveryResult, Fingerprint } from '$lib/utils/api';
  import { SITE_ICON_UNREAD } from '$lib/settings/siteIcon';

  let { result }: { result: DiscoveryResult } = $props();

  // svelte-ignore state_referenced_locally
  const seed = fingerprintSeedFromResult(result);
  // The site icon couldn't be read (the scan stores favicon_failed), so
  // it can't be recognised: said on the row, never a silent gap.
  // svelte-ignore state_referenced_locally
  const unread = !seed && (result.rawFingerprint as Record<string, unknown> | undefined)?.favicon_failed === true;
  let known = $state<KnownResolution | null>(null);
  let failed = $state(false);
  let open = $state(false);

  async function check() {
    if (!seed) return;
    failed = false;
    try {
      known = await resolveKnownCached(seed.hash);
    } catch {
      // Never assume unknown: a failed check is shown, with a retry.
      known = null;
      failed = true;
    }
  }

  onMount(() => {
    check();
    return onKnownInvalidated(check);
  });

  function saved(f: Fingerprint) {
    open = false;
    toast.success(`Saved "${f.name}"`);
  }
</script>

{#if seed}
  {#if failed}
    <span class="fail" role="alert">
      {LOOKUP_FAILED}
      <ActionButton action="retry" small onclick={() => invalidateKnown(seed.hash)} />
    </span>
  {:else if known?.known}
    <a class="known" href={knownLink(seed.hash, known.source)}>
      <Icon icon="mdi:check-circle-outline" width="16" />
      <span>Known as {known.name}</span>
    </a>
  {:else if known}
    <Button variant="secondary" size="small" class="add-icon-btn" onclick={() => (open = true)} title="Teach Discovery this site's icon: future scans will name the service">
      <Icon icon="mdi:image-plus-outline" width="16" />
      <span class="action-text">Recognise this icon…</span>
    </Button>
  {/if}
  {#if open}
    <FingerprintModal
      open={open}
      seed={{ hash: seed.hash, name: seed.name, category: seed.category, icon: '' }}
      faviconDataUrl={seed.faviconDataUrl}
      hint={seed.hint}
      title="Recognise this icon"
      intro="Future scans will name this service from its site icon."
      onSaved={saved}
      onClose={() => (open = false)}
    />
  {/if}
{:else if unread}
  <span class="unread">{SITE_ICON_UNREAD}</span>
{/if}

<style>
  .known { display: inline-flex; align-items: center; gap: 0.3rem; font-size: var(--font-small); }
  :global(.add-icon-btn) { white-space: nowrap; }
  .fail { font-size: var(--font-small); color: var(--color-error-text); }
  .unread { font-size: var(--font-small); color: var(--color-warning-text); }
</style>
