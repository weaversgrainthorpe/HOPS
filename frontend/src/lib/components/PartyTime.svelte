<script lang="ts" module>
  /** The small line under the tagline, with a keyboard; on a touch-only device (no Escape key) it says tap. */
  export const PARTY_HINT_KEYS = 'Escape to cancel';
  export const PARTY_HINT_TOUCH = 'tap to cancel';
  export const TOUCH_ONLY_QUERY = '(hover: none) and (pointer: coarse)';

  /**
   * The status-light flicker (server room), kept gentle: one soft dip per letter, a FLICKER_FADE_S fade
   * down and the same back up, no lower than FLICKER_MIN_OPACITY (still at least 7:1 on the band). At
   * most FLICKER_MAX_LETTERS letters take turns, spread evenly over FLICKER_PERIOD_S, so one dip ends at
   * least a second before the next begins. The keyframes below are these numbers as percentages.
   */
  export const FLICKER_PERIOD_S = 12;
  export const FLICKER_FADE_S = 0.5;
  export const FLICKER_MIN_OPACITY = 0.72;
  export const FLICKER_MAX_LETTERS = 6;
</script>

<script lang="ts">
  import { partyActive, partyTheme, endParty } from '$lib/stores/easterEggs';
  import type { PartyPicture, PartyPlacement } from './partyThemes';

  // The themes are data (partyThemes.ts): this one component draws whichever the party picked.

  // motion: the Animations setting allows motion here (Always; or On without reduced motion).
  // Without it the party stands still: each picture's first frame, and the text in fixed colours.
  let { motion = true }: { motion?: boolean } = $props();

  let root = $state<HTMLDivElement | null>(null);
  let failed = $state(false);
  let backdropFailed = $state(false);
  let backdropLoaded = $state(false);

  const theme = $derived($partyTheme);

  function isTouchOnly(): boolean {
    try {
      return window.matchMedia?.(TOUCH_ONLY_QUERY).matches ?? false;
    } catch {
      return false;
    }
  }
  // Decided as the party starts, before it is drawn: a phone never shows the keyboard wording first.
  const touchOnly = $derived($partyActive && isTouchOnly());
  const hint = $derived(touchOnly ? PARTY_HINT_TOUCH : PARTY_HINT_KEYS);

  // The tagline by word, each letter with its place in the whole line (the colour wave's stagger).
  // The words wrap as wholes, never mid-word; the space between them is the row's gap.
  const words = $derived.by(() => {
    const out: { ch: string; i: number }[][] = [[]];
    Array.from(theme.tagline).forEach((ch, i) => {
      if (ch === ' ') out.push([]);
      else out[out.length - 1].push({ ch, i });
    });
    return out.filter((w) => w.length > 0);
  });

  // Status-light flicker (server room): every seventh letter (at most FLICKER_MAX_LETTERS), taking
  // turns, so now and then one letter dims. Letter place in the line -> its turn.
  const flickerTurns = $derived.by(() => {
    const turns = new Map<number, number>();
    if (!theme.text.flicker) return turns;
    words.flat().filter(({ i }) => i % 7 === 3).slice(0, FLICKER_MAX_LETTERS).forEach(({ i }, k) => turns.set(i, k));
    return turns;
  });
  const flickerDelay = (i: number) => -((flickerTurns.get(i) ?? 0) * FLICKER_PERIOD_S) / Math.max(1, flickerTurns.size);

  const src = (p: PartyPicture) => (motion ? p.anim : p.still);
  const place = (p: PartyPlacement) =>
    `left: ${motion ? p.x : (p.stillX ?? p.x)}%; ${p.fromBottom ? 'bottom' : 'top'}: ${p.y}%; --s: ${p.s}; --dur: ${p.dur}s; --phase: ${p.phase}s;`;

  // Open: focus moves to the party. Every key is caught on the window first (capture), wherever
  // focus is, so the editor's shortcuts never act behind the party; Escape ends it. Closed: the
  // listener goes and focus returns to where it was (the logo).
  $effect(() => {
    const el = root;
    if (!el) return;
    failed = false;
    backdropFailed = false;
    backdropLoaded = false;
    const before = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    el.focus({ preventScroll: true });
    const onKey = (e: KeyboardEvent) => {
      e.stopPropagation();
      if (e.key === 'Escape') {
        e.preventDefault();
        endParty();
      } else if (e.key === 'Tab') {
        e.preventDefault(); // nothing else to reach while the party is on
      }
    };
    window.addEventListener('keydown', onKey, { capture: true });
    return () => {
      window.removeEventListener('keydown', onKey, { capture: true });
      if (before?.isConnected) before.focus({ preventScroll: true });
    };
  });

  // A picture that fails to load says so (the party still ends the same way).
  function onImageError() {
    failed = true;
  }
  // A backdrop that fails goes, leaving the party's dark overlay; it says so too.
  function onBackdropError() {
    backdropFailed = true;
    failed = true;
  }
