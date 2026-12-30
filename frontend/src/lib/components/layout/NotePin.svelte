<script lang="ts">
  /**
   * A Pinned note's pin (Task 111), drawn inside NoteShape's SVG: a Push pin, Round pin, Flat pin or Thumbtack
   * (notePins.pinPieces), placed where noteShapePaths puts it, leaning to the right, with a short silver
   * needle and a soft shadow on the note. Its shading comes from its colour (pinShades) or, for a
   * thumbtack, its metal. Gradients only: no images, no filters, no animation.
   */
  import type { NotePin, PinMetal } from '#lib/types/layout.ts';
  import { metalShades, pinPieces, pinShades } from '#lib/layout/notePins.ts';

  interface Props {
    kind: NotePin;
    /** Push, round and flat pins: the pin's colour (#rgb or #rrggbb). */
    colour: string;
    /** A thumbtack's metal. */
    metal: PinMetal;
    x: number;
    y: number;
    scale: number;
    angle: number;
    shadow: { cx: number; cy: number; rx: number; ry: number; angle: number };
  }
  let { kind, colour, metal, x, y, scale, angle, shadow }: Props = $props();

  // Unique gradient names for this pin (several notes share the page).
  const uid = $props.id();
  const id = (part: string) => `pin-${uid}-${part}`;
  const shades = $derived(kind === 'tack' ? metalShades(metal) : pinShades(colour));
  const pieces = $derived(pinPieces(kind));
  // A thin outline about 0.8 px wide at any size.
  const stroke = $derived(Math.max(0.25, 0.8 / (scale > 0 ? scale : 1)));
  const fillOf = (role: string) =>
    role === 'needle' ? `url(#${id('needle')})`
      : role === 'side' ? `url(#${id('side')})`
        : role === 'face' ? `url(#${id('face')})`
          : role === 'ball' ? `url(#${id('ball')})`
            : role === 'shine' ? 'rgba(255, 255, 255, 0.75)'
              : 'none';
</script>

<g class="note-pin" data-pin={kind} data-pin-colour={kind === 'tack' ? metal : shades.base}>
  <defs>
    <radialGradient id={id('shadow')}>
      <stop offset="0" stop-color="#000" stop-opacity="0.34" />
      <stop offset="0.55" stop-color="#000" stop-opacity="0.16" />
      <stop offset="1" stop-color="#000" stop-opacity="0" />
    </radialGradient>
    <!-- In the pin's own frame: lit from its left. -->
    <linearGradient id={id('side')} gradientUnits="userSpaceOnUse" x1="-6.6" y1="0" x2="6.6" y2="0">
      <stop offset="0" stop-color={shades.light} />
      <stop offset="0.3" stop-color={shades.base} />
      <stop offset="0.65" stop-color={shades.base} />
      <stop offset="1" stop-color={shades.dark} />
    </linearGradient>
    <linearGradient id={id('face')} gradientUnits="userSpaceOnUse" x1="-6.6" y1="0" x2="6.6" y2="0">
      <stop offset="0" stop-color={shades.light} />
      <stop offset="0.45" stop-color={shades.base} />
      <stop offset="1" stop-color={shades.base} />
    </linearGradient>
    <radialGradient id={id('ball')} cx="0.42" cy="0.42" r="0.68" fx="0.28" fy="0.34">
      <stop offset="0" stop-color={shades.light} />
      <stop offset="0.5" stop-color={shades.base} />
      <stop offset="1" stop-color={shades.dark} />
    </radialGradient>
    <linearGradient id={id('needle')} gradientUnits="userSpaceOnUse" x1="-0.6" y1="0" x2="0.6" y2="0">
      <stop offset="0" stop-color="#f1f5f9" />
      <stop offset="0.45" stop-color="#cbd5e1" />
      <stop offset="1" stop-color="#64748b" />
    </linearGradient>
  </defs>
  <ellipse class="pin-shadow" cx={shadow.cx} cy={shadow.cy} rx={shadow.rx} ry={shadow.ry}
    transform="rotate({shadow.angle} {shadow.cx} {shadow.cy})" fill="url(#{id('shadow')})" />
  <g transform="translate({x} {y}) rotate({angle}) scale({scale})">
    {#each pieces as p, i (i)}
      <path class="pin-{p.role}" d={p.d} fill={fillOf(p.role)}
        stroke={p.role === 'shine' ? 'none' : p.role === 'rim' ? shades.rim : p.role === 'needle' ? '#475569' : shades.edge}
        stroke-width={p.role === 'rim' ? stroke * 0.8 : p.role === 'needle' ? stroke * 0.5 : stroke}
        stroke-linejoin="round" />
    {/each}
  </g>
</g>
