<script lang="ts">
  import TickOnOff from '#lib/components/shared/TickOnOff.svelte';
  /**
   * The dashboard header's form (the dashboard dialog's Header section).
   * The parent reads the result with `value()` on Save.
   */
  import Icon from '@iconify/svelte';
  import { globalSettingsPath, SETTING_LABELS } from '#lib/settings/globalGroups.ts';
  import type { Header } from '#lib/generated/wire.ts';

  interface Props {
    header?: Header;
  }

  let { header }: Props = $props();

  // Form state initialized from props (intentionally captures initial values)
  // svelte-ignore state_referenced_locally
  let showLeft = $state(header?.left !== 'none');
  // svelte-ignore state_referenced_locally
  let showCenter = $state(header?.title !== 'none');
  // svelte-ignore state_referenced_locally
  let leftText = $state(header?.leftText || '');
  // svelte-ignore state_referenced_locally
  let centerTitle = $state(header?.titleText || '');
  // svelte-ignore state_referenced_locally
  const initial = { showLeft, showCenter, leftText, centerTitle };

  /**
   * The header the form describes, as the server holds it (absent = the HOPS logo and the dashboard's name);
   * the stored one, untouched, when nothing was changed. A text whose section is switched off is sent as
   * typed: the save leaves it out and says so.
   */
  export function value(): Header | undefined {
    if (
      showLeft === initial.showLeft && showCenter === initial.showCenter &&
      leftText === initial.leftText && centerTitle === initial.centerTitle
    ) {
      return header;
    }
    const out: Header = {};
    const left = leftText.trim();
    const title = centerTitle.trim();
    if (!showLeft) out.left = 'none';
    else if (left) out.left = 'own';
    if (left) out.leftText = left;
    if (!showCenter) out.title = 'none';
    else if (title) out.title = 'own';
    if (title) out.titleText = title;
    return Object.keys(out).length ? out : undefined;
  }
</script>

<div class="section">
  <h3>Left section</h3>
  <div class="form-group checkbox-group">
    <TickOnOff id="header-show-left" label="Show left section" bind:checked={showLeft} />
    <small>Without the HOPS logo (section hidden or custom text), the connection dot only appears if your browser can't reach HOPS, or HOPS is slow to answer or having problems.</small>
  </div>
  {#if showLeft}
    <div class="form-group">
      <label for="leftText">Custom text (optional)</label>
      <input
        id="leftText"
        type="text"
        bind:value={leftText}
        placeholder="Leave empty for the HOPS logo"
      />
      <small>If empty, shows the HOPS logo, name and version</small>
    </div>
  {/if}
</div>

<div class="section">
  <h3>Centre section</h3>
  <div class="form-group checkbox-group">
    <TickOnOff id="header-show-centre" label="Show centre title" bind:checked={showCenter} />
  </div>
  {#if showCenter}
    <div class="form-group">
      <label for="centerTitle">Custom title (optional)</label>
      <input
        id="centerTitle"
        type="text"
        bind:value={centerTitle}
        placeholder="Leave empty for dashboard name"
      />
      <small>If empty, shows the current dashboard name</small>
    </div>
  {/if}
</div>

<div class="info-box">
  <Icon icon="mdi:information-outline" width="20" />
  <div>
    <strong>Right section (fixed)</strong>
    <p>Search, text size, theme, Help and About for everyone. A signed-in admin also has Edit, Settings (gear) and Sign out. Visitors see Edit and Settings too when {globalSettingsPath('look-motion')} › {SETTING_LABELS['display.signed_out_buttons']} is on, and an installed HOPS app always shows Settings. When the bar runs out of room, Help and About move into a ☰ menu. On a phone: Search and the ☰ menu (text size, theme, Help and About). There is no Edit, Settings or Sign out on a phone.</p>
  </div>
</div>

<style>
  .section {
    margin-bottom: 2rem;
    padding-bottom: 1.5rem;
    border-bottom: 1px solid var(--border);
  }

  .section:last-of-type {
    border-bottom: none;
  }

  .section h3 {
    margin: 0 0 1rem 0;
    font-size: 1.125rem;
    color: var(--text-primary);
  }

  .form-group {
    margin-bottom: 1rem;
  }

  .form-group:last-child {
    margin-bottom: 0;
  }

  label {
    display: block;
    margin-bottom: 0.5rem;
  }

  input[type="text"] {
    width: 100%;
  }

  small {
    display: block;
    margin-top: 0.25rem;
  }

  /* The note is app.css .info-box; its title sits on a line of its own. */
  .info-box strong {
    display: block;
    margin-bottom: 0.25rem;
  }
</style>
