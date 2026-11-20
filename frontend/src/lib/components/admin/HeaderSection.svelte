<script lang="ts">
  /**
   * The dashboard header's form (the dashboard dialog's Header section).
   * The parent reads the result with `value()` on Save.
   */
  import Icon from '@iconify/svelte';
  import type { HeaderConfig } from '$lib/types';

  interface Props {
    header?: HeaderConfig;
  }

  let { header }: Props = $props();

  // Form state initialized from props (intentionally captures initial values)
  // svelte-ignore state_referenced_locally
  let showLeft = $state(header?.showLeft !== false);
  // svelte-ignore state_referenced_locally
  let showCenter = $state(header?.showCenter !== false);
  // svelte-ignore state_referenced_locally
  let leftText = $state(header?.leftText || '');
  // svelte-ignore state_referenced_locally
  let centerTitle = $state(header?.centerTitle || '');
  // svelte-ignore state_referenced_locally
  const initial = { showLeft, showCenter, leftText, centerTitle };

  /** The header the form describes; the stored one, untouched, when nothing was changed. */
  export function value(): HeaderConfig | undefined {
    if (
      showLeft === initial.showLeft && showCenter === initial.showCenter &&
      leftText === initial.leftText && centerTitle === initial.centerTitle
    ) {
      return header;
    }
    return {
      showLeft,
      showCenter,
      leftText: leftText.trim() || undefined,
      centerTitle: centerTitle.trim() || undefined
    };
  }
</script>

<div class="section">
  <h3>Left section</h3>
  <div class="form-group checkbox-group">
    <label>
      <input type="checkbox" bind:checked={showLeft} />
      Show left section
    </label>
    <small>Without the HOPS logo (section hidden or custom text), the connection dot only appears if HOPS can't reach its server.</small>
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
    <label>
      <input type="checkbox" bind:checked={showCenter} />
      Show centre title
    </label>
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
    <p>Search, text size, theme, Edit, Help, About and Settings (gear). On a phone: Search and the ☰ menu (text size, theme, Help and About). Edit and Settings show only to a signed-in admin, unless Settings › Global settings › Look & motion › Show the edit and Settings buttons to visitors is on.</p>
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

  .checkbox-group label {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    cursor: pointer;
  }

  .checkbox-group input[type="checkbox"] {
    cursor: pointer;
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
