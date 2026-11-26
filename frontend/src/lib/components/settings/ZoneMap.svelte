<script lang="ts">
  /**
   * The world map under Settings › Global settings › Time zone (Task 175): click the city nearest you and
   * its time zone goes into the box, as if typed; Save and Reset to default on the row work as they always
   * have. The box stays the main way in (and the only one for a screen reader); the map follows it: what
   * is typed marks its city. Every zone's main city is a dot (tzdata's zone1970.tab); a click picks the
   * NEAREST one, and the line under the map always says which city that is and its time now.
   *
   * The map's data is loaded when the map is opened (never on a dashboard), from HOPS itself.
   */
  import { onDestroy, onMount } from 'svelte';
  import PanelClose from '$lib/components/shared/PanelClose.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { errorReasonInline } from '$lib/utils/errors';
  import { browserKnowsZone, formatDateIn, hopsNow } from '$lib/utils/dateTime';
  import { cityFor, cityStep, loadZoneMap, nearestCity, type Direction, type ZoneCity, type ZoneMapData } from '$lib/settings/zoneMap';

  interface Props {
    /** What the Time zone box holds now (typed or picked). */
    value: string;
    /** Every zone HOPS accepts (the row's list): a city whose zone isn't in it can't be picked. */
    zones: readonly string[];
    /** A city was picked: put its zone in the box. */
    onpick: (zone: string) => void;
    /** The map's ×. */
    onclose: () => void;
    /** The map's own id (the Pick on the map button controls it). */
    id: string;
    /** Loads the map's data (tests pass their own). */
    load?: () => Promise<ZoneMapData>;
  }

  let { value, zones, onpick, onclose, id, load = loadZoneMap }: Props = $props();

  /** How near (in screen pixels) a click must be to a city's dot to pick it. */
  const NEAR_PX = 30;
  /** Dot sizes on screen, in pixels (radius): a city, the marked one, the ring round the one the pointer is near. */
  const DOT_PX = 3;
  const MARKED_PX = 5.5;
  const RING_PX = 8;

  let map = $state<ZoneMapData | null>(null);
  let loadError = $state('');
  let loading = $state(true);

  async function fetchMap() {
    loading = true;
    loadError = '';
    try {
      map = await load();
    } catch (e) {
      map = null;
      loadError = errorReasonInline(e);
    } finally {
      loading = false;
    }
  }
  onMount(() => void fetchMap());

  // The time shown beside a city is the time now: it moves on while the map is open.
  let now = $state(hopsNow());
  const tick = setInterval(() => (now = hopsNow()), 15_000);
  onDestroy(() => clearInterval(tick));

  /** The map's width on screen: dots are a fixed size on screen, whatever the map's. */
  let shownWidth = $state(0);
  let frameEl = $state<HTMLElement | null>(null);
  $effect(() => {
    const el = frameEl;
    if (!el) return;
    const measure = () => (shownWidth = el.clientWidth);
    measure();
    // Followed as the window changes size; a browser without ResizeObserver measures on a resize instead.
    if (typeof ResizeObserver !== 'undefined') {
      const ro = new ResizeObserver(measure);
      ro.observe(el);
      return () => ro.disconnect();
    }
    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  });
  const scale = $derived(map && shownWidth > 0 ? shownWidth / map.width : 1);
  const units = (px: number) => px / scale;

  const known = $derived(new Set(zones));
  /** Why a city can't be picked here, or '' when it can (asked on a click only: a Pi Zero's browser never checks
   *  all 300 zones up front). */
  function whyNot(zone: string): string {
    if (!known.has(zone)) return `Couldn't choose "${zone}": this HOPS doesn't know that time zone. Choose a city nearby, or type your time zone in the box.`;
    if (!browserKnowsZone(zone))
      return `Couldn't choose "${zone}": this browser can't show times there. Choose a city nearby, or type your time zone in the box.`;
    return '';
  }

  /** The city that what is typed in the box names (marked on the map). */
  const typed = $derived(map ? cityFor(map.cities, value) : null);
  /** The city the pointer is near, or the keyboard is on (ringed). */
  let cursor = $state<ZoneCity | null>(null);
  let byKeyboard = $state(false);
  /** A click on open sea: said, nothing picked. */
  let seaClick = $state(false);
  /** A click on a city that can't be picked: said, nothing picked. */
  let problem = $state('');

  const timeIn = (zone: string) => formatDateIn(now, 'time', zone);

  /** The one line under the map: what the pointer or keyboard is on, else what is marked. */
  const status = $derived.by(() => {
    if (!map) return '';
    // The pointer on the city already chosen: said as chosen, not as one to click.
    if (cursor && !(typed?.exact && typed.city === cursor)) {
      const t = timeIn(cursor.zone);
      const at = t ? `, ${t} there now` : '';
      return byKeyboard ? `${cursor.zone}${at}. Press Enter to choose it.` : `${cursor.zone}${at}. Click to choose it.`;
    }
    if (seaClick) return "No city near there, so nothing was chosen. Click nearer a city's dot.";
    const v = value.trim();
    if (typed) {
      const t = timeIn(typed.city.zone);
      const at = t ? `, ${t} there now` : '';
      return typed.exact
        ? `Marked: ${typed.city.zone}${at}.`
        : `Marked: ${typed.city.zone}${at}. Click its dot, or choose it from the list in the box, to use it.`;
    }
    if (v) return `"${v}" has no city of its own on the map, so none is marked.`;
    return "Click the city nearest you, or type a place's name in the box.";
  });

  let svgEl = $state<SVGSVGElement | null>(null);
  /** A pointer's place as map units, and the nearest city with its distance in screen pixels. */
  function near(e: MouseEvent | PointerEvent): { city: ZoneCity; px: number } | null {
    if (!map || !svgEl) return null;
    const r = svgEl.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return null;
    const x = ((e.clientX - r.left) * map.width) / r.width;
    const y = ((e.clientY - r.top) * map.height) / r.height;
    const n = nearestCity(map.cities, x, y);
    return n ? { city: n.city, px: (n.distance * r.width) / map.width } : null;
  }

  function onmove(e: PointerEvent) {
    const n = near(e);
    byKeyboard = false;
    cursor = n && n.px <= NEAR_PX ? n.city : null;
    if (cursor) seaClick = false;
  }

  function onleave() {
    if (!byKeyboard) cursor = null;
  }

  function pick(city: ZoneCity) {
    const why = whyNot(city.zone);
    problem = why;
    seaClick = false;
    if (!why) onpick(city.zone);
  }

  function onclick(e: MouseEvent) {
    const n = near(e);
    if (!n || n.px > NEAR_PX) {
      problem = '';
      cursor = null;
      seaClick = true;
      return;
    }
    pick(n.city);
  }

  const KEYS: Record<string, Direction> = { ArrowLeft: 'left', ArrowRight: 'right', ArrowUp: 'up', ArrowDown: 'down' };
  function onkeydown(e: KeyboardEvent) {
    if (!map) return;
    const dir = KEYS[e.key];
    if (dir) {
      e.preventDefault();
      byKeyboard = true;
      seaClick = false;
      const from = cursor ?? typed?.city ?? nearestCity(map.cities, map.width / 2, map.height / 2)?.city ?? null;
      if (!from) return;
      // The first arrow starts from the marked city (or the middle of the map); each next one moves on.
      cursor = cursor ? (cityStep(map.cities, from, dir) ?? from) : from;
      return;
    }
    if ((e.key === 'Enter' || e.key === ' ') && cursor) {
      e.preventDefault();
      pick(cursor);
    }
  }

  function onfocus() {
    // The keyboard starts on the marked city.
    if (map && !cursor && typed) {
      byKeyboard = true;
      cursor = typed.city;
    }
  }
  function onblur() {
    if (byKeyboard) cursor = null;
    byKeyboard = false;
  }
