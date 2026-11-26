<script lang="ts">
  /**
   * The world map under Settings › Global settings › Time zone (Tasks 175, 176, 182 and 185), always shown: the row's
   * one way to choose a time zone. A plain map (owner, 2026-11-26: "shading of timezone, not countries"): the chosen
   * hour is shaded as a band (its strip of the sea and all the land on it), and the hour under the pointer more
   * lightly, with the hours along the bottom. A click on land picks that place's own zone (so its summer time); on the
   * sea, or on an hour under the map (or Enter), that hour's most common rules; the row's tick box then changes the
   * summer time. Save, Discard and Reset to default on the row work as they always have. Nothing on it names a city
   * or a zone: only hours.
   *
   * The map's data is loaded when Settings › Global settings shows the row (never on a dashboard), from HOPS
   * itself.
   */
  import { onMount } from 'svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { errorReasonInline } from '$lib/utils/errors';
  import { browserKnowsZone } from '$lib/utils/dateTime';
  import {
    bandDefaultZone,
    bandIndexOf,
    bandZones,
    bandAtX,
    bandStrips,
    hitAt,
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

  /** The chosen hour (owner, 2026-11-26: "shading of timezone, not countries"): its strip of the sea and every area on
   *  it are shaded. The row's zone's hour, whether it is an area or not (UTC is the UTC hour); -1 when it has none. */
  const chosenBand = $derived(map && value ? bandIndexOf(map, value) : -1);
  const chosenAreas = $derived(map && chosenBand >= 0 ? bandZones(map, chosenBand).flatMap((z) => areaOf.get(z) ?? []) : []);
  const chosenStrips = $derived(map && chosenBand >= 0 ? bandStrips(map, map.bands[chosenBand].std) : []);

  /** The hour under the pointer on the map: its land's, or (on the sea) the strip's. */
  let pointed = $state<number | null>(null);
  /** The hour on the strip the pointer is on (its band's place along the strip). */
  let stripBand = $state<number | null>(null);
  /** The keyboard's place: an hour band. */
  let kb = $state<number | null>(null);
  /** A click that picked nothing, said: on land no time zone covers (or, never in practice, sea in no hour's strip). */
  let nothingHere = $state<'' | 'sea' | 'unzoned'>('');
  /** A click that can't be picked: said, nothing picked. */
  let problem = $state('');

  /** The hour lit up: the one pointed at on the map or the strip, or the keyboard's. */
  const litBand = $derived(stripBand ?? kb ?? pointed);
  /** Its areas, drawn again and edged as one (never one country, owner 2026-11-26); the chosen hour is drawn on its
   *  own, on top, so it isn't lit twice. */
  const lit = $derived(map && litBand !== null && litBand !== chosenBand ? bandZones(map, litBand).flatMap((z) => areaOf.get(z) ?? []) : []);
  const litStrips = $derived(map && litBand !== null && litBand !== chosenBand && map.bands[litBand] ? bandStrips(map, map.bands[litBand].std) : []);
  /** The hour on the strip marked with it. */
  const stripOn = $derived(litBand);

  const HOW = 'Click anywhere on the map, or an hour under it, to choose that time zone.';
  /** The one line under the map: the hour a click (or Enter) would choose; else why a click chose nothing; else what is
   *  marked when the row's zone isn't an area; else how to choose (the row's label says what is chosen). */
  const status = $derived.by(() => {
    if (!map) return '';
    if (litBand !== null) {
      const b = map.bands[litBand];
      if (!b) return HOW;
      if (litBand === chosenBand) return `${offsetText(b.std)}: the time zone chosen.${kb !== null ? ' Arrow keys move to another.' : ''}`;
      return `${offsetText(b.std)}. ${kb !== null ? 'Press Enter' : 'Click'} to choose it.`;
    }
    if (nothingHere === 'sea') return 'No time zone covers that part of the sea, so nothing was chosen. Click somewhere else.';
    if (nothingHere === 'unzoned') return 'No time zone covers that part of Antarctica, so nothing was chosen. Click on another area.';
    if (value && chosenBand < 0) return "The time zone chosen isn't one on the map, so nothing is marked. Click the map to choose a time zone.";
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
  function under(e: MouseEvent | PointerEvent): { hit: Hit; x: number } | null {
    if (!map || !svgEl) return null;
    const r = svgEl.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return null;
    const x = ((e.clientX - r.left) * map.width) / r.width;
    const y = ((e.clientY - r.top) * map.height) / r.height;
    if (x < 0 || y < 0 || x > map.width || y > map.height) return null;
    return { hit: hitAt(map, x, y), x };
  }
  /** The hour a place on the map is in: its land's; on the sea, the strip's; null on land no zone covers (or off it). */
  function hourUnder(e: MouseEvent | PointerEvent): number | null {
    const u = under(e);
    if (!u || !map) return null;
    if (u.hit?.zone) return bandOf.get(u.hit.zone) ?? null;
    if (u.hit?.by === 'unzoned') return null;
    const b = bandAtX(map, u.x);
    return b < 0 ? null : b;
  }
  /** The strip's hour under the pointer, or null when it isn't on the strip. */
  function stripUnder(e: Event): number | null {
    const cell = e.target instanceof Element ? e.target.closest('[data-band]') : null;
    return cell ? Number(cell.getAttribute('data-band')) : null;
  }

  function onmove(e: PointerEvent) {
    kb = null;
    stripBand = stripUnder(e);
    pointed = stripBand === null ? hourUnder(e) : null;
    if (pointed !== null || stripBand !== null) nothingHere = '';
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
    const strip = stripUnder(e);
    if (strip !== null) {
      // An hour on the strip chooses that hour, with the most common rules in it (the row then offers the others).
      if (!map || !map.bands[strip]) return;
      if (strip === chosenBand) {
        problem = '';
        return;
      }
      pick(bandDefaultZone(map, strip));
      return;
    }
    const u = under(e);
    if (!map || !u) return;
    if (u.hit?.zone) {
      // On land: that place's own zone, so its summer-time rules are the row's to start with.
      pick(u.hit.zone);
      return;
    }
    if (u.hit?.by === 'unzoned') {
      problem = '';
      pointed = null;
      nothingHere = 'unzoned';
      return;
    }
    // On the sea: the hour of the strip it is in.
    const band = bandAtX(map, u.x);
    if (band < 0) {
      problem = '';
      nothingHere = 'sea';
      return;
    }
    if (band !== chosenBand) pick(bandDefaultZone(map, band));
  }

  /** Where the keyboard starts: the chosen hour, else UTC's (the hour nearest UTC). */
  function kbStart(m: ZoneMapData): number {
    if (chosenBand >= 0) return chosenBand;
    let best = 0;
    m.bands.forEach((b, i) => {
      if (Math.abs(b.std) < Math.abs(m.bands[best].std)) best = i;
    });
    return best;
  }

  function onkeydown(e: KeyboardEvent) {
    if (!map) return;
    const m = map;
    const step = ({ ArrowLeft: -1, ArrowRight: 1 } as Record<string, number>)[e.key];
    if (step) {
      e.preventDefault();
      nothingHere = '';
      pointed = null;
      stripBand = null;
      // The first arrow starts on the chosen hour (or UTC's); each next one moves on, and stays at the edge.
      kb = kb === null ? kbStart(m) : Math.min(m.bands.length - 1, Math.max(0, kb + step));
      return;
    }
    if ((e.key === 'Enter' || e.key === ' ') && kb !== null) {
      e.preventDefault();
      // The chosen hour keeps the row's zone; any other starts on its most common rules.
      if (kb === chosenBand) pick(value);
      else pick(bandDefaultZone(m, kb));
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
    if (map && kb === null && chosenBand >= 0 && !byPointer) kb = chosenBand;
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
      aria-label="World map of time zones, coloured by hour. Left and Right arrow keys move between hours; Enter chooses one."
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
        <!-- The chosen hour's strip of the sea, then the pointed hour's (owner, 2026-11-26: a plain map with the time
             zone shaded as a band, as computers once showed it), under the land. -->
        {#each chosenStrips as [l, r], i (i)}
          <rect class="band-sea" x={l} y="0" width={r - l} height={map.height} data-testid="zone-map-chosen-strip" />
        {/each}
        {#each litStrips as [l, r], i (i)}
          <rect class="lit-sea" x={l} y="0" width={r - l} height={map.height} data-testid="zone-map-lit-strip" />
        {/each}
        <!-- The land, all one colour: no borders between countries or time zones. -->
        {#each map.shapes as z (z.zone)}
          <path class="zone" d={z.d} data-zone-area={z.zone} />
        {/each}
        {#if map.unzoned}
          <!-- Land no time zone covers (a sector of Antarctica): drawn as land; a click there says so. -->
          <path class="zone" d={map.unzoned.d} data-unzoned="" />
        {/if}
        <!-- The coast. -->
        <path class="borders" d={map.borders} data-testid="zone-map-borders" />
        <!-- The pointed hour's land, then the chosen hour's, drawn again over the rest: each area first with a wide
             edge, then filled over it, so only the edge round the hour's land shows, never one between its areas. -->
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
      <!-- The hours, west to east: pointing at one shades its time zone on the map, and a click chooses it. -->
      <div class="strip" aria-hidden="true" data-testid="zone-map-strip">
        <div class="cells">
          {#each map.bands as b, i (b.std)}
            <span
              class="cell"
              class:fraction={b.std % 60 !== 0}
              class:on={stripOn === i}
              class:chosen={chosenBand === i}
              data-band={i}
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
  /* The land, all one colour (Task 185: a plain map), each area edged in it so two areas meet with no seam. */
  .zone {
    fill: var(--bg-tertiary);
    fill-rule: evenodd;
    stroke: var(--bg-tertiary);
    stroke-width: 0.5px;
    vector-effect: non-scaling-stroke;
  }
  /* The coast. It BORROWS --scrollbar-thumb (HOPS has no map-border token; the owner asked for an existing one,
     2026-11-26): decoration, not held to 3:1. The shaded hour's edge carries the meaning. */
  .borders {
    fill: none;
    stroke: var(--scrollbar-thumb);
    stroke-width: 0.5px;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
    pointer-events: none;
  }
  /* The chosen hour's strip of the sea, and the pointed hour's, lighter (app.css --map-band-sea, --map-lit-sea). */
  .band-sea {
    fill: var(--map-band-sea);
    pointer-events: none;
  }
  .lit-sea {
    fill: var(--map-lit-sea);
    pointer-events: none;
  }
  /* The edge round the shaded hour's land: in the theme's text colour (3:1 or more on the land, the sea and both shades
     in every preset, settings-contrast.spec.ts), drawn 4 px wide under the land's fill, so 2 px shows outside it. */
  .edge {
    fill: none;
    stroke: var(--text-primary);
    stroke-width: 4px;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
    pointer-events: none;
  }
  /* The hour a click (or Enter) would choose: its land a lighter shade. */
  .zone.pointed {
    pointer-events: none;
    fill: var(--map-lit-land);
    stroke: var(--map-lit-land);
  }
  /* The chosen hour: its land in the brighter shade. */
  .zone.chosen {
    pointer-events: none;
    fill: var(--map-band-land);
    stroke: var(--map-band-land);
  }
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
    cursor: pointer;
    height: 0.75rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--scrollbar-thumb);
    border-left-width: 0;
  }
  .cell:first-child {
    border-left-width: 1px;
  }
  /* The chosen hour, shaded as on the map. */
  .cell.chosen {
    background: var(--map-band-land);
  }
  /* The hour pointed at (on the strip or the map), or the keyboard's: edged as the shaded land is. */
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
