<script lang="ts">
  /**
   * The world map under Settings › Global settings › Time zone (Tasks 175, 176, 182 and 185), always shown: the row's
   * one way to choose a time zone. Clean and simple (owner, 2026-11-26: "clean simple timezones, no fuss, no strange
   * shapes"; the old computers' picture): Mercator's map from 80°N to 58°S, the land one flat colour (Natural Earth
   * 1:110m) with a thin outline (and a soft halo in the dark theme), a thin line down the sea at each hour's edge, the
   * hours along the bottom, and ONE shaded band for the chosen hour: its column, and all the land on that standard hour
   * in the accent's tint (lighter than the land in the dark theme, darker in the light). Pointing at an hour (on the map, land or sea, or its cell along the bottom) shades it the same way in a quieter
   * grey (owner, 2026-11-26: "there will be hover effects - like there are on that page"); a click chooses.
   *
   * A click on land picks that place's own zone (so its summer time); on the sea, the hour of the strip it is in, with
   * that hour's most common rules. The row's tick box under the map then changes the summer time. Left and Right move
   * the choice to the next hour west or east. Save, Discard and Reset to default on the row work as they always have.
   * Nothing on it names a city or a zone: only hours.
   *
   * The map's data is loaded when Settings › Global settings shows the row (never on a dashboard), from HOPS
   * itself.
   */
  import { onMount, type Snippet } from 'svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { errorReasonInline } from '#lib/utils/errors.ts';
  import {
    bandAtX,
    chooseHour as chooseHourZone,
    whyNotZone,
    offsetText,
    zoneHoursOf,
    hourTimeText,
    hourTimeSaid,
    bandIndexOf,
    bandStrips,
    bandZones,
    hitAt,
    loadedZoneMap,
    loadZoneMap,
    loadZoneHours,
    type ZoneMapData
  } from '#lib/settings/zoneMap.ts';
  import { dateStyle, hopsMinute } from '#lib/utils/dateTime.ts';
  import { hoverCardAtPointer } from '#lib/utils/hoverCard.ts';

  interface Props {
    /** The row's zone now: its unsaved pick, else the saved one (its hour is shaded on the map). */
    value: string;
    /** Every zone HOPS accepts (the row's list): a place whose zone isn't in it can't be picked. */
    zones: readonly string[];
    /** A zone was picked: it becomes the row's (unsaved until Save). */
    onpick: (zone: string) => void;
    /** The map's own id. */
    id: string;
    /** Loads the map's data (tests pass their own). */
    load?: () => Promise<ZoneMapData>;
    /** Loads the hours alone, for the narrow drop-down (tests pass their own). */
    loadHours?: () => Promise<ZoneMapData>;
    /** What goes under the map, above its credit: the row's summer-time tick box. */
    below?: Snippet;
    /** Told whether the row shows a drop-down of the hours as its value: the map too narrow to draw, or no map to draw. */
    onmode?: (narrow: boolean) => void;
    /** An arrow key chose an hour: the time words pointing at it shows, without the hour ("14:02 there now"), for the row's
     *  read-out (Task 191; '' while HOPS hasn't said its time). */
    onsay?: (words: string) => void;
  }

  let { value, zones, onpick, id, load = loadZoneMap, loadHours = loadZoneHours, below, onmode, onsay }: Props = $props();

  /** The hours with a cell along the bottom, west to east: -11 … +12, each under its own column (+12's cell is the half
   *  at the right edge, with no word: its word sits above it, a whole cell wide; the half of its column at the left edge
   *  has no cell); +13 and +14 are written above -11 and -10, whose longitudes they share. */
  const ROW = Array.from({ length: 24 }, (_, i) => i - 11);
  /** The lines down the sea at each hour's edge: 7.5° either side of each hour's middle (every 15°). */
  const EDGES = Array.from({ length: 24 }, (_, i) => -172.5 + i * 15);
  const pct = (lon: number) => `${((lon + 180) / 360) * 100}%`;
  const span = (from: number, to: number) => `${((to - from) / 360) * 100}%`;
  const hourWord = (h: number) => (h === 0 ? 'UTC' : h > 0 ? `+${h}` : String(h));

  let map = $state<ZoneMapData | null>(null);
  let loadError = $state('');
  let loading = $state(true);

  /**
   * Narrow (owner, 2026-11-27: "on narrow screens display a drop down picker of timezones rather than the image"): the
   * map is drawn only where each whole hour's cell along its bottom is as wide as the widest hour word needs (measured
   * in the hour words' own font, at the text size in use) plus 1 px, and never under 24 px (R10). Owner, 2026-11-27
   * (review 3): "Map from about 1000 px … 1024 px laptops see the map. Labels still never overlap." At the usual text
   * size the widest word, "UTC", measures 26.7 px, so the map needs 24 × 27.7 = 665 px: a window of about 1018 px.
   * Decided on the map's own measured width (not a screen-width query: R11 keeps one edit width).
   */
  let rootEl = $state<HTMLElement | null>(null);
  let width = $state(0);
  /** The px each whole hour's cell needs, measured once the box is measured (and again when the text size changes). */
  let cellNeed = $state(24);
  const WORDS = ['UTC', '+13', '+14', ...Array.from({ length: 23 }, (_, i) => (i - 11 === 0 ? 'UTC' : i - 11 > 0 ? `+${i - 11}` : String(i - 11)))];
  /** An unseen hour cell, always there (the row itself isn't, in drop-down mode): the hour words' own font is read from
   *  it, so the need follows the cells' style, never a copy of its size (branch review W7). */
  let hourProbe = $state<HTMLElement | null>(null);
  function measureNeed(): number {
    const rem = parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
    const ctx = document.createElement('canvas').getContext?.('2d');
    let widest = 1.67 * rem; // "UTC" at the usual text size where the browser can't measure (tests)
    if (ctx && hourProbe) {
      const f = getComputedStyle(hourProbe);
      ctx.font = `${f.fontStyle} ${f.fontWeight} ${f.fontSize} ${f.fontFamily}`;
      widest = Math.max(...WORDS.map((w) => ctx.measureText(w).width));
    }
    return Math.max(24, Math.ceil(widest + 1));
  }
  $effect(() => {
    const el = rootEl;
    if (!el || !hourProbe) return;
    const measure = () => {
      width = el.clientWidth;
      cellNeed = measureNeed();
    };
    measure();
    if (typeof ResizeObserver !== 'undefined') {
      const ro = new ResizeObserver(measure);
      ro.observe(el);
      return () => ro.disconnect();
    }
    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  });
  const rem = () => parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
  /** The map's own width: the box's, less its 1rem padding each side. 0 while unmeasured (then the map is drawn). */
  const narrow = $derived(width > 0 && (width - 2 * rem()) / 24 < cellNeed);
  /** The drop-down is shown, not the map: too narrow, or the data loaded has no map to draw (review 4, finding 2: the
   *  page is told so, never left with neither map nor drop-down). */
  const listed = $derived(narrow || (!!map && !map.drawn));
  $effect(() => onmode?.(listed));

  /** What is asked for: the whole map, or (narrow) the hours alone; the map's shapes and land load only when it is
   *  drawn (tenet 4). */
  let asked: 'map' | 'hours' | null = null;
  /** Each load's number: only the latest one's answer counts, so an older answer landing last (the hours alone, after
   *  the window was widened) never stands in for the newer one (review 4, finding 2; R3). */
  let latest = 0;
  async function fetchData(want: 'map' | 'hours') {
    const mine = ++latest;
    asked = want;
    loading = true;
    loadError = '';
    // The row reads the map's data too: cleared first, so an old copy never stands in for a failed load.
    loadedZoneMap.set(null);
    try {
      const loaded = await (want === 'map' ? load() : loadHours());
      if (mine !== latest) return;
      map = loaded;
      loadedZoneMap.set(loaded);
    } catch (e) {
      if (mine !== latest) return;
      map = null;
      loadError = errorReasonInline(e);
    } finally {
      if (mine === latest) loading = false;
    }
  }
  $effect(() => {
    if (!rootEl) return;
    const want = narrow ? 'hours' : 'map';
    // Already here: the hours (narrow) come with the map too; the map needs its own load.
    if (want === 'hours' ? asked !== null : asked === 'map') return;
    void fetchData(want);
  });
  const retry = () => fetchData(narrow ? 'hours' : 'map');
  onMount(() => () => loadedZoneMap.set(null));

  const known = $derived(new Set(zones));
  /** Each zone's area (its outline), by zone name. */
  const areaOf = $derived(new Map(map ? map.shapes.map((z) => [z.zone, z]) : []));
  /** Each zone's hour band, by zone name: worked out once a load. */
  const bandOf = $derived.by(() => {
    const out = new Map<string, number>();
    map?.bands.forEach((b, i) => b.groups.forEach((g) => g.zones.forEach((z) => out.set(z, i))));
    return out;
  });
  /** Why a zone can't be picked on the map, or '' when it can (asked on a click only). Never names the zone. */
  const whyNot = (zone: string) => whyNotZone(zone, known, false);

  /** The chosen hour: the row's zone's (UTC is the UTC hour); -1 when it has none. */
  const chosenBand = $derived(map && value ? bandIndexOf(map, value) : -1);
  /** Its land (every area on that standard hour) and its strip of the sea: the one shaded band. */
  const chosenAreas = $derived(map && chosenBand >= 0 ? bandZones(map, chosenBand).flatMap((z) => areaOf.get(z) ?? []) : []);
  const chosenStrips = $derived(map && chosenBand >= 0 ? bandStrips(map, map.bands[chosenBand].std) : []);

  /** The hour under the pointer (its place among the bands), on the map or along the bottom; null when none. */
  let pointed = $state<number | null>(null);
  /** Its column and its land, shaded grey, unless it is the chosen hour. */
  const litBand = $derived(pointed !== null && pointed !== chosenBand ? pointed : null);
  const litAreas = $derived(map && litBand !== null ? bandZones(map, litBand).flatMap((z) => areaOf.get(z) ?? []) : []);
  const litStrips = $derived(map && litBand !== null ? bandStrips(map, map.bands[litBand].std) : []);
  const pointedStd = $derived(map && pointed !== null ? (map.bands[pointed]?.std ?? null) : null);
  /** What pointing at an hour says (Task 191, owner 2026-11-27): HOPS's usual hover label by the pointer, with the hour's
   *  time now on HOPS's clock, moving on at each minute's turn ("UTC+1 · 14:02"; both times when some of its places are on
   *  summer time); the hour alone while HOPS hasn't said its time. Nothing when no hour is pointed at. */
  const pointedWords = $derived(map && pointed !== null ? hourTimeText(map, pointed, $hopsMinute, $dateStyle) : '');

  /** The row's zone shades nothing (review 1, finding 9): its hour has no place on the map (UTC-12), or nobody here
   *  knows it; said under the map, never left blank. */
  const unshaded = $derived.by(() => {
    if (!map || !value || chosenBand >= 0) return '';
    const h = zoneHoursOf(value, map);
    if (listed)
      return h ? `${offsetText(h.std)} isn't an hour in the list, so none is chosen.` : "The time zone in use isn't one in the list, so none is chosen.";
    return h ? `${offsetText(h.std)} isn't an hour on the map, so nothing is shaded.` : "The time zone in use isn't one on the map, so nothing is shaded.";
  });

  /** A click on the map that picked nothing or can't be picked, said under it (the page says the drop-down's). */
  let problem = $state('');

  let svgEl = $state<SVGSVGElement | null>(null);
  /** Where a click is, in the map's units, and what is there (null: off the map). */
  function under(e: MouseEvent) {
    if (!map || !svgEl) return null;
    const r = svgEl.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return null;
    const x = ((e.clientX - r.left) * map.width) / r.width;
    const y = ((e.clientY - r.top) * map.height) / r.height;
    if (x < 0 || x > map.width || y < 0 || y > map.height) return null;
    return { hit: hitAt(map, x, y), x };
  }

  /** The hour a place on the map is in: its land's; on the sea, the strip's; null off the map. */
  function hourUnder(e: MouseEvent): number | null {
    const u = under(e);
    if (!u || !map) return null;
    if (u.hit?.zone) return bandOf.get(u.hit.zone) ?? null;
    const b = bandAtX(map, u.x);
    return b < 0 ? null : b;
  }
  function onpointermove(e: PointerEvent) {
    pointed = hourUnder(e);
  }
  function onpointerleave() {
    pointed = null;
  }
  /** Pointing at an hour along the bottom. */
  function pointHour(std: number | null) {
    pointed = map && std !== null ? map.bands.findIndex((b) => b.std === std) : null;
    if (pointed === -1) pointed = null;
  }

  /** Choose an hour (from the sea, the hours along the bottom or the keyboard): its most common rules, through a place
   *  on the map that may stand for it; said, and nothing chosen, when no place on the map keeps that hour. */
  function pickHour(band: number): boolean {
    if (!map) return false;
    const r = chooseHourZone(map, band, known, false);
    if ('problem' in r) {
      problem = r.problem;
      return false;
    }
    return pick(r.zone);
  }

  /** Picks a zone (true), or says why it can't be picked (false). */
  function pick(zone: string): boolean {
    const why = whyNot(zone);
    problem = why;
    if (!why) onpick(zone);
    return !why;
  }
  /** An arrow key chose an hour: the row's read-out is given the time words pointing at it shows, "15:02 there now" (no
   *  hour, no dot: the read-out has already said the hour; review 1, finding 6); '' while HOPS hasn't said its time. */
  function keyPick(band: number) {
    if (pickHour(band) && map) onsay?.(hourTimeSaid(map, band, $hopsMinute, $dateStyle));
  }

  function onclick(e: MouseEvent) {
    const u = under(e);
    if (!map || !u) return;
    if (u.hit?.zone) {
      // On land: that place's own zone, so its summer-time rules are the row's to start with.
      pick(u.hit.zone);
      return;
    }
    // On the sea: the hour of the strip it is in.
    const band = bandAtX(map, u.x);
    if (band < 0) {
      problem = 'No time zone covers that part of the sea, so nothing was chosen. Click somewhere else.';
      return;
    }
    problem = '';
    if (band !== chosenBand) pickHour(band);
  }

  /** A click on an hour along the bottom (or on +13 or +14 above): that hour, with its most common rules. */
  function chooseHour(std: number) {
    if (!map) return;
    const band = map.bands.findIndex((b) => b.std === std);
    if (band < 0 || band === chosenBand) return;
    pickHour(band);
  }
  const chosenStd = $derived(map && chosenBand >= 0 ? map.bands[chosenBand].std : null);
  /** Whether an hour is in use (some zone keeps it) and so can be chosen. */
  const inUse = (std: number) => !!map?.bands.some((b) => b.std === std);

  /** Left and Right: the next hour west or east, chosen at once (with its most common rules), as a list's arrow keys
   *  do; from no hour, UTC. The row's label and its read-out say the hour. With Alt, Ctrl or Command held the key is the
   *  browser's own (Alt+Left is Back). */
  function onkeydown(e: KeyboardEvent) {
    if (!map || e.altKey || e.ctrlKey || e.metaKey) return;
    const step = ({ ArrowLeft: -1, ArrowRight: 1 } as Record<string, number>)[e.key];
    if (!step) return;
    e.preventDefault();
    let from = chosenBand;
    if (from < 0) {
      from = 0;
      map.bands.forEach((b, i) => {
        if (Math.abs(b.std) < Math.abs(map!.bands[from].std)) from = i;
      });
      keyPick(from);
      return;
    }
    const to = Math.min(map.bands.length - 1, Math.max(0, from + step));
    if (to !== from) keyPick(to);
  }
