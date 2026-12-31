<script lang="ts">
  import Button from '#lib/components/shared/Button.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import Icon from '@iconify/svelte';
  import { theme, setTheme, applyThemePreset, previewTheme, restoreTheme, snapshotTheme, storedThemePreset, getEffectiveMode } from '#lib/stores/theme.ts';
  import { themePresets } from '#lib/stores/themeColours.ts';
  import { beforeNavigate } from '$app/navigation';
  import { onDestroy } from 'svelte';
  import { browser } from '$app/env';
  import Modal from '#lib/components/shared/Modal.svelte';
  import { createGridKeyboardHandler } from '#lib/utils/gridKeyboardNav.ts';
  import { recentOn, setRecentOn } from '#lib/utils/recentTiles.ts';
  import { askClearRecent } from '#lib/stores/clearRecent.ts';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();

  type Theme = 'light' | 'dark' | 'auto';

  const modes: { id: Theme; name: string; icon: string; description: string }[] = [
    { id: 'dark', name: 'Dark', icon: 'mdi:weather-night', description: 'Classic dark theme' },
    { id: 'light', name: 'Light', icon: 'mdi:weather-sunny', description: 'Bright light theme' },
    { id: 'auto', name: 'Auto', icon: 'mdi:theme-light-dark', description: 'Follow system preference' }
  ];

  /** The presets' names and words. Their colours are the ones HOPS paints (themeColours.ts), so a strip is always its theme's. */
  const presets = [
    { id: 'default', name: 'Default', description: 'Classic blue theme' },
    { id: 'metallic', name: 'Metallic', description: 'Chrome and silver tones' },
    { id: 'modern', name: 'Modern', description: 'Clean minimal design' },
    { id: 'subtle', name: 'Subtle', description: 'Muted pastel colours' },
    { id: 'cyberpunk', name: 'Cyberpunk', description: 'Neon futuristic vibes' },
    { id: 'sunset', name: 'Sunset', description: 'Warm gradient colours' },
    { id: 'ocean', name: 'Ocean', description: 'Cool water gradients' },
    { id: 'forest', name: 'Forest', description: 'Natural green gradients' }
  ].map((p) => ({ ...p, colours: themePresets[p.id] }));

  let selectedMode = $state($theme);
  let selectedPreset = $state(storedThemePreset());
  /** The light or dark the page shows with the mode chosen: the strips show each preset in it. */
  const shownMode = $derived(getEffectiveMode(selectedMode));

  // Preview as you click (owner, 2026-11-17): each mode or preset clicked is painted on the page at once,
  // the same way Save paints it, but nothing is stored until Save. What the page showed when the dialog
  // opened is taken first, so Cancel, Escape, ×, a click outside and leaving the page put back exactly
  // that, whatever set it.
  const before = browser ? snapshotTheme() : null;
  let saved = false;
  let reverted = false;
  function revert() {
    if (saved || reverted || !before) return;
    reverted = true;
    restoreTheme(before);
  }
  function choose(mode: Theme, preset: string) {
    selectedMode = mode;
    selectedPreset = preset;
    previewTheme(mode, preset);
  }
  function cancel() {
    revert();
    onClose();
  }
  // Leaving the page with the dialog open: put the page back, and close it.
  beforeNavigate(() => {
    if (saved) return;
    revert();
    onClose();
  });
  onDestroy(revert);
  // "Recently used" row (this browser only): applied with the theme, like every choice here.
  let showRecent = $state($recentOn);


  function handleApply() {
    saved = true;
    setTheme(selectedMode);
    setRecentOn(showRecent);

    applyThemePreset(selectedPreset, getEffectiveMode(selectedMode));
    onClose();
  }

  // An arrow key moves the focus with the choice, as the browser's own radio buttons do.
  let modeGroup = $state<HTMLElement>();
  let presetGroup = $state<HTMLElement>();
  const focusChoice = (group: HTMLElement | undefined, index: number) => group?.querySelectorAll<HTMLElement>('[role="radio"]')[index]?.focus();

  // Keyboard navigation for mode grid (1 column layout)
  const handleModeKeydown = createGridKeyboardHandler(
    () => modes.findIndex(m => m.id === selectedMode),
    {
      columns: 1,
      itemCount: modes.length,
      onSelect: (index) => {
        choose(modes[index].id, selectedPreset);
        focusChoice(modeGroup, index);
      }
    }
  );

  // Keyboard navigation for preset grid (2 columns)
  const handlePresetKeydown = createGridKeyboardHandler(
    () => presets.findIndex(p => p.id === selectedPreset),
    {
      columns: 2,
      itemCount: presets.length,
      onSelect: (index) => {
        choose(selectedMode, presets[index].id);
        focusChoice(presetGroup, index);
      }
    }
  );
