<script lang="ts">
  /**
   * The world map under Settings › Global settings › Time zone (Tasks 175 and 176): click where you are and
   * that place's time zone goes into the box, as if typed; Save and Reset to default on the row work as they
   * always have. The box stays the main way in (and the only one for a screen reader); the map follows it:
   * what is typed marks its zone. Every zone is drawn as its area, with its main city as a dot on top
   * (tzdata's zone1970.tab). A click on a dot (within ON_DOT_PX) picks that dot's zone; else a click inside
   * an area picks that zone; else (the sea) the nearest dot within NEAR_PX; else it is open sea, and said.
   * The line under the map always says which zone a click would pick and the time there now.
   *
   * The map's data is loaded when the map is opened (never on a dashboard), from HOPS itself.
   */
  import { onDestroy, onMount } from 'svelte';
  import PanelClose from '$lib/components/shared/PanelClose.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { errorReasonInline } from '$lib/utils/errors';
  import { browserKnowsZone, formatDateIn, hopsNow } from '$lib/utils/dateTime';
  import { cityFor, cityStep, hitAt, insideRings, loadZoneMap, nearestCity, type Direction, type Hit, type ZoneCity, type ZoneMapData, type ZoneShape } from '$lib/settings/zoneMap';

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

  /** How near (in screen pixels) a click off every zone's area must be to a city's dot to pick it. */
  const NEAR_PX = 30;
  /** Dot sizes on screen, in pixels (radius): a city, the marked one, the ring round the one the pointer is near. */
  const DOT_PX = 3;
  const MARKED_PX = 5.5;
  const RING_PX = 8;
  /** A click this near a dot (in screen pixels) is on the dot: it picks that city, even when the dot sits
   *  just over its border, in a neighbour's area (Detroit, Nicosia). */
  const ON_DOT_PX = DOT_PX + 3;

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

  // The time shown beside a city is the time now: it moves on at each minute's turn (by HOPS's clock) while
  // the map is open, so it never shows a minute that has passed; one wake-up a minute on a Pi Zero.
  let now = $state(hopsNow());
  /** How long until the next minute's turn, by HOPS's clock (a few ms past it, so the new minute shows). */
  const toNextMinute = () => 60_000 - (hopsNow() % 60_000) + 5;
  let tick: ReturnType<typeof setTimeout> | undefined;
  function nextMinute() {
    now = hopsNow();
    tick = setTimeout(nextMinute, toNextMinute());
  }
  tick = setTimeout(nextMinute, toNextMinute());
  onDestroy(() => clearTimeout(tick));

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
  /** Each zone's area (its outline), by zone name; a zone with a dot only has none. */
  const areaOf = $derived(new Map(map ? map.shapes.map((z) => [z.zone, z]) : []));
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
  /** Its zone's area, filled in the accent colour (none for a zone with a dot only). */
  const chosenArea = $derived(typed ? (areaOf.get(typed.city.zone) ?? null) : null);
  /** Whether the marked city's dot sits on that fill (not just over its border): then it is edged in the
   *  colour for things on the accent. */
  const markedOnFill = $derived(!!(typed && chosenArea && insideRings(chosenArea.rings, typed.city.x, typed.city.y)));
  /** The cities whose dot is inside an area's box (the few the clipped copy draws). */
  function dotsIn(area: ZoneShape): ZoneCity[] {
    const [l, t, r, b] = area.box;
    const pad = units(DOT_PX);
    return map ? map.cities.filter((c) => c.x >= l - pad && c.x <= r + pad && c.y >= t - pad && c.y <= b + pad) : [];
  }
  /** The city the pointer is near, or the keyboard is on (ringed). */
  let cursor = $state<ZoneCity | null>(null);
  let byKeyboard = $state(false);
  /** Whether the pointer's ring sits on that fill (pointing inside the chosen zone): then it is drawn in the
   *  colour for things on the accent, as the marked dot is. */
  const ringOnFill = $derived(!!(cursor && chosenArea && insideRings(chosenArea.rings, cursor.x, cursor.y)));
  /** A click that picked nothing, said: on open sea, or on land no time zone covers. */
  let nothingHere = $state<'' | 'sea' | 'unzoned'>('');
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
    if (nothingHere === 'sea') return "That's open sea, so nothing was chosen. Click on land or on a city's dot.";
    if (nothingHere === 'unzoned')
      return "No time zone covers that part of Antarctica, so nothing was chosen. Click on another area or a city's dot.";
    const v = value.trim();
    if (typed) {
      const t = timeIn(typed.city.zone);
      const at = t ? `, ${t} there now` : '';
      return typed.exact
        ? `Marked: ${typed.city.zone}${at}.`
        : `Marked: ${typed.city.zone}${at}. Click its dot, or choose it from the list in the box, to use it.`;
    }
    if (v) return `"${v}" has no city of its own on the map, so none is marked.`;
    return "Click where you are, or type a place's name in the box.";
  });

  let svgEl = $state<SVGSVGElement | null>(null);
  /** What the pointer is on, by the hit rule in zoneMap.ts's hitAt (null: open sea). */
  function under(e: MouseEvent | PointerEvent): Hit {
    if (!map || !svgEl) return null;
    const r = svgEl.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return null;
    const x = ((e.clientX - r.left) * map.width) / r.width;
    const y = ((e.clientY - r.top) * map.height) / r.height;
    const perPx = map.width / r.width;
    return hitAt(map, x, y, NEAR_PX * perPx, ON_DOT_PX * perPx);
  }

  function onmove(e: PointerEvent) {
    byKeyboard = false;
    cursor = under(e)?.city ?? null;
    if (cursor) nothingHere = '';
  }

  function onleave() {
    if (!byKeyboard) cursor = null;
  }

  function pick(city: ZoneCity) {
    const why = whyNot(city.zone);
    problem = why;
    nothingHere = '';
    if (!why) onpick(city.zone);
  }

  function onclick(e: MouseEvent) {
    const hit = under(e);
    if (!hit?.city) {
      problem = '';
      cursor = null;
      nothingHere = hit?.by === 'unzoned' ? 'unzoned' : 'sea';
      return;
    }
    pick(hit.city);
  }

  const KEYS: Record<string, Direction> = { ArrowLeft: 'left', ArrowRight: 'right', ArrowUp: 'up', ArrowDown: 'down' };
  function onkeydown(e: KeyboardEvent) {
    if (!map) return;
    const dir = KEYS[e.key];
    if (dir) {
      e.preventDefault();
      byKeyboard = true;
      nothingHere = '';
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
    <p class="hint intro">Click where you are: that place's time zone goes in the box above. Then click Save on the row.</p>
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
        {#each map.shapes as z (z.zone)}
          <path class="zone" d={z.d} data-zone-area={z.zone} />
        {/each}
        {#if map.unzoned}
          <!-- Land no time zone covers (a sector of Antarctica): drawn like other land; a click there says so. -->
          <path class="zone" d={map.unzoned.d} data-unzoned="" />
        {/if}
        <!-- The marked zone and the pointed one, drawn again over their neighbours so their whole edge shows. -->
        {#if chosenArea}
          <path class="zone chosen" d={chosenArea.d} data-chosen-area={chosenArea.zone} />
        {/if}
        {#if cursor && areaOf.get(cursor.zone) && cursor.zone !== typed?.city.zone}
          <path class="zone pointed" d={areaOf.get(cursor.zone)?.d} data-pointed-area={cursor.zone} />
        {/if}
        {#each map.cities as c (c.zone)}
          <circle class="dot" cx={c.x} cy={c.y} r={units(DOT_PX)} data-zone={c.zone} />
        {/each}
        {#if chosenArea}
          <!-- The dots on the chosen zone's accent fill, again, in the colour for things on the accent
               (clipped to the zone, so a dot half over its border is drawn half in each colour). -->
          <defs>
            <clipPath id={`${id}-chosen-clip`}><path d={chosenArea.d} /></clipPath>
          </defs>
          <g clip-path={`url(#${id}-chosen-clip)`} data-testid="zone-map-chosen-dots">
            {#each dotsIn(chosenArea) as c (c.zone)}
              <circle class="dot-on-accent" cx={c.x} cy={c.y} r={units(DOT_PX)} />
            {/each}
          </g>
        {/if}
        {#if typed}
          <circle
            class="marked"
            class:on-fill={markedOnFill}
            cx={typed.city.x}
            cy={typed.city.y}
            r={units(MARKED_PX)}
            data-marked={typed.city.zone}
          />
        {/if}
        {#if cursor}
          <circle class="ring" class:on-fill={ringOnFill} cx={cursor.x} cy={cursor.y} r={units(RING_PX)} data-near={cursor.zone} />
        {/if}
      </svg>
    </div>
    <p class="hint status" id={`${id}-status`} aria-live="polite" data-testid="zone-map-status">{status}</p>
    {#if problem}
      <p class="field-error" role="alert" data-testid="zone-map-problem">{problem}</p>
    {/if}
    <p class="hint credit" data-testid="zone-map-credit">Time zone borders: © OpenStreetMap contributors, from timezone-boundary-builder (ODbL).</p>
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

  /* The sea is the page's own background; the frame round it is edged in the theme's border colour. */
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
  .credit {
    margin: 0.5rem 0 0;
  }
  /* Every zone's area: the land a step lighter than the sea, each zone edged in a line a step stronger than
     the theme's border colour. */
  .zone {
    fill: var(--bg-tertiary);
    fill-rule: evenodd;
    /* The thin zone borders BORROW --scrollbar-thumb (a token named for the scrollbar; HOPS has no map-border
       token, and the owner asked for an existing one, 2026-11-26): it is a step stronger than --border in every
       preset, so the borders show in the dark theme too, without outweighing the 2 px edges below. If a preset
       changes its scrollbar colour, these lines change with it.
       They are decoration (owner, 2026-11-26: "Fine as they are … Treat them as background detail: you always
       see the strong edge and the zone's name for what a click picks"), so they are not held to 3:1: about
       1.75:1 on the land in dark default and 2.8:1 in light. The pointed and chosen zones' 2 px edges carry
       the meaning, at 3.5:1 or more everywhere. */
    stroke: var(--scrollbar-thumb);
    stroke-width: 0.5px;
    vector-effect: non-scaling-stroke;
  }
  /* The zone a click (or Enter) would choose: a step stronger, edged like the ring round its city. */
  .zone.pointed {
    pointer-events: none;
    fill: var(--btn-secondary-hover);
    stroke: var(--accent-text);
    stroke-width: 2px;
  }
  /* The zone the box names: in the accent colour, edged in the text colour, as its city's mark is. */
  .zone.chosen {
    pointer-events: none;
    fill: var(--accent-solid);
    stroke: var(--text-primary);
    stroke-width: 2px;
  }
  .dot {
    fill: var(--text-secondary);
  }
  /* A dot on the chosen zone's accent fill. */
  .dot-on-accent {
    fill: var(--on-accent);
    pointer-events: none;
  }
  /* The city the box names: bigger, in the accent colour, ringed in the text colour. */
  .marked {
    fill: var(--accent-solid);
    stroke: var(--text-primary);
    stroke-width: 2px;
    vector-effect: non-scaling-stroke;
    pointer-events: none;
  }
  /* The marked city on its zone's accent fill: edged in the colour for things on the accent. */
  .marked.on-fill {
    stroke: var(--on-accent);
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
  /* The ring inside the chosen zone, on its accent fill. */
  .ring.on-fill {
    stroke: var(--on-accent);
  }
</style>