</script>

<div class="zone-map" {id} data-testid="zone-map" data-cell-need={cellNeed} style:--cell-need={`${cellNeed}px`} bind:this={rootEl}>
  <!-- The unseen hour cell measureNeed reads the hour words' font from: no size, no text, never seen or read out. -->
  <div class="hour-probe" aria-hidden="true"><span class="hour" bind:this={hourProbe}></span></div>
  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError || !map}
    <LoadError what={narrow ? 'the list of time zones' : 'the map'} error={loadError} note="Until it loads, the time zone stays as saved." onretry={retry} />
  {:else if listed}
    <!-- Narrow (owner, 2026-11-27): no map; the row shows a drop-down of the hours as its value (the page draws it),
         and the lines under it stay. No map data is drawn, so no credit. -->
    {#if unshaded}
      <p class="hint unshaded" data-testid="zone-map-unshaded">{unshaded}</p>
    {/if}
    {@render below?.()}
  {:else}
    <!-- The map takes clicks and the Left and Right keys; the row's label says the hour chosen, and is read out when it
         changes. role="application" is an interactive widget that handles its own keys; Svelte's a11y list doesn't
         know it. -->
    <!-- The map and its hours: pointing at an hour on either shows HOPS's hover label by the pointer, with the time there
         (Task 191). The hour is its place: put away (Escape, a click, a scroll), it stays away on that hour, even at a new
         minute, until the pointer moves to another hour or leaves (review 1, finding 2). -->
    <div class="pointing" use:hoverCardAtPointer={pointedWords ? { name: pointedWords, place: pointed ?? undefined } : null}>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <div
      class="frame"
      role="application"
      tabindex="0"
      aria-label="World map of time zones. Click your time zone, or press the Left and Right arrow keys to choose the next hour west or east."
      {onclick}
      {onkeydown}
      {onpointermove}
      {onpointerleave}
      data-testid="zone-map-frame"
    >
      <svg bind:this={svgEl} viewBox={`0 0 ${map.width} ${map.height}`} aria-hidden="true" focusable="false">
        <defs>
          <!-- The tinted land is kept to the land drawn, its thin outline included, so a tinted hour has no edge at all:
               no outline, no halo, no seam (owner, 2026-11-26). -->
          <mask id={`${id}-land-mask`} maskUnits="userSpaceOnUse" x="0" y="0" width={map.width} height={map.height}>
            <path class="mask-land" d={map.land} />
          </mask>
        </defs>
        <!-- The soft halo round the land, under everything, so a shaded column covers it. -->
        <path class="halo" d={map.land} />
        <!-- The chosen hour's column, and the pointed hour's in grey, full height. -->
        {#each chosenStrips as [l, r], i (i)}
          <rect class="band-sea" x={l} y="0" width={r - l} height={map.height} data-testid="zone-map-chosen-strip" />
        {/each}
        {#each litStrips as [l, r], i (i)}
          <rect class="lit-sea" x={l} y="0" width={r - l} height={map.height} data-testid="zone-map-lit-strip" />
        {/each}
        <!-- A thin line down the sea at each hour's edge. -->
        <path class="hour-lines" d={EDGES.map((lon) => `M${((lon + 180) * map!.width) / 360} 0V${map!.height}`).join('')} data-testid="zone-map-hour-lines" />
        <!-- The land: one flat colour, with a thin outline. -->
        <path class="land" d={map.land} data-testid="zone-map-land" />
        <!-- The pointed hour's land, then the chosen hour's: one tint each, over the land and its outline. -->
        <g mask={`url(#${id}-land-mask)`} data-testid="zone-map-lit">
          {#each litAreas as z (z.zone)}
            <path class="lit-land" d={z.d} data-pointed-area={z.zone} />
          {/each}
        </g>
        <g mask={`url(#${id}-land-mask)`} data-testid="zone-map-chosen">
          {#each chosenAreas as z (z.zone)}
            <path class="band-land" d={z.d} data-chosen-area={z.zone} />
          {/each}
        </g>
      </svg>
    </div>
    <!-- The hours along the bottom, each under its own column; a click on one chooses it. A screen reader uses the map's
         arrow keys instead (the same choices), so the row is hidden from it. -->
    <div class="hours" aria-hidden="true" data-testid="zone-map-hours">
      {#each ROW as h (h)}
        {@const std = h * 60}
        {@const left = Math.max(-180, h * 15 - 7.5)}
        {@const right = Math.min(180, h * 15 + 7.5)}
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <span
          class="hour"
          class:chosen={chosenStd === std}
          class:on={pointedStd === std && chosenStd !== std}
          class:unused={!inUse(std)}
          class:half={h === 12}
          style:left={pct(left)}
          style:width={span(left, right)}
          data-std={std}
          onclick={() => chooseHour(std)}
          onpointerenter={() => pointHour(inUse(std) ? std : null)}
          onpointerleave={() => pointHour(null)}
        >{#if h === -11 || h === -10}<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions --><span
            class="above"
            class:chosen={chosenStd === (h + 24) * 60}
            class:on={pointedStd === (h + 24) * 60 && chosenStd !== (h + 24) * 60}
            data-std={(h + 24) * 60}
            onpointerenter={() => pointHour((h + 24) * 60)}
            onpointerleave={() => pointHour(std)}
            onclick={(e) => {
              e.stopPropagation();
              chooseHour((h + 24) * 60);
            }}>+{h + 24}</span
          >{/if}{h === 12 ? '' : hourWord(h)}</span>
      {/each}
      <!-- +12's word, above its half cell at the right edge: a target as wide as a whole cell (at least 24 px), inside
           the row (review 3, finding 3); the half cell under it is only its mark. -->
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <span
        class="above twelve"
        class:chosen={chosenStd === 720}
        class:on={pointedStd === 720 && chosenStd !== 720}
        style:width={`${cellNeed}px`}
        data-std="720"
        onpointerenter={() => pointHour(720)}
        onpointerleave={() => pointHour(null)}
        onclick={() => chooseHour(720)}>+12</span
      >
    </div>
    </div>
    {#if unshaded}
      <p class="hint unshaded" data-testid="zone-map-unshaded">{unshaded}</p>
    {/if}
    {#if problem}
      <p class="field-error" role="alert" data-testid="zone-map-problem">{problem}</p>
    {/if}
    {@render below?.()}
    <p class="credit" data-testid="zone-map-credit">Map: © OpenStreetMap contributors (ODbL)</p>
  {/if}
</div>

<style>
  .zone-map {
    padding: 0.5rem 1rem 0.25rem;
    /* On a wide window the map stops growing (owner 2026-12-04: at full width it was too large): about two thirds of
       a 1920 px window's row. Its hours line up with it, as the box itself is what is measured. Never so small that
       the hour words don't fit while the window has room (bigger text): then it is as wide as they need, and the
       drop-down still comes only when the window itself is too narrow. */
    max-width: max(60rem, calc(24 * var(--cell-need, 0px) + 2rem + 2px));
    box-sizing: border-box;
  }
  .hour-probe {
    position: relative;
    height: 0;
    overflow: hidden;
    visibility: hidden;
    pointer-events: none;
  }

  /* The sea is the page's own background; the frame round it is edged in the theme's border colour. */
  .frame {
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-primary);
    overflow: hidden;
    cursor: pointer;
    line-height: 0;
    /* A tap on a touch screen picks; it never zooms the page. */
    touch-action: manipulation;
  }
  .frame:focus-visible {
    outline: 2px solid var(--accent-solid);
    outline-offset: 2px;
  }
  /* The hours along the bottom: one plain cell an hour, under its own column; the chosen one filled as its column is. */
  /* Each cell, and +13 and +14 above, 1.5rem (24 px) tall: R10's targets (review 1, finding 5). */
  .hours {
    position: relative;
    height: 3rem;
    margin-top: 0.25rem;
    line-height: normal;
    border-top: 1px solid var(--border);
  }
  .hour {
    position: absolute;
    bottom: 0;
    height: 1.5rem;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
    white-space: nowrap;
    cursor: pointer;
    border-left: 1px solid var(--border);
  }
  .hour.unused {
    cursor: default;
  }
  .hour.on,
  .above.on {
    background: var(--map-lit-sea);
    color: var(--text-primary);
  }
  /* The chosen hour's cell: the accent, with the words in the colour for things on it (4.5:1 in every preset). */
  .hour.chosen,
  .above.chosen {
    background: var(--accent-solid);
    color: var(--on-accent);
  }
  /* +13 and +14, above -11 and -10 (their longitudes are the same). */
  .above {
    position: absolute;
    bottom: 1.5rem;
    left: 0;
    right: 0;
    height: 1.5rem;
    display: flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
  }
  /* +12's word: at the row's right edge, above its half cell (its width set in the markup: a whole cell's). */
  .above.twelve {
    left: auto;
    right: 0;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }
  /* +12's half cell: only its mark (filled or marked as +12's word is); the word above is the target. */
  .hour.half {
    pointer-events: none;
  }
  .unshaded {
    margin: 0.5rem 0 0;
  }
  /* The licence's credit: one short line, small and grey, at the very bottom. */
  .credit {
    margin: 0.5rem 0 0;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }
  svg {
    display: block;
    width: 100%;
    height: auto;
  }
  /* A thin line down the sea at each hour's edge (it BORROWS --border: HOPS has no map-line token; decoration). */
  .hour-lines {
    fill: none;
    stroke: var(--border);
    stroke-width: 1px;
    vector-effect: non-scaling-stroke;
  }
  /* A soft halo round the land (app.css --map-halo), under it. */
  /* The tinted land's mask: the land and its outline (a little wider than the outline drawn). */
  .mask-land {
    fill: white;
    stroke: white;
    stroke-width: 2px;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
  }
  .halo {
    fill: none;
    stroke: var(--map-halo);
    stroke-width: 5px;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
  }
  /* The land: one flat colour, with a thin outline a shade darker (app.css --map-coast). */
  .land {
    fill: var(--bg-tertiary);
    fill-rule: evenodd;
    stroke: var(--map-coast);
    stroke-width: 1px;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
  }
  /* The chosen hour's column (app.css --map-band-sea). */
  .band-sea {
    fill: var(--map-band-sea);
  }
  /* The pointed hour: its column a neutral grey, its land a shade of the land colour (app.css --map-lit-sea,
     --map-lit-land); quieter than the chosen hour. */
  .lit-sea {
    fill: var(--map-lit-sea);
  }
  .lit-land {
    fill: var(--map-lit-land);
    fill-rule: evenodd;
    stroke: var(--map-lit-land);
    stroke-width: 5px;
    vector-effect: non-scaling-stroke;
  }
  /* The chosen hour's land (app.css --map-band-land: lighter than the land in the dark theme, darker in the light),
     edged 5 px in its own colour so its areas meet with no seam and it reaches the simpler coast drawn (kept to the land
     by its mask). The pointed hour's land, above, is drawn the same way. */
  .band-land {
    fill: var(--map-band-land);
    fill-rule: evenodd;
    stroke: var(--map-band-land);
    stroke-width: 5px;
    vector-effect: non-scaling-stroke;
  }
</style>