</script>

<div class="zone-map" {id} data-testid="zone-map">
  <PanelClose onclick={onclose} label="Close the map" />
  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError || !map}
    <LoadError what="the map" error={loadError} note="Type your time zone in the box instead." onretry={fetchMap} />
  {:else}
    <p class="hint intro">
      Click the city nearest you: its time zone goes in the box above. Each dot is one time zone's main city. Then click Save
      on the row.
    </p>
    <!-- The map takes clicks and arrow keys; a screen reader is told what is under the cursor in the line below it.
         role="application" is an interactive widget that handles its own keys; Svelte's a11y list doesn't know it. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <div
      class="frame"
      role="application"
      tabindex="0"
      aria-label="World map of time zones. Arrow keys move between cities; Enter chooses one."
      aria-describedby={`${id}-status`}
      bind:this={frameEl}
      onpointermove={onmove}
      onpointerleave={onleave}
      {onclick}
      {onkeydown}
      {onfocus}
      {onblur}
      data-testid="zone-map-frame"
    >
      <svg bind:this={svgEl} viewBox={`0 0 ${map.width} ${map.height}`} aria-hidden="true" focusable="false">
        <path class="land" d={map.land} />
        {#each map.cities as c (c.zone)}
          <circle class="dot" cx={c.x} cy={c.y} r={units(DOT_PX)} data-zone={c.zone} />
        {/each}
        {#if typed}
          <circle class="marked" cx={typed.city.x} cy={typed.city.y} r={units(MARKED_PX)} data-marked={typed.city.zone} />
        {/if}
        {#if cursor}
          <circle class="ring" cx={cursor.x} cy={cursor.y} r={units(RING_PX)} data-near={cursor.zone} />
        {/if}
      </svg>
    </div>
    <p class="hint status" id={`${id}-status`} aria-live="polite" data-testid="zone-map-status">{status}</p>
    {#if problem}
      <p class="field-error" role="alert" data-testid="zone-map-problem">{problem}</p>
    {/if}
  {/if}
</div>

<style>
  .zone-map {
    padding: 0.5rem 1rem 0.75rem;
  }
  .zone-map::after {
    content: '';
    display: block;
    clear: both;
  }
  .intro {
    margin: 0 0 0.5rem;
  }
  .status {
    margin: 0.5rem 0 0;
    min-height: 1.5em;
  }

  /* The sea is the page's own background; the land a step lighter, edged in the theme's border colour. */
  .frame {
    clear: both;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-primary);
    overflow: hidden;
    cursor: crosshair;
    line-height: 0;
    /* A tap on a touch screen picks; it never zooms the page. */
    touch-action: manipulation;
  }
  .frame:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  svg {
    display: block;
    width: 100%;
    height: auto;
  }
  .land {
    fill: var(--bg-tertiary);
    fill-rule: evenodd;
    stroke: var(--border);
    stroke-width: 1px;
    vector-effect: non-scaling-stroke;
  }
  .dot {
    fill: var(--text-secondary);
  }
  /* The city the box names: bigger, in the accent colour, ringed in the text colour. */
  .marked {
    fill: var(--accent-solid);
    stroke: var(--text-primary);
    stroke-width: 2px;
    vector-effect: non-scaling-stroke;
    pointer-events: none;
  }
  /* The city a click (or Enter) would choose: a ring round it, in the accent's text colour (it stands out at
     3:1 or more on the sea and the land in every preset; --accent itself doesn't). */
  .ring {
    fill: none;
    stroke: var(--accent-text);
    stroke-width: 2.5px;
    vector-effect: non-scaling-stroke;
    pointer-events: none;
  }
</style>