</script>

<Modal id="theme-settings" title="Theme settings" titleIcon="mdi:palette" onClose={cancel}>
      <section class="section">
        <h3 id="mode-label">Brightness mode</h3>
        <div
          class="mode-grid"
          role="radiogroup"
          aria-labelledby="mode-label"
          bind:this={modeGroup}
          onkeydown={handleModeKeydown}
          tabindex="-1"
        >
          {#each modes as mode, index}
            <button
              class="mode-card"
              class:selected={selectedMode === mode.id}
              onclick={() => choose(mode.id, selectedPreset)}
              role="radio"
              aria-checked={selectedMode === mode.id}
              tabindex={selectedMode === mode.id ? 0 : -1}
            >
              <Icon icon={mode.icon} width="32" />
              <div class="mode-info">
                <div class="mode-name">{mode.name}</div>
                <div class="mode-desc">{mode.description}</div>
              </div>
              {#if selectedMode === mode.id}
                <Icon icon="mdi:check-circle-outline" width="24" class="check-icon" />
              {/if}
            </button>
          {/each}
        </div>
      </section>

      <section class="section">
        <h3 id="preset-label">Theme preset</h3>
        <div
          class="preset-grid"
          role="radiogroup"
          aria-labelledby="preset-label"
          bind:this={presetGroup}
          onkeydown={handlePresetKeydown}
          tabindex="-1"
        >
          {#each presets as preset}
            {@const colours = preset.colours[shownMode]}
            <button
              class="preset-card"
              class:selected={selectedPreset === preset.id}
              class:gradient={preset.colours.gradient}
              onclick={() => choose(selectedMode, preset.id)}
              role="radio"
              aria-checked={selectedPreset === preset.id}
              tabindex={selectedPreset === preset.id ? 0 : -1}
            >
              <div class="preset-preview">
                {#if preset.colours.gradient}
                  <div class="preview-color gradient" style="background: {colours.accent}"></div>
                {:else}
                  <div class="preview-colors">
                    <div class="preview-color" style="background-color: {colours.primary}"></div>
                    <div class="preview-color" style="background-color: {colours.secondary}"></div>
                    <div class="preview-color" style="background-color: {colours.accent}"></div>
                  </div>
                {/if}
              </div>
              <div class="preset-info">
                <div class="preset-name">
                  {preset.name}
                  {#if preset.colours.gradient}
                    <Icon icon="mdi:gradient-horizontal" width="16" />
                  {/if}
                  {#if selectedPreset === preset.id}
                    <Icon icon="mdi:check-circle-outline" width="20" class="check-icon" />
                  {/if}
                </div>
                <div class="preset-desc">{preset.description}</div>
              </div>
            </button>
          {/each}
        </div>
      </section>

      <section class="section">
        <h3 id="theme-recent-title">Recently used</h3>
        <!-- A tick box with its On / Off word (rulebook 23); the heading is its name. -->
        <label class="recent-option">
          <input type="checkbox" bind:checked={showRecent} aria-labelledby="theme-recent-title" />
          <span>{showRecent ? 'On' : 'Off'}</span>
        </label>
        <p class="recent-note">A row of the tiles you open most, above the tabs. Kept in this browser only; HOPS doesn't store it.</p>
        <Button variant="secondary" class="recent-clear" onclick={() => void askClearRecent()}>
          <Icon icon="mdi:history" width="18" />
          Clear history
        </Button>
      </section>

      <div class="info-box">
        <Icon icon="mdi:information-outline" width="20" />
        <div>
          <p><strong>How it works:</strong> Click a brightness mode (Dark, Light or Auto) and a theme preset: the page shows each one as you click it. Save keeps it; Cancel puts back what you had. Each preset adapts to both light and dark modes.</p>
          <p>Your theme is saved in this browser, so each device can have its own.</p>
        </div>
      </div>

  {#snippet footer()}
    <ActionButton action="cancel" onclick={cancel} />
    <ActionButton action="save" onclick={handleApply} />
  {/snippet}
</Modal>

<style>
  .section {
    margin-bottom: 2rem;
  }

  .section:last-of-type {
    margin-bottom: 1rem;
  }

  .section h3 {
    margin: 0 0 1rem 0;
    font-size: 1.125rem;
    color: var(--text-primary);
  }

  .mode-grid {
    display: grid;
    gap: 0.75rem;
  }

  .mode-card {
    display: flex;
    align-items: center;
    gap: 1rem;
    padding: 1rem;
    background: var(--bg-secondary);
    color: var(--text-primary); /* its icon: else a plain button's, meant for the accent colour */
    border: 2px solid var(--border);
    border-radius: 0.5rem;
    cursor: pointer;
    transition: all 0.2s;
    position: relative;
  }

  .mode-card:hover {
    background: var(--bg-tertiary);
    border-color: var(--accent-solid);
  }

  .mode-card.selected {
    background: var(--bg-tertiary);
    border-color: var(--accent-solid);
  }

  .mode-info {
    flex: 1;
  }

  .mode-name {
    font-weight: 600;
    color: var(--text-primary);
    margin-bottom: 0.25rem;
  }

  .mode-desc {
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  :global(.check-icon) {
    color: var(--accent-text);
  }

  .preset-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
    gap: 0.75rem;
  }

  .preset-card {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding: 1rem;
    background: var(--bg-secondary);
    border: 2px solid var(--border);
    border-radius: 0.5rem;
    cursor: pointer;
    transition: all 0.2s;
    position: relative;
    text-align: left;
  }

  .preset-card:hover {
    background: var(--bg-tertiary);
    border-color: var(--accent-solid);
    transform: translateY(-2px);
  }

  .preset-card.selected {
    background: var(--bg-tertiary);
    border-color: var(--accent-solid);
  }

  .preset-preview {
    width: 100%;
    height: 60px;
    border-radius: 0.375rem;
    overflow: hidden;
  }

  .preview-colors {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    height: 100%;
    gap: 2px;
  }

  .preview-color {
    width: 100%;
    height: 100%;
  }

  .preview-color.gradient {
    width: 100%;
    height: 100%;
  }

  .preset-info {
    flex: 1;
  }

  .preset-name {
    font-weight: 600;
    color: var(--text-primary);
    margin-bottom: 0.25rem;
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .preset-desc {
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  /* At the end of the name's row, on the card itself: on the colour strip some presets hid it. */
  .preset-name :global(.check-icon) {
    margin: -0.25rem 0 -0.25rem auto; /* the card stays as tall as the others */
    flex-shrink: 0;
  }

  .recent-option {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--text-primary);
    cursor: pointer;
  }
  .recent-option input {
    width: 1.1rem;
    height: 1.1rem;
  }
  .recent-note {
    margin: 0.5rem 0 0.75rem;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }
  :global(.recent-clear) {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
  }


  /* Low specificity on purpose: the mode and preset cards' own border and padding must win. */
  :where(.section) button {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.625rem 1.25rem;
    border: none;
    border-radius: 0.375rem;
    font-weight: 500;
    cursor: pointer;
    transition: all 0.2s;
  }

  /* .btn-primary, .btn-secondary styles are defined globally in app.css */
</style>
