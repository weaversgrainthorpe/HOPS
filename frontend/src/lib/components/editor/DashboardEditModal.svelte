<script lang="ts">
  import { errorReasonInline, notSaved } from '#lib/utils/errors.ts';
  /**
   * The one dashboard dialog: Name (name and address), Header, Background and Settings, with one
   * Save and one Cancel. It opens from edit mode (the toolbar's Dashboard button) and from Settings ›
   * Dashboards (the row's Edit dashboard button).
   *
   * Edit mode (`saveTo` 'draft'): Save puts everything (name, address, header, background, New item
   * size, Admin only and the dashboard's own settings, its status-check gate included) into the draft as ONE
   * undo step, so the toolbar's Save, Undo and Discard cover them; nothing is sent until that Save.
   * Refused, with the reason, if the editor moved to a newer version of the dashboard while the
   * dialog was open (its values would put the older ones back).
   *
   * Settings › Dashboards (`saveTo` 'server', no edit session): Save saves straight away, everything
   * (the settings included) in one revision-checked save. Refused, with the reason and
   * nothing saved, while the dashboard has an open edit session or an unsaved (parked) draft.
   *
   * Cancel (or Escape) discards everything.
   */
  import ManageLink from '#lib/components/shared/ManageLink.svelte';
  import Icon from '@iconify/svelte';
  import { tick } from 'svelte';
  import { get } from 'svelte/store';
  import type { Background } from '#lib/types/index.ts';
  import type { Header } from '#lib/generated/wire.ts';
  import type { ItemSize } from '#lib/types/layout.ts';
  import { sizeOf } from '#lib/layout/geometry.ts';
  import SizeSlider from '#lib/components/shared/SizeSlider.svelte';
  import Modal from '../shared/Modal.svelte';
  import ActionButton from '../shared/ActionButton.svelte';
  import HeaderSection from '../admin/HeaderSection.svelte';
  import BackgroundSection from '../admin/BackgroundSection.svelte';
  import DashboardSettingsSection from '../admin/DashboardSettingsSection.svelte';
  import SettingRow from '../shared/SettingRow.svelte';
  import { setLook } from '#lib/editor/editorActions.ts';
  import { reducedMotion } from '#lib/stores/backgroundAnimation.ts';
  import { layoutDoc, findLayoutDashboard, saveDashboardDetails } from '#lib/stores/config.ts';
  import { session, beingEditedRefusal, addPictureEntry } from '#lib/stores/editSession.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { ConflictError } from '#lib/utils/api.ts';
  import { dashboardNameProblem, dashboardPathProblem } from '#lib/utils/dashboardPath.ts';
  import { editTitle } from '#lib/utils/editTitle.ts';
  import { firstField } from '#lib/utils/focusTrap.ts';

  type SectionId = 'name' | 'header' | 'background' | 'settings';

  interface Props {
    dashboardId: string;
    /** Where Save goes: the edit session's draft (edit mode) or straight to the server (Settings › Dashboards). */
    saveTo?: 'draft' | 'server';
    /** The draft's name and address, as the dialog opens (default: the draft's, or the stored dashboard's). */
    name?: string;
    path?: string;
    /** The draft's header and background, as the dialog opens (saveTo 'server': the stored dashboard's). */
    header?: Header;
    background?: Background;
    /** The draft's New item size, as the dialog opens (saveTo 'server': the stored dashboard's). */
    newItemSize?: ItemSize;
    onClose: () => void;
    /** The section shown on open (default Name). */
    initialSection?: SectionId;
    /** A setting (DashboardSettingsSection key) to bring into view and mark once the settings load. */
    focusSetting?: string;
    /** Opened from a background picker: shown above it, below confirm dialogs. */
    raised?: boolean;
  }

  let {
    dashboardId, saveTo = 'draft', name, path, header, background, newItemSize = 'medium', onClose,
    initialSection = 'name', focusSetting, raised = false
  }: Props = $props();

  // What the dialog starts from. From Settings › Dashboards: the stored dashboard, as the store holds it.
  // svelte-ignore state_referenced_locally
  const direct = saveTo === 'server';
  // svelte-ignore state_referenced_locally
  const start = direct ? findLayoutDashboard(dashboardId, get(layoutDoc)) : (get(session)?.draft ?? undefined);
  // svelte-ignore state_referenced_locally
  const startName = name ?? start?.name ?? '';
  // The title names the dashboard as the dialog opened (Task 124).
  const heading = editTitle('dashboard', startName);
  /**
   * From Settings › Dashboards: the revision the dialog's values were read at. A Save after the
   * dashboard changed elsewhere is refused before anything is written (it would put the old values
   * back over that change).
   */
  const startRevision = start?.revision;
  const storedRevisionNow = () => findLayoutDashboard(dashboardId, get(layoutDoc))?.revision;
  /** Edit mode: the revision the draft was based on when the dialog opened (see handleSave). */
  // svelte-ignore state_referenced_locally
  const startBase = direct ? undefined : get(session)?.baseRevision;
  /** The same words as a 409 from the server. */
  const CHANGED_ELSEWHERE = 'this dashboard was changed somewhere else. Close this dialog and open it again to see the latest version';
  // svelte-ignore state_referenced_locally
  const startPath = path ?? start?.path ?? '';
  // svelte-ignore state_referenced_locally
  const startHeader = direct ? (start?.header as Header | undefined) : header;
  // svelte-ignore state_referenced_locally
  const startBackground = direct ? start?.background : background;

  const SECTIONS: { id: SectionId; label: string }[] = [
    { id: 'name', label: 'Name' },
    { id: 'header', label: 'Header' },
    { id: 'background', label: 'Background' },
    { id: 'settings', label: 'Settings' }
  ];
  // svelte-ignore state_referenced_locally
  let active = $state<SectionId>(initialSection);
  // The background picker (and its gallery request) is made on first view, then kept.
  let backgroundShown = $state(false);
  /** The Background tab's picture list is shown (BackgroundSection says): the categories line goes with it. */
  let backgroundListShown = $state(false);
  $effect(() => {
    if (active === 'background') backgroundShown = true;
  });

  // The asked-for setting (opened from a folder picker's note): shown and marked once it loads.
  let settingsPanel = $state<HTMLElement>();
  $effect(() => {
    const panel = settingsPanel;
    if (!panel || !focusSetting) return;
    const reveal = () => {
      const row = panel.querySelector(`[id="lbl-${focusSetting}"]`)?.closest('.row');
      if (!row) return false;
      row.scrollIntoView({ block: 'center' });
      // The cursor goes there too: else the dialog's first field takes it a moment later, which scrolls back to the top.
      firstField(row)?.focus({ preventScroll: true });
      row.classList.add('asked-for');
      return true;
    };
    if (reveal()) return;
    const mo = new MutationObserver(() => {
      if (reveal()) mo.disconnect();
    });
    mo.observe(panel, { childList: true, subtree: true });
    return () => mo.disconnect();
  });

  // svelte-ignore state_referenced_locally
  let itemSize = $state<ItemSize>(direct ? sizeOf(start?.newItemSize) : newItemSize);
  // Admin only (the Settings tab): the dashboard's own field, saved with the name and address.
  let adminOnly = $state(start?.adminOnly === true);

  // Name and address. Checked here only when changed, in the server's words. The server checks the
  // address only when it changes, but the name's length on every save: a stored name longer than HOPS
  // allows (one an upgrade kept whole) has the server refuse a save of anything else. From Settings ›
  // Dashboards (saveTo 'server') this dialog's Save says it comes from here, so that refusal names the
  // dashboard and points at this dialog's Dashboard name, under Name; in edit mode (saveTo 'draft') the
  // refusal comes at the editing toolbar's Save, and says where in edit mode the name is changed. So this
  // dialog adds no check of an unchanged name.
  let nameValue = $state(startName);
  let pathValue = $state(startPath);
  // The name is kept without spaces at its ends (as a new dashboard's is).
  const nameProblem = $derived(nameValue.trim() !== startName ? dashboardNameProblem(nameValue.trim()) : '');
  const pathProblem = $derived(
    pathValue !== startPath ? dashboardPathProblem(pathValue, dashboardId, $layoutDoc?.dashboards ?? []) : ''
  );

  let headerSection = $state<HeaderSection>();
  let backgroundSection = $state<BackgroundSection>();
  let settingsSection = $state<DashboardSettingsSection>();
  let settingsInvalid = $state(false);
  let settingsLoadFailed = $state(false);
  let saving = $state(false);
  /** A change the Background section's picture list started is on its way (an upload, From address, a delete). */
  let backgroundWorking = $state(false);
  /** Pictures are uploading for its background: Save waits, so it is never saved without them (as Edit icon's). */
  let uploadsPending = $state(false);
  /** A refused Save (a name, address or background that can't be kept, an open draft, the draft or the server refusing). */
  let problem = $state('');

  async function show(id: SectionId) {
    active = id;
    await tick();
  }

  /** From Settings › Dashboards: why this dashboard can't be saved here now (its draft is open), or ''. */
  function openDraftProblem(): string {
    return beingEditedRefusal(dashboardId, startName, 'Not saved', 'save the dashboard');
  }

  async function handleSave() {
    if (saving || backgroundWorking || uploadsPending || !headerSection || !settingsSection) return;
    problem = '';
    // Everything is checked before anything is written.
    if (nameProblem || pathProblem) {
      problem = `Not saved: ${nameProblem || pathProblem}`;
      await show('name');
      return;
    }
    if (direct) {
      const why = openDraftProblem();
      if (why) {
        problem = why;
        return;
      }
      if (storedRevisionNow() !== startRevision) {
        problem = `Not saved: ${CHANGED_ELSEWHERE}.`;
        return;
      }
    } else if (get(session)?.baseRevision !== startBase) {
      // The editor followed a change made elsewhere while this dialog was open: its values are older.
      problem = `Not applied: ${CHANGED_ELSEWHERE}.`;
      return;
    }
    const bg = backgroundSection ? backgroundSection.build() : ({ ok: true, value: startBackground } as const);
    if (!bg.ok) {
      problem = bg.problem;
      await show('background');
      backgroundSection?.build(); // asked again now it shows: a colour code box takes the cursor only on screen
      return;
    }
    const nextHeader = headerSection.value();
    const details = { name: nameValue.trim(), path: pathValue, adminOnly };
    if (!direct) {
      // Everything goes into the draft as one undo step; nothing is sent until the toolbar's Save.
      const settings = settingsSection.changes();
      if (settings === null) {
        await show('settings'); // the row says why
        return;
      }
      // The pictures picked for its background go into the draft with it (never at the pick: Cancel changes nothing).
      if ('entries' in bg) for (const e of bg.entries) addPictureEntry('backgrounds', e);
      if (!setLook(nextHeader, bg.value, itemSize, { ...details, settings })) {
        // apply() has already said why (a toast); say it here too, where the user is looking.
        problem = "The changes couldn't be made (see the message above).";
        return;
      }
      onClose();
      return;
    }
    // From Settings › Dashboards: everything, the settings included, in ONE revision-checked save.
    const settings = settingsSection.changes();
    if (settings === null) {
      await show('settings'); // the row says why
      return;
    }
    saving = true;
    try {
      let sent: boolean;
      try {
        sent = await saveDashboardDetails(dashboardId, { header: nextHeader, background: bg.value, newItemSize: itemSize, ...details, settings });
      } catch (e) {
        // The store has toasted it too; here it stays in view, and the dialog keeps the changes.
        problem = notSaved(`${e instanceof ConflictError ? CHANGED_ELSEWHERE : errorReasonInline(e)}.`);
        return;
      }
      if (!sent) toast.info('Nothing to save: no changes were made.');
      onClose();
    } finally {
      saving = false;
    }
  }

  /**
   * Keyboard save, as in the other edit dialogs: Enter in a name, address or header text field,
   * Ctrl+Enter anywhere (as the background picker).
   */
  function onBodyKey(e: KeyboardEvent) {
    if (e.key !== 'Enter' || e.defaultPrevented || e.isComposing || e.altKey || e.shiftKey) return;
    const t = e.target as HTMLElement | null;
    const textField = t instanceof HTMLInputElement && t.type === 'text' && !!t.closest('#dash-edit-panel-header, #dash-edit-panel-name');
    if (!e.ctrlKey && !e.metaKey && !textField) return;
    e.preventDefault();
    void handleSave();
  }

  function onTabKey(e: KeyboardEvent, i: number) {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    const next = SECTIONS[(i + (e.key === 'ArrowRight' ? 1 : SECTIONS.length - 1)) % SECTIONS.length];
    void show(next.id).then(() => document.getElementById(`dash-edit-tab-${next.id}`)?.focus());
  }
