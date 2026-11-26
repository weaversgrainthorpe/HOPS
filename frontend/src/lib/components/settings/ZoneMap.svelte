<script lang="ts">
  /**
   * The world map under Settings › Global settings › Time zone (Tasks 175, 176, 182 and 185), always shown: the row's
   * one way to choose a time zone. Each area is coloured by its hour (its standard, winter, offset from UTC), with the
   * hours along the bottom as a key (owner, 2026-11-26: "Hour bands, place behind it"). A click inside an area (or the
   * arrow keys and Enter) puts that area's own time zone in the row, so HOPS keeps the place's summer-time rules
   * (tenet 13); the row's label says its hours. Save, Discard and Reset to default on the row work as they always
   * have. The row's zone is marked on the map. Nothing on it names a city or a zone: only hours.
   *
   * The map's data is loaded when Settings › Global settings shows the row (never on a dashboard), from HOPS
   * itself.
   */
  import { onMount } from 'svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { errorReasonInline } from '$lib/utils/errors';
  import { browserKnowsZone } from '$lib/utils/dateTime';
  import {
    drawnZone,
    groupOf,
    groupText,
    groupZones,
    hitAt,
    hoursIn,
    hoursPointed,
    loadedZoneMap,
    loadZoneMap,
    offsetText,
    stripText,
    type Hit,
    type ZoneMapData
  } from '$lib/settings/zoneMap';

  interface Props {
    /** The row's zone now: its unsaved pick, else the saved one (marked on the map). */
    value: string;
    /** Every zone HOPS accepts (the row's list): an area whose zone isn't in it can't be picked. */
    zones: readonly string[];
    /** A zone was picked: it becomes the row's (unsaved until Save). */
    onpick: (zone: string) => void;
    /** The map's own id. */
    id: string;
    /** Loads the map's data (tests pass their own). */
    load?: () => Promise<ZoneMapData>;
  }

  let { value, zones, onpick, id, load = loadZoneMap }: Props = $props();

  /** How many colours the hours take in turn along the strip, so neighbouring hours always differ. */
  const HOUR_COLOURS = 6;

  let map = $state<ZoneMapData | null>(null);
  let loadError = $state('');
  let loading = $state(true);

  async function fetchMap() {
    loading = true;
    loadError = '';
    // The row's label reads the map's data too: cleared first, so an old copy never stands in for a failed load.
    loadedZoneMap.set(null);
    try {
      const loaded = await load();
      map = loaded;
      loadedZoneMap.set(loaded);
    } catch (e) {
      map = null;
      loadError = errorReasonInline(e);
    } finally {
      loading = false;
    }
  }
  onMount(() => {
    void fetchMap();
    return () => loadedZoneMap.set(null);
  });

  /** The map's width on screen: how many of the strip's hours have room for their words. */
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

  const known = $derived(new Set(zones));
  /** Each zone's area (its outline), by zone name. */
  const areaOf = $derived(new Map(map ? map.shapes.map((z) => [z.zone, z]) : []));
  /** Each zone's hour band (its place along the strip), by zone name: worked out once a load, never per pointer move. */
  const bandOf = $derived.by(() => {
    const out = new Map<string, number>();
    map?.bands.forEach((b, i) => b.groups.forEach((g) => g.zones.forEach((z) => out.set(z, i))));
    return out;
  });
  /** Why a zone can't be picked here, or '' when it can (asked on a click only: a Pi Zero's browser never checks all
   *  300 zones up front). Never names the zone (Task 185: only hours are shown). */
  function whyNot(zone: string): string {
    if (!known.has(zone)) return "Couldn't choose that time zone: this HOPS doesn't know it. Choose another area.";
    if (!browserKnowsZone(zone)) return "Couldn't choose that time zone: this browser can't show times there. Choose another area.";
    return '';
  }

  /** The zone on the map the row's zone is drawn as: itself, the area tzdata links it to, or '' (UTC: no place). */
  const drawn = $derived(map ? drawnZone(map, value) : '');
  /** Its time zone (Task 185: every area with the same hours all year), filled in the accent colour. */
  const chosenZones = $derived(map && drawn ? groupZones(map, drawn) : []);
  const chosenAreas = $derived(chosenZones.flatMap((z) => areaOf.get(z) ?? []));
  /** The keyboard group the row's zone is in (where the keyboard starts). */
  const chosenGroup = $derived(map ? groupOf(map, hoursIn(map, value)) : null);

  /** The zone the pointer is inside. */
  let pointed = $state<string | null>(null);
  /** The hour on the strip the pointer is on (its band's place along the strip). */
  let stripBand = $state<number | null>(null);
  /** The keyboard's place: an hour band and a group inside it. */
  let kb = $state<{ band: number; group: number } | null>(null);
  /** A click that picked nothing, said: on the sea, on land no time zone covers, or on the strip (a key). */
  let nothingHere = $state<'' | 'sea' | 'unzoned' | 'strip'>('');
  /** A click on an area that can't be picked: said, nothing picked. */
  let problem = $state('');

  /** The areas lit up (drawn again, edged as one): every area in the hour pointed at on the strip, or the keyboard's
   *  time zone, or the time zone of the area pointed at (owner, 2026-11-26: "highlight a timezone", never one
   *  country). The chosen time zone is drawn on its own, on top. */
  const lit = $derived.by(() => {
    if (!map) return [];
    let names: string[] = [];
    if (stripBand !== null) names = map.bands[stripBand]?.groups.flatMap((g) => g.zones) ?? [];
    else if (kb) names = map.bands[kb.band]?.groups[kb.group]?.zones ?? [];
    else if (pointed) names = groupZones(map, pointed);
    const chosen = new Set(chosenZones);
    return names.filter((z) => !chosen.has(z)).flatMap((z) => areaOf.get(z) ?? []);
  });
  /** The hour on the strip that goes with what is pointed at (or the keyboard's), marked there too. */
  const stripOn = $derived(stripBand ?? kb?.band ?? (pointed ? (bandOf.get(pointed) ?? null) : null));

  const HOW = 'Each colour is an hour from UTC, as the strip under the map shows. Click an area to choose its time zone.';
  /** The one line under the map: what a click (or Enter) would choose; else why a click chose nothing; else what is
   *  marked when the row's zone isn't an area; else how to choose (the row's label says what is chosen). */
  const status = $derived.by(() => {
    if (!map) return '';
    if (stripBand !== null) {
      const b = map.bands[stripBand];
      return b ? `Areas on ${offsetText(b.std)} are lit up. Click one to choose it.` : HOW;
    }
    if (kb) {
      const g = map.bands[kb.band]?.groups[kb.group];
      if (!g) return HOW;
      if (chosenGroup && chosenGroup.band === kb.band && chosenGroup.group === kb.group)
        return `${groupText(g.hours)}: the time zone chosen. Arrow keys move to another.`;
      return `${groupText(g.hours)}. Press Enter to choose it.`;
    }
    if (pointed) {
      const h = hoursIn(map, pointed);
      if (!h) return HOW;
      return chosenZones.includes(pointed) ? `${hoursPointed(h)}: the time zone chosen.` : `${hoursPointed(h)}. Click to choose it.`;
    }
    if (nothingHere === 'sea') return "That's sea, so nothing was chosen. Click on land.";
    if (nothingHere === 'unzoned') return 'No time zone covers that part of Antarctica, so nothing was chosen. Click on another area.';
    if (nothingHere === 'strip') return 'The hours under the map are a key, so nothing was chosen. Click an area on the map.';
    if (value && !drawn) {
      const h = hoursIn(map, value);
      const what = h ? offsetText(h.std) : 'The time zone chosen';
      return `${what} isn't an area on the map, so nothing is marked. Click an area to choose a time zone.`;
    }
    return HOW;
  });

  /** The strip's words: every whole hour where there is room; else every second or third (and UTC); the half and
   *  quarter hours say theirs when pointed at. */
  const labelStep = $derived.by(() => {
    if (!map || shownWidth <= 0) return 1;
    const whole = map.bands.filter((b) => b.std % 60 === 0).length;
    const perHour = (2 * shownWidth) / (2 * whole + (map.bands.length - whole));
    return perHour >= 34 ? 1 : perHour >= 17 ? 2 : 3;
  });
  const showsLabel = (std: number) => std % 60 === 0 && (std / 60) % labelStep === 0;

  let svgEl = $state<SVGSVGElement | null>(null);
  /** What the pointer is on, by the hit rule in zoneMap.ts's hitAt (null: the sea). */
  function under(e: MouseEvent | PointerEvent): Hit {
    if (!map || !svgEl) return null;
    const r = svgEl.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return null;
    const x = ((e.clientX - r.left) * map.width) / r.width;
    const y = ((e.clientY - r.top) * map.height) / r.height;
    if (x < 0 || y < 0 || x > map.width || y > map.height) return null;
    return hitAt(map, x, y);
  }
  /** The strip's hour under the pointer, or null when it isn't on the strip. */
  function stripUnder(e: Event): number | null {
    const cell = e.target instanceof Element ? e.target.closest('[data-band]') : null;
    return cell ? Number(cell.getAttribute('data-band')) : null;
  }

  function onmove(e: PointerEvent) {
    kb = null;
    stripBand = stripUnder(e);
    pointed = stripBand === null ? (under(e)?.zone ?? null) : null;
    if (pointed || stripBand !== null) nothingHere = '';
  }

  function onleave() {
    pointed = null;
    stripBand = null;
  }

  function pick(zone: string) {
    const why = whyNot(zone);
    problem = why;
    nothingHere = '';
    if (!why) onpick(zone);
  }

  function onclick(e: MouseEvent) {
    pressed = false;
    if (stripUnder(e) !== null || (e.target instanceof Element && e.target.closest('.strip'))) {
      problem = '';
      stripBand = null;
      nothingHere = 'strip';
      return;
    }
    const hit = under(e);
    if (!hit?.zone) {
      problem = '';
      pointed = null;
      nothingHere = hit?.by === 'unzoned' ? 'unzoned' : 'sea';
      return;
    }
    pick(hit.zone);
  }

  /** Where the keyboard starts: the row's zone's group, else UTC's (the first group of the hour nearest UTC). */
  function kbStart(m: ZoneMapData): { band: number; group: number } {
    if (chosenGroup) return chosenGroup;
    let best = 0;
    m.bands.forEach((b, i) => {
      if (Math.abs(b.std) < Math.abs(m.bands[best].std)) best = i;
    });
    return { band: best, group: 0 };
  }

  function onkeydown(e: KeyboardEvent) {
    if (!map) return;
    const m = map;
    const step = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key];
    if (step) {
      e.preventDefault();
      nothingHere = '';
      pointed = null;
      stripBand = null;
      // The first arrow starts on the row's zone's group (or UTC's); each next one moves on, and stays at the edge.
      if (!kb) {
        kb = kbStart(m);
        return;
      }
      if (step[0]) {
        const band = Math.min(m.bands.length - 1, Math.max(0, kb.band + step[0]));
        kb = band === kb.band ? kb : { band, group: 0 };
      } else {
        const groups = m.bands[kb.band].groups.length;
        kb = { band: kb.band, group: Math.min(groups - 1, Math.max(0, kb.group + step[1])) };
      }
      return;
    }
    if ((e.key === 'Enter' || e.key === ' ') && kb) {
      e.preventDefault();
      const g = m.bands[kb.band]?.groups[kb.group];
      if (!g) return;
      // The row's own group keeps the row's zone; any other is stood for by its first zone in tzdata's list.
      const own = chosenGroup && chosenGroup.band === kb.band && chosenGroup.group === kb.group;
      pick(own ? value : g.zones[0]);
    }
  }

  /** The map took focus from a press of the pointer (a click), not from the keyboard: the keyboard doesn't start. */
  let pressed = false;
  function onpointerdown() {
    pressed = true;
  }
  function onfocus() {
    const byPointer = pressed;
    pressed = false;
    // Tabbed to: the keyboard starts on the row's zone's group.
    if (map && !kb && chosenGroup && !byPointer) kb = chosenGroup;
  }
  function onblur() {
    kb = null;
  }
