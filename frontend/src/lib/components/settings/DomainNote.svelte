<script lang="ts">
  import { onMount } from 'svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { listSettings } from '$lib/utils/api';
  import { errorReason } from '$lib/utils/errors';
  import { globalSettingsPath } from '$lib/settings/globalGroups';
  import { DOMAIN_KEY, domainSettingLine } from '$lib/settings/domainLinks';

  // Settings › Discovery's line about Your domain (Task 138): what is set and where it is changed. The setting
  // itself lives only in Settings › Global settings › Discovery, with the other scan settings (one way to do it).

  let value = $state<string | null>(null);
  let loadError = $state('');

  async function load() {
    loadError = '';
    try {
      const { settings } = await listSettings();
      const d = settings.find((s) => s.key === DOMAIN_KEY);
      if (!d) {
        loadError = "this HOPS doesn't have the Your domain setting. Reload the page; if it stays, restart HOPS.";
        return;
      }
      value = d.value;
    } catch (e) {
      loadError = errorReason(e);
    }
  }
  onMount(load);
</script>

{#if loadError}
  <LoadError what="whether Your domain is set" error={loadError} onretry={load} />
{:else if value !== null}
  <p class="domain-line" data-testid="domain-line">
    {domainSettingLine(value)} <a href="/settings/global#discovery">{globalSettingsPath('discovery')}</a>.
  </p>
{/if}

<style>
  .domain-line {
    margin: 0 0 1rem;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
</style>