</script>

{#if $partyActive}
  <!-- A click or tap anywhere ends it, as does Escape (handled above, on the window while open). -->
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <div
    class="party"
    class:still={!motion}
    role="dialog"
    aria-modal="true"
    aria-label="Party time"
    tabindex="-1"
    data-testid="party-time"
    data-theme={theme.id}
    data-motion={motion ? 'on' : 'still'}
    bind:this={root}
    onclick={() => endParty()}
  >
    {#if !backdropFailed}
      <img
        class="backdrop"
        class:loaded={backdropLoaded}
        data-testid="party-backdrop"
        src={theme.backdrop}
        alt=""
        draggable="false"
        onload={() => (backdropLoaded = true)}
        onerror={onBackdropError}
      />
    {/if}

    {#if theme.extra}
      <div class="layer" aria-hidden="true">
        {#each theme.extra.at as p, i (i)}
          <div class="piece" data-testid="party-extra" data-move={theme.extra.move} style={place(p)}>
            <img src={src(theme.extra)} alt="" draggable="false" onerror={onImageError} />
          </div>
        {/each}
      </div>
    {/if}

    <div class="layer" aria-hidden="true">
      {#each theme.hop.at as p, i (i)}
        <div class="piece" data-testid="party-hop" data-move={theme.hop.move} style={place(p)}>
          <img src={src(theme.hop)} alt="" draggable="false" onerror={onImageError} />
        </div>
      {/each}
    </div>

    <div class="stage">
      <img
        class="bunny"
        data-testid="party-bunny"
        data-move={theme.bunny.move}
        style="--dur: {theme.bunny.dur}s;"
        src={src(theme.bunny)}
        alt={theme.bunny.alt}
        draggable="false"
        onerror={onImageError}
      />
      <div class="band" style="background: {theme.text.band};">
        <p class="tagline" data-testid="party-text" style="--shadow: {theme.text.shadow};">
          <span class="sr-only">{theme.tagline}</span>
          <span class="letters" aria-hidden="true">
            {#each words as word, w (w)}
              <span class="word">
                {#each word as { ch, i } (i)}
                  {#if motion}
                    <span class="ch" class:flicker={flickerTurns.has(i)} style="--i: {i};{flickerTurns.has(i) ? ` --fd: ${flickerDelay(i)}s;` : ''}">
                      {#each theme.text.colours as colour, k (k)}<span class="c" style="--k: {k}; color: {colour};">{ch}</span>{/each}
                    </span>
                  {:else}
                    <span class="ch"><span class="c" style="color: {theme.text.colours[i % theme.text.colours.length]};">{ch}</span></span>
                  {/if}
                {/each}
              </span>
            {/each}
          </span>
        </p>
        <p class="cancel" data-testid="party-hint" style="color: {theme.text.hint};">{hint}</p>
      </div>
      {#if failed}
        <p class="failed" role="alert">The party pictures didn't load from HOPS, so some of the party is missing.</p>
      {/if}
    </div>
  </div>
{/if}

<style>
  /* Transforms and opacity only; no script runs while the party is on. */
  .party {
    position: fixed;
    inset: 0;
    z-index: var(--z-easter);
    background: rgba(5, 5, 14, 0.72);
    overflow: hidden;
    cursor: pointer;
    outline: none;
    animation: party-in 0.3s ease-out both;
    --piece-base: clamp(56px, 17vmin, 150px);
  }

  @keyframes party-in {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }

  /* The scene, full screen; it fades in once loaded (never a half-drawn picture). */
  .backdrop {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
    opacity: 0;
    transition: opacity 0.4s ease-out;
  }

  .backdrop.loaded {
    opacity: 1;
  }

  .layer {
    position: absolute;
    inset: 0;
    pointer-events: none;
  }

  .piece {
    position: absolute;
    width: calc(var(--piece-base) * var(--s));
    translate: -50% 0;
  }

  .piece img {
    display: block;
    width: 100%;
    height: auto;
  }

  /* The movements (partyThemes.ts PartyMove). Each piece has its own --dur and --phase. */
  [data-move='bob'] img {
    transform-origin: 50% 10%;
    animation: move-bob var(--dur) ease-in-out var(--phase) infinite alternate;
  }

  @keyframes move-bob {
    from {
      transform: translateY(0) rotate(-7deg);
    }
    to {
      transform: translateY(12%) rotate(7deg);
    }
  }

  [data-move='float'] img,
  img[data-move='float'] {
    animation: move-float var(--dur) ease-in-out var(--phase, 0s) infinite alternate;
  }

  @keyframes move-float {
    from {
      transform: translate(-4%, 3%) rotate(-5deg);
    }
    to {
      transform: translate(4%, -6%) rotate(5deg);
    }
  }

  /* A swimmer's lane spans the screen; it crosses from off the left edge to off the right. */
  .piece[data-move='swim'] {
    translate: none;
  }

  /* Standing still, a swimmer stands at its own place (stillX), centred on it like the others. */
  .party.still .piece[data-move='swim'] {
    translate: -50% 0;
  }

  [data-move='swim'] img {
    animation: move-swim var(--dur) linear var(--phase) infinite;
  }

  @keyframes move-swim {
    0% {
      transform: translate(-110%, 0);
    }
    25% {
      transform: translate(25vw, -14%);
    }
    50% {
      transform: translate(50vw, 0);
    }
    75% {
      transform: translate(75vw, 14%);
    }
    100% {
      transform: translate(calc(100vw + 10%), 0);
    }
  }

  img[data-move='sway'] {
    transform-origin: 50% 100%;
    animation: move-sway var(--dur) ease-in-out infinite alternate;
  }

  @keyframes move-sway {
    from {
      transform: rotate(-4deg);
    }
    to {
      transform: rotate(4deg);
    }
  }

  [data-move='rock'] img {
    transform-origin: 50% 60%;
    animation: move-rock var(--dur) ease-in-out var(--phase) infinite alternate;
  }

  @keyframes move-rock {
    from {
      transform: translateY(-6%) rotate(-11deg);
    }
    to {
      transform: translateY(8%) rotate(9deg);
    }
  }

  [data-move='hum'] img,
  img[data-move='hum'] {
    transform-origin: 50% 100%;
    animation: move-hum var(--dur) ease-in-out var(--phase, 0s) infinite alternate;
  }

  @keyframes move-hum {
    from {
      transform: scale(1);
    }
    to {
      transform: scale(1.035);
    }
  }

  .stage {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0.75rem;
    padding: 1rem;
    pointer-events: none;
  }

  .bunny {
    display: block;
    width: min(52vmin, 360px);
    height: auto;
    margin-top: 12vh;
  }

  /* The text sits on its own dark band, so every colour keeps >= 7:1. */
  .band {
    max-width: min(92vw, 52rem);
    padding: 0.5rem 1.1rem 0.45rem;
    border-radius: 0.75rem;
    text-align: center;
  }

  .tagline {
    margin: 0;
    font-size: clamp(1.1rem, 4.2vmin, 2.2rem);
    font-weight: 700;
    letter-spacing: 0.04em;
    line-height: 1.3;
  }

  .cancel {
    margin: 0.2rem 0 0;
    font-size: clamp(0.8rem, 2.2vmin, 1rem);
    letter-spacing: 0.03em;
  }

  /* Rows break only between words; the gap is the space between them. */
  .letters {
    display: inline-flex;
    flex-wrap: wrap;
    justify-content: center;
    column-gap: 0.4em;
  }

  .word {
    display: inline-flex;
    flex-wrap: nowrap;
    white-space: nowrap;
  }

  /* Each letter holds one copy per colour, stacked; they cross-fade in turn (opacity only),
     staggered per letter so the colour waves along the line. */
  .ch {
    display: inline-grid;
  }

  .c {
    grid-area: 1 / 1;
    white-space: pre;
    text-shadow: var(--shadow);
    opacity: 0;
    animation: colours 4s linear infinite;
    animation-delay: calc(var(--i) * -0.15s - var(--k) * 1s);
  }

  /* On for a quarter of the cycle; each fade takes 0.4 s, the next colour already in. */
  @keyframes colours {
    0% {
      opacity: 0;
    }
    10% {
      opacity: 1;
    }
    30% {
      opacity: 1;
    }
    40% {
      opacity: 0;
    }
    100% {
      opacity: 0;
    }
  }

  /* A status light's soft dip (FLICKER_* above): 0.5 s down to 0.72, 0.5 s back, once in 12 s; the
     letters take turns (--fd), so dips never come closer than a second apart. */
  .ch.flicker {
    animation: flicker 12s ease-in-out infinite;
    animation-delay: var(--fd, 0s);
  }

  @keyframes flicker {
    0% {
      opacity: 1;
    }
    4.1667% {
      opacity: 0.72;
    }
    8.3333%,
    100% {
      opacity: 1;
    }
  }

  .failed {
    margin: 0;
    padding: 0.4rem 0.8rem;
    border-radius: 0.5rem;
    background: #0b0b18;
    color: #ffffff;
    font-size: 0.95rem;
  }

  /* Reduced motion, or Animations off: nothing moves; the stills and fixed colours show. */
  .party.still,
  .party.still img,
  .party.still .ch,
  .party.still .c {
    animation: none;
  }

  .party.still .backdrop {
    transition: none;
  }

  .party.still .c {
    opacity: 1;
  }
</style>