</script>

<div class="zone-map" {id} data-testid="zone-map">
  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError || !map}
    <LoadError what="the map" error={loadError} note="Until it loads, the time zone stays as saved." onretry={fetchMap} />
  {:else}
    <!-- The map takes clicks and arrow keys; a screen reader is told what is under the cursor in the line below it.
         role="application" is an interactive widget that handles its own keys; Svelte's a11y list doesn't know it. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <div
      class="frame"
      role="application"
      tabindex="0"
      aria-label="World map of time zones, coloured by hour. Left and Right arrow keys move between hours, Up and Down between their summer-time rules; Enter chooses."
      aria-describedby={`${id}-status`}
      bind:this={frameEl}
      onpointermove={onmove}
      onpointerleave={onleave}
      {onpointerdown}
      {onclick}
      {onkeydown}
      {onfocus}
      {onblur}
      data-testid="zone-map-frame"
    >
      <svg bind:this={svgEl} viewBox={`0 0 ${map.width} ${map.height}`} aria-hidden="true" focusable="false">
        {#each map.shapes as z (z.zone)}
          <path class="zone" d={z.d} data-zone-area={z.zone} data-hour={(bandOf.get(z.zone) ?? 0) % HOUR_COLOURS} />
        {/each}
        {#if map.unzoned}
          <!-- Land no time zone covers (a sector of Antarctica): drawn as land with no hour; a click there says so. -->
          <path class="zone" d={map.unzoned.d} data-unzoned="" />
        {/if}
        <!-- The lines between time zones, and the coast: none between areas that keep the same time all year. -->
        <path class="borders" d={map.borders} data-testid="zone-map-borders" />
        <!-- The time zone lit up, then the chosen one, drawn again over their neighbours: each area first with a wide
             edge, then filled over it, so only the edge round the whole time zone shows, never one between its areas. -->
        <g data-testid="zone-map-lit">
          {#each lit as z (z.zone)}
            <path class="edge lit-edge" d={z.d} />
          {/each}
          {#each lit as z (z.zone)}
            <path class="zone pointed" d={z.d} data-pointed-area={z.zone} />
          {/each}
        </g>
        <g data-testid="zone-map-chosen">
          {#each chosenAreas as z (z.zone)}
            <path class="edge chosen-edge" d={z.d} />
          {/each}
          {#each chosenAreas as z (z.zone)}
            <path class="zone chosen" d={z.d} data-chosen-area={z.zone} />
          {/each}
        </g>
      </svg>
      <!-- The hours, west to east: a key to the colours (pointing at one lights up its areas), never a way to choose. -->
      <div class="strip" aria-hidden="true" data-testid="zone-map-strip">
        <div class="cells">
          {#each map.bands as b, i (b.std)}
            <span
              class="cell"
              class:fraction={b.std % 60 !== 0}
              class:on={stripOn === i}
              data-band={i}
              data-hour={i % HOUR_COLOURS}
              data-std={b.std}
            ></span>
          {/each}
        </div>
        <div class="words">
          {#each map.bands as b, i (b.std)}
            <span class="word" class:fraction={b.std % 60 !== 0} data-band={i}>{showsLabel(b.std) ? stripText(b.std) : ''}</span>
          {/each}
        </div>
      </div>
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
  .status {
    margin: 0.5rem 0 0;
    min-height: 1.5em;
  }

  /* The sea is the page's own background; the frame round it is edged in the theme's border colour. */
  .frame {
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
  /* Every zone's area, in its hour's colour (below), edged in the same colour so two areas of one time zone meet with
     no seam; the lines between time zones are drawn once, on top (.borders). */
  .zone {
    fill: var(--bg-tertiary);
    fill-rule: evenodd;
    stroke: var(--bg-tertiary);
    stroke-width: 0.5px;
    vector-effect: non-scaling-stroke;
  }
  /* Where the time changes, and the coast. They BORROW --scrollbar-thumb (HOPS has no map-border token; the owner asked
     for an existing one, 2026-11-26): decoration, not held to 3:1. The lit and chosen time zones' edges carry the
     meaning. */
  .borders {
    fill: none;
    stroke: var(--scrollbar-thumb);
    stroke-width: 0.5px;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
    pointer-events: none;
  }
  /* The edge round a lit or chosen time zone: in the theme's text colour (3:1 or more on every hour's colour in every
     preset, settings-contrast.spec.ts), drawn 4 px wide under the areas' fill, so 2 px shows outside the time zone. */
  .edge {
    fill: none;
    stroke: var(--text-primary);
    stroke-width: 4px;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
    pointer-events: none;
  }
  /* The time zone a click (or Enter) would choose: a step stronger. */
  .zone.pointed {
    pointer-events: none;
    fill: var(--btn-secondary-hover);
    /* Edged in its own fill, so its areas meet with no seam. */
    stroke: var(--btn-secondary-hover);
  }
  /* The row's time zone: in the accent colour. */
  .zone.chosen {
    pointer-events: none;
    fill: var(--accent-solid);
    stroke: var(--accent-solid);
  }
  /* Each area and each hour on the strip in its hour's colour (app.css --map-hour-1 … 6, taken in turn). */
  .zone[data-hour='0'], .cell[data-hour='0'] { fill: var(--map-hour-1); stroke: var(--map-hour-1); background: var(--map-hour-1); }
  .zone[data-hour='1'], .cell[data-hour='1'] { fill: var(--map-hour-2); stroke: var(--map-hour-2); background: var(--map-hour-2); }
  .zone[data-hour='2'], .cell[data-hour='2'] { fill: var(--map-hour-3); stroke: var(--map-hour-3); background: var(--map-hour-3); }
  .zone[data-hour='3'], .cell[data-hour='3'] { fill: var(--map-hour-4); stroke: var(--map-hour-4); background: var(--map-hour-4); }
  .zone[data-hour='4'], .cell[data-hour='4'] { fill: var(--map-hour-5); stroke: var(--map-hour-5); background: var(--map-hour-5); }
  .zone[data-hour='5'], .cell[data-hour='5'] { fill: var(--map-hour-6); stroke: var(--map-hour-6); background: var(--map-hour-6); }
  /* The hours under the map: one cell an hour (a half or quarter hour narrower), its words under it. */
  .strip {
    border-top: 1px solid var(--border);
    padding: 0.25rem 0 0.125rem;
    line-height: normal;
  }
  .cells,
  .words {
    display: flex;
  }
  .cell,
  .word {
    flex: 2 1 0;
    min-width: 0;
  }
  .cell.fraction,
  .word.fraction {
    flex-grow: 1;
  }
  .cell {
    height: 0.75rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--scrollbar-thumb);
    border-left-width: 0;
  }
  .cell:first-child {
    border-left-width: 1px;
  }
  /* The hour pointed at (on the strip or the map), or the keyboard's: edged as the lit time zone is. */
  .cell.on {
    outline: 2px solid var(--text-primary);
    outline-offset: -1px;
    position: relative;
  }
  .word {
    font-size: var(--font-tiny);
    color: var(--text-secondary);
    text-align: center;
    white-space: nowrap;
    overflow: visible;
    display: flex;
    justify-content: center;
  }
</style>
