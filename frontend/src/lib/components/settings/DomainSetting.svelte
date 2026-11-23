<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { afterNavigate } from '$app/navigation';
  import SettingRow from '$lib/components/shared/SettingRow.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { listSettings, type SettingDef } from '$lib/utils/api';
  import { saveGlobalSetting } from '$lib/stores/config';
  import { pageUnsaved, setPageSave } from '$lib/stores/editSession';
  import { toast } from '$lib/stores/toast';
  import { errorReason } from '$lib/utils/errors';
  import { settingLabel } from '$lib/settings/globalGroups';
  import { DOMAIN_KEY, DOMAIN_PLACEHOLDER, normaliseDomain } from '$lib/settings/domainLinks';

  // Settings › Discovery › Your domain (Task 138): one setting, in the one layout of a setting (SettingRow, as
  // Settings › Global settings, which lists it too). The words under it are the server registry's.

  let def = $state<SettingDef | null>(null);
  let draft = $state('');
  let loadError = $state('');
  let error = $state('');
  let saving = $state(false);

  const label = settingLabel(DOMAIN_KEY);
  let dirty = $derived(!!def && draft !== def.value);

  async function load() {
    loadError = '';
    try {
      const { settings } = await listSettings();
      const d = settings.find((s) => s.key === DOMAIN_KEY);
      if (!d) {
        loadError = "this HOPS doesn't have the Your domain setting. Reload the page; if it stays, restart HOPS.";
        return;
      }
      def = d;
      draft = d.value;
    } catch (e) {
      loadError = errorReason(e);
    }
  }
  onMount(load);

  async function save(): Promise<boolean> {
    if (!def) return false;
    error = '';
    const value = normaliseDomain(draft);
    saving = true;
    try {
      await saveGlobalSetting(DOMAIN_KEY, value);
      def = { ...def, value };
      draft = value;
      toast.success(value ? `Saved "${label}"` : `Saved "${label}": empty, so scans use addresses only`);
      return true;
    } catch (e) {
      error = errorReason(e);
      toast.error(`Not saved "${label}": ${error}`);
      return false;
    } finally {
      saving = false;
    }
  }

  // An unsaved edit joins the leave guard, as on Settings › Global settings.
  $effect(() => {
    pageUnsaved.set(dirty);
  });
  const disposePageSave = setPageSave(async () => (dirty ? save() : true));
  onDestroy(() => {
    pageUnsaved.set(false);
    disposePageSave();
  });
  afterNavigate(() => pageUnsaved.set(dirty));
</script>

{#if loadError}
  <LoadError what="the Your domain setting" error={loadError} onretry={load} />
{:else if def}
  <div class="setting-rows domain-setting" data-testid="domain-setting">
    <SettingRow {dirty} setting={DOMAIN_KEY} descId="domain-setting-desc">
      {#snippet name()}<label for="setting-discovery-domain">{label}</label>{/snippet}
      {#snippet desc()}{def?.description}{/snippet}
      {#snippet meta()}<span>Default <code>none</code> · leave it empty to turn this off</span>{/snippet}
      {#snippet control()}
        <input
          id="setting-discovery-domain"
          class="text-setting"
          type="text"
          autocomplete="off"
          spellcheck="false"
          placeholder={DOMAIN_PLACEHOLDER}
          aria-describedby="domain-setting-desc"
          bind:value={draft}
          onkeydown={(e) => {
            if (e.key === 'Enter' && dirty) void save();
          }}
        />
        {#if error}<p class="field-error" role="alert">{error}</p>{/if}
      {/snippet}
      {#snippet actions()}
        {#if draft !== ''}
          <ActionButton action="reset" small onclick={() => (draft = '')} />
        {/if}
        <ActionButton action="discard" small onclick={() => { draft = def?.value ?? ''; error = ''; }} disabled={!dirty} />
        <ActionButton action="save" small onclick={save} disabled={!dirty} busy={saving} />
      {/snippet}
    </SettingRow>
  </div>
{/if}

<style>
  .domain-setting { margin: 0 0 1.5rem; }
  .text-setting {
    width: 100%;
    min-width: 0;
    font-family: var(--font-mono);
  }
</style>
