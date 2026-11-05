<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from '@iconify/svelte';
  import FingerprintModal from '$lib/components/FingerprintModal.svelte';
  import { fingerprintSeedFromResult, resolveKnownCached, invalidateKnown, onKnownInvalidated, knownLink, LOOKUP_FAILED, type KnownResolution } from '$lib/settings/addIconSeed';
  import { toast } from '$lib/stores/toast';
  import type { DiscoveryResult } from '$lib/utils/api';

  let { result }: { result: DiscoveryResult } = $props();

  // svelte-ignore state_referenced_locally
  const seed = fingerprintSeedFromResult(result);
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

  function saved() {
    open = false;
    toast.success('Fingerprint saved');
  }
</script>

{#if seed}
  {#if failed}
    <span class="fail" role="alert">
      {LOOKUP_FAILED}
      <button type="button" class="linkish" onclick={() => invalidateKnown(seed.hash)}>Try again</button>
    </span>
  {:else if known?.known}
    <a class="known" href={knownLink(seed.hash, known.source)}>
      <Icon icon="mdi:check-circle-outline" width="16" />
      <span>Known as {known.name}</span>
    </a>
  {:else if known}
    <button type="button" class="add" onclick={() => (open = true)} title="Teach Network Discovery this favicon: future scans will name the service">
      <Icon icon="mdi:image-plus-outline" width="16" />
      <span>Recognise this icon…</span>
    </button>
  {/if}
  {#if open}
    <FingerprintModal
      open={open}
      seed={{ hash: seed.hash, name: seed.name, category: seed.category, icon: '' }}
      faviconDataUrl={seed.faviconDataUrl}
      hint={seed.hint}
      title="Recognise this icon"
      intro="Future scans will name this service from its favicon."
      onSaved={saved}
      onClose={() => (open = false)}
    />
  {/if}
{/if}

<style>
  .add, .known { display: inline-flex; align-items: center; gap: 0.3rem; font-size: 0.85rem; }
  .add { background: none; border: 1px solid var(--border); border-radius: 0.4rem; padding: 0.2rem 0.5rem; color: var(--text-primary); cursor: pointer; }
  .known { color: var(--text-secondary); text-decoration: none; }
  .known:hover { text-decoration: underline; }
  .fail { font-size: 0.82rem; color: var(--color-error, #b00); }
  .linkish { background: none; border: none; padding: 0; color: inherit; text-decoration: underline; cursor: pointer; font: inherit; }
</style>