</script>

<!-- While settings are saving it can't be closed (Cancel, X, backdrop, Escape): a Cancel that
     didn't discard would be a lie, since the save then goes on to apply the draft. Nor while its Background
     section uploads, adds or deletes a picture. -->
<Modal
  id="dashboard-edit"
  title={heading.title}
  titleName={heading.titleName}
  titleIcon="mdi:view-dashboard-edit-outline"
  {onClose}
  onBeforeClose={() => !saving && !backgroundWorking}
  size="xlarge"
  zIndex={raised ? 'calc(var(--z-modal-overlay) + 50)' : undefined}
>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="body" onkeydown={onBodyKey}>
  <div class="tabs" role="tablist" aria-label="Dashboard sections">
    {#each SECTIONS as s, i (s.id)}
      <button
        type="button"
        role="tab"
        id="dash-edit-tab-{s.id}"
        aria-selected={active === s.id}
        aria-controls="dash-edit-panel-{s.id}"
        aria-describedby={s.id === 'settings' && settingsLoadFailed
          ? 'dash-edit-settings-failed'
          : s.id === 'name' && (nameProblem || pathProblem) ? 'dash-edit-name-failed' : undefined}
        tabindex={active === s.id ? 0 : -1}
        class:active={active === s.id}
        onclick={() => show(s.id)}
        onkeydown={(e) => onTabKey(e, i)}
      >
        {s.label}
        {#if (s.id === 'settings' && settingsLoadFailed) || (s.id === 'name' && (nameProblem || pathProblem))}
          <Icon icon="mdi:alert-circle-outline" width="16" class="tab-alert" />
        {/if}
      </button>
    {/each}
  </div>
  {#if settingsLoadFailed}
    <span id="dash-edit-settings-failed" class="visually-hidden">Couldn't load this dashboard's settings</span>
  {/if}
  {#if nameProblem || pathProblem}
    <span id="dash-edit-name-failed" class="visually-hidden">The name or address can't be kept as it is</span>
  {/if}

  <div role="tabpanel" id="dash-edit-panel-name" aria-labelledby="dash-edit-tab-name" hidden={active !== 'name'}>
    <div class="field">
      <label for="dash-edit-name">Dashboard name</label>
      <input
        id="dash-edit-name"
        type="text"
        bind:value={nameValue}
        placeholder="Dashboard name"
        aria-invalid={nameProblem ? 'true' : undefined}
        aria-describedby={nameProblem ? 'dash-edit-name-problem' : undefined}
      />
      {#if nameProblem}
        <p class="field-problem" id="dash-edit-name-problem">{nameProblem}</p>
      {/if}
    </div>
    <div class="field">
      <label for="dash-edit-path">Address</label>
      <input
        id="dash-edit-path"
        type="text"
        bind:value={pathValue}
        placeholder="/my-dashboard"
        aria-invalid={pathProblem ? 'true' : undefined}
        aria-describedby="dash-edit-path-help{pathProblem ? ' dash-edit-path-problem' : ''}"
      />
      <small id="dash-edit-path-help">
        Where this dashboard opens, for example /home. Changing it changes the dashboard's link: bookmarks
        and QR codes made with the old address stop working.
      </small>
      {#if pathProblem}
        <p class="field-problem" id="dash-edit-path-problem">{pathProblem}</p>
      {/if}
    </div>
  </div>

  <div role="tabpanel" id="dash-edit-panel-header" aria-labelledby="dash-edit-tab-header" hidden={active !== 'header'}>
    <HeaderSection bind:this={headerSection} header={startHeader} />
  </div>
  <div role="tabpanel" id="dash-edit-panel-background" aria-labelledby="dash-edit-tab-background" hidden={active !== 'background'}>
    <!-- Only while the pictures (and their Category drop-down) are shown (Task 5.A8c, S7: before, it showed
         for every type, Show background off too); the gallery's own line is hidden here, so it isn't said
         twice. Plain text, never a link, so this dialog and its edit stay as they are (Task 123). -->
    {#if backgroundListShown}<ManageLink to="backgrounds" />{/if}
    {#if backgroundShown}
      <BackgroundSection
        bind:this={backgroundSection}
        background={startBackground}
        level="dashboard"
        runtime={{ reducedMotion: $reducedMotion }}
        manageLink={false}
        bind:listShown={backgroundListShown}
        bind:working={backgroundWorking}
        bind:uploadsPending
      />
    {/if}
  </div>
  <div role="tabpanel" id="dash-edit-panel-settings" aria-labelledby="dash-edit-tab-settings" hidden={active !== 'settings'} bind:this={settingsPanel}>
    <!-- Every setting on this tab is one SettingRow, the layout of Settings › Global settings (rulebook "One setting's
         layout"). -->
    <div class="setting-rows dash-setting-rows">
      <SettingRow descId="dash-new-item-size-help" setting="itemSize">
        {#snippet name()}<label for="dash-new-item-size">Size for new tiles and folders</label>{/snippet}
        {#snippet desc()}The size of tiles and folders you add from now on. Tiles and folders you already have keep their size.{/snippet}
        {#snippet control()}
          <SizeSlider id="dash-new-item-size" label="Size for new tiles and folders" labelHidden value={itemSize} describedby="dash-new-item-size-help" onchange={(v) => (itemSize = v)} />
        {/snippet}
      </SettingRow>
      <DashboardSettingsSection
        bind:this={settingsSection}
        overrides={start?.settings}
        bind:invalid={settingsInvalid}
        bind:loadFailed={settingsLoadFailed}
        bind:adminOnly
        {dashboardId}
      />
    </div>
  </div>
  </div>

  {#snippet footer()}
    {#if problem}
      <p class="problem" role="alert">{problem}</p>
    {/if}
    <ActionButton action="cancel" onclick={() => !saving && onClose()} disabled={saving || backgroundWorking} />
    <ActionButton action="save" onclick={handleSave} disabled={settingsInvalid || backgroundWorking} busy={saving || uploadsPending} />
  {/snippet}
</Modal>

<style>
  /* The setting a folder picker's note pointed to. */
  [role='tabpanel'] :global(.row.asked-for) {
    outline: 2px solid var(--accent-solid);
    outline-offset: -2px;
    border-radius: 0.375rem;
  }
  .field { display: flex; flex-direction: column; gap: 0.35rem; margin-bottom: 1rem; }
  .field input { max-width: 32rem;
  }
  .field input[aria-invalid='true'] { border-color: var(--color-error); }
  .field-problem { margin: 0; color: var(--color-error-text); font-size: var(--font-small); }
  /* SettingRow's control column, sized for this tab: its widest control, "Leave edit mode after" ticked (the On tick
     box with the amount and its unit). No row here has buttons, so there is no buttons column (Task 94c). */
  .dash-setting-rows { --setting-control-width: 14.5rem; }
  .tabs {
    display: flex;
    gap: 0.25rem;
    border-bottom: 1px solid var(--border);
    margin: -0.5rem 0 1.25rem;
  }
  .tabs button {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    background: none;
    border: none;
    border-bottom: 2px solid transparent;
    margin-bottom: -1px;
    padding: 0.6rem 1rem;
    color: var(--text-secondary);
    font-size: 1rem;
    font-weight: 500;
    cursor: pointer;
  }
  .tabs button:hover {
    color: var(--text-primary);
  }
  .tabs button.active {
    color: var(--accent-text);
    border-bottom-color: var(--accent-solid);
  }
  .tabs button:focus-visible {
    outline: 2px solid var(--accent-solid);
    outline-offset: -2px;
  }
  .tabs :global(.tab-alert) {
    color: var(--color-error-text);
  }
  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
    white-space: nowrap;
  }
  .problem {
    margin: 0 auto 0 0;
    color: var(--color-error-text);
    font-size: var(--font-small);
  }
</style>
