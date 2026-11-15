<script lang="ts" module>
  /** The phrase, with a keyboard; on a touch-only device (no Escape key) it says tap instead. */
  export const PARTY_TEXT_KEYS = 'Party time - Escape to cancel';
  export const PARTY_TEXT_TOUCH = 'Party time - tap to cancel';
  export const TOUCH_ONLY_QUERY = '(hover: none) and (pointer: coarse)';

  /**
   * The owner's animations, served by HOPS itself from static/party/ (never bundled, never
   * precached: see swCache.precacheList). Only an open party names them, so nothing downloads
   * until someone triple-clicks the logo. The stills are each animation's first frame, made once
   * from the animated file and kept beside it, for reduced motion.
   */
  export const PARTY_IMAGES = {
    bunny: '/party/bunny-dance.webp',
    bunnyStill: '/party/bunny-still.webp',
    cone: '/party/hop-shimmer.webp',
    coneStill: '/party/hop-still.webp'
  } as const;

  /**
   * The hop cones overhead, in the top third: left / top in % of the screen, size as a share of
   * a base that scales with the screen (0.45x to 1x), and each its own bob (seconds, phase).
   */
  export const CONES = [
    { x: 7, y: 3, s: 0.7, dur: 3.4, phase: -0.3 },
    { x: 21, y: 15, s: 0.45, dur: 2.8, phase: -1.6 },
    { x: 35, y: 2, s: 1, dur: 3.8, phase: -0.9 },
    { x: 50, y: 14, s: 0.55, dur: 3.1, phase: -2.2 },
    { x: 65, y: 1, s: 0.85, dur: 3.6, phase: -1.1 },
    { x: 79, y: 14, s: 0.5, dur: 2.9, phase: -0.5 },
    { x: 92, y: 4, s: 0.75, dur: 3.3, phase: -2.7 }
  ] as const;

  /**
   * The neon colours. Each is at least 7:1 on the text's backdrop (#0b0b18), well over 4.5:1.
   * A letter changes colour once a second, as a smooth 0.4 s cross-fade (no flashing).
   */
  export const NEON = ['#ff5ad9', '#4df5ff', '#ffe14d', '#7dff6b'] as const;
</script>

<script lang="ts">
  import { partyActive, endParty } from '$lib/stores/easterEggs';

  // motion: the Animations setting allows motion here (Always; or On without reduced motion).
  // Without it the party stands still: the first frame of the bunny and the cones, and the text in
  // fixed neon colours.
  let { motion = true }: { motion?: boolean } = $props();

  let root = $state<HTMLDivElement | null>(null);
  let failed = $state(false);

  function isTouchOnly(): boolean {
    try {
      return window.matchMedia?.(TOUCH_ONLY_QUERY).matches ?? false;
    } catch {
      return false;
    }
  }
  // Decided as the party starts, before it is drawn: a phone never shows the keyboard wording first.
  const touchOnly = $derived($partyActive && isTouchOnly());

  const text = $derived(touchOnly ? PARTY_TEXT_TOUCH : PARTY_TEXT_KEYS);
  // The phrase by word, each letter with its place in the whole phrase (the colour wave's stagger).
  // The words wrap as wholes, never mid-word; the space between them is the row's gap.
  const words = $derived.by(() => {
    const out: { ch: string; i: number }[][] = [[]];
    Array.from(text).forEach((ch, i) => {
      if (ch === ' ') out.push([]);
      else out[out.length - 1].push({ ch, i });
    });
    return out.filter((w) => w.length > 0);
  });

  // Open: focus moves to the party. Every key is caught on the window first (capture), wherever
  // focus is, so the editor's shortcuts never act behind the party; Escape ends it. Closed: the
  // listener goes and focus returns to where it was (the logo).
  $effect(() => {
    const el = root;
    if (!el) return;
    failed = false;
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
    data-motion={motion ? 'on' : 'still'}
    bind:this={root}
    onclick={() => endParty()}
  >
    <div class="cones" aria-hidden="true">
      {#each CONES as c, i (i)}
        <div
          class="cone"
          data-testid="party-cone"
          style="left: {c.x}%; top: {c.y}%; --s: {c.s}; --dur: {c.dur}s; --phase: {c.phase}s;"
        >
          <img src={motion ? PARTY_IMAGES.cone : PARTY_IMAGES.coneStill} alt="" draggable="false" onerror={onImageError} />
        </div>
      {/each}
    </div>

    <div class="stage">
      <img
        class="bunny"
        data-testid="party-bunny"
        src={motion ? PARTY_IMAGES.bunny : PARTY_IMAGES.bunnyStill}
        alt="The HOPS bunny, dancing"
        draggable="false"
        onerror={onImageError}
      />
      <p class="neon" data-testid="party-text">
        <span class="sr-only">{text}</span>
        <span class="letters" aria-hidden="true">
          {#each words as word, w (w)}
            <span class="word">
              {#each word as { ch, i } (i)}
                {#if motion}
                  <span class="ch" style="--i: {i};">
                    {#each NEON as colour, k (k)}<span class="c" style="--k: {k}; color: {colour};">{ch}</span>{/each}
                  </span>
                {:else}
                  <span class="ch"><span class="c" style="color: {NEON[i % NEON.length]};">{ch}</span></span>
                {/if}
              {/each}
            </span>
          {/each}
        </span>
      </p>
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
    --cone-base: clamp(56px, 17vmin, 150px);
  }

  @keyframes party-in {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }

  .cone {
    position: absolute;
    width: calc(var(--cone-base) * var(--s));
    translate: -50% 0;
  }

  .cone img {
    display: block;
    width: 100%;
    height: auto;
    transform-origin: 50% 10%;
    animation: cone-bob var(--dur) ease-in-out var(--phase) infinite alternate;
  }

  @keyframes cone-bob {
    from {
      transform: translateY(0) rotate(-7deg);
    }
    to {
      transform: translateY(12%) rotate(7deg);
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

  /* The text sits on its own dark backdrop, so every neon colour keeps >= 7:1. */
  .neon {
    margin: 0;
    padding: 0.5rem 1.1rem;
    border-radius: 0.75rem;
    background: #0b0b18;
    font-size: clamp(1.1rem, 4.2vmin, 2.2rem);
    font-weight: 700;
    letter-spacing: 0.04em;
    line-height: 1.3;
    text-align: center;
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
     staggered per letter so the colour waves along the phrase. */
  .ch {
    display: inline-grid;
  }

  .c {
    grid-area: 1 / 1;
    white-space: pre;
    text-shadow:
      0 0 4px currentColor,
      0 0 12px currentColor;
    opacity: 0;
    animation: neon 4s linear infinite;
    animation-delay: calc(var(--i) * -0.15s - var(--k) * 1s);
  }

  /* On for a quarter of the cycle; each fade takes 0.4 s, the next colour already in. */
  @keyframes neon {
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
  .party.still .cone img,
  .party.still .c {
    animation: none;
  }

  .party.still .c {
    opacity: 1;
  }
</style>
