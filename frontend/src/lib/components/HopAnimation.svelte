<script lang="ts">
  import { hopAnimationActive } from '$lib/stores/easterEggs';

  // The hop plants the rabbit eats: each is a bine with exactly three cones (HOPS 3.x has three),
  // drawn like the cones in the HOPS icon (static/hops-icon.svg). Widths as before.
  const plants = [48, 40, 52, 44, 48];
</script>

{#if $hopAnimationActive}
  <div class="hop-container" data-testid="hop-animation" aria-hidden="true">
    <!-- Shared drawings: the HOPS rabbit (as in the HOPS icon: white, pink inner ear, one ear
         folded) and the hop plant. Ids are prefixed so they can't clash with other inline SVGs. -->
    <svg class="hop-defs" width="0" height="0" focusable="false">
      <defs>
        <linearGradient id="hopanim-fur" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stop-color="#ffffff" />
          <stop offset="1" stop-color="#e8edf4" />
        </linearGradient>
        <linearGradient id="hopanim-cone" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stop-color="#86efac" />
          <stop offset=".55" stop-color="#34d399" />
          <stop offset="1" stop-color="#059669" />
        </linearGradient>
        <path id="hopanim-conepath" d="M0 -9.6 C 4.4 -9.6 6.3 -5 6 -0.4 C 5.7 4.4 3.2 8.4 0 10.8 C -3.2 8.4 -5.7 4.4 -6 -0.4 C -6.3 -5 -4.4 -9.6 0 -9.6 Z" />
        <clipPath id="hopanim-coneclip"><use href="#hopanim-conepath" /></clipPath>
        <g id="hopanim-hopcone">
          <use href="#hopanim-conepath" fill="url(#hopanim-cone)" />
          <g clip-path="url(#hopanim-coneclip)" fill="none" stroke="#047857" stroke-width="0.85" stroke-linecap="round" stroke-linejoin="round">
            <path d="M-5 -5.2 Q -5 -2.6 -2.5 -2.2 Q 0 -2.6 0 -5.2 Q 0 -2.6 2.5 -2.2 Q 5 -2.6 5 -5.2" />
            <path d="M-7.5 -0.6 Q -7.5 2 -5 2.4 Q -2.5 2 -2.5 -0.6 Q -2.5 2 0 2.4 Q 2.5 2 2.5 -0.6 Q 2.5 2 5 2.4 Q 7.5 2 7.5 -0.6" />
            <path d="M-5 4 Q -5 6.6 -2.5 7 Q 0 6.6 0 4 Q 0 6.6 2.5 7 Q 5 6.6 5 4" />
          </g>
          <path d="M-3.6 -6.8 Q -4.6 -3 -3.8 0.6" fill="none" stroke="#d1fae5" stroke-width="0.9" stroke-linecap="round" opacity=".8" />
          <use href="#hopanim-conepath" fill="none" stroke="#065f46" stroke-width="0.9" />
          <path d="M-2.4 -9.2 Q 0 -11.2 2.4 -9.2" fill="#065f46" />
        </g>
        <!-- A hop plant, 48 x 60: the bine, two leaves, and three cones -->
        <g id="hopanim-plant">
          <path d="M24 60 C 23 46 25 34 24 20" fill="none" stroke="#047857" stroke-width="2.4" stroke-linecap="round" />
          <path d="M24 45 C 27 39 34 37 40 38 C 39 44 33 48 24 46.5 Z" fill="#10b981" stroke="#065f46" stroke-width="1" stroke-linejoin="round" />
          <path d="M25 45.6 Q 32 42.4 38.4 39" fill="none" stroke="#065f46" stroke-width=".8" />
          <path d="M24 53 C 21 47 14 45 8 46 C 9 52 15 56 24 54.5 Z" fill="#10b981" stroke="#065f46" stroke-width="1" stroke-linejoin="round" />
          <path d="M23 53.6 Q 16 50.4 9.6 47" fill="none" stroke="#065f46" stroke-width=".8" />
          <path d="M6 12 C 14 6 34 6 42 12" fill="none" stroke="#065f46" stroke-width="2" stroke-linecap="round" />
          <path d="M24 20 V 8" stroke="#047857" stroke-width="2.4" stroke-linecap="round" />
          <path d="M11 9.6 V 13 M24 7.5 V 14 M37 9.6 V 13" stroke="#065f46" stroke-width="1.4" />
          <use class="hop-cone" href="#hopanim-hopcone" transform="translate(11 21) rotate(8) scale(.95)" />
          <use class="hop-cone" href="#hopanim-hopcone" transform="translate(24 25) scale(1.05)" />
          <use class="hop-cone" href="#hopanim-hopcone" transform="translate(37 21) rotate(-8) scale(.95)" />
        </g>
        <!-- The HOPS rabbit mid-hop, facing the way it hops -->
        <g id="hopanim-rabbit">
          <path d="M74 30 C 70 18 69 8 72 3 C 75 -1 79 2 79 8 C 79 15 78 23 79 30 Z" fill="#dbe3ee" />
          <path d="M44 63 C 36 69 26 74 14 76.5 C 7.5 77.8 7 85 13.5 85 C 26 84.6 40 79.6 52 70 Z" fill="url(#hopanim-fur)" stroke="#cbd5e1" stroke-width="1" />
          <circle cx="22" cy="52" r="8" fill="#ffffff" stroke="#cbd5e1" stroke-width="1" />
          <path d="M24 56 C 22 42 34 32 52 32 C 66 32 76 38 80 48 C 83 56 78 66 66 70 C 54 74 40 74 32 68 C 27 65 25 61 24 56 Z" fill="url(#hopanim-fur)" stroke="#cbd5e1" stroke-width="1" />
          <path d="M36 50 C 40 60 48 66 58 66" fill="none" stroke="#cbd5e1" stroke-width="1.6" stroke-linecap="round" />
          <path d="M72 61 C 78 67 84 71 91 73 C 96 74.4 96 80.4 91 80.4 C 82 80 73 75 65 68 Z" fill="url(#hopanim-fur)" stroke="#cbd5e1" stroke-width="1" />
          <path d="M66 66 C 70 72 75 76 81 79 C 85 81 83.6 86 79.6 85.4 C 72 84 65 78 60 72 Z" fill="#e8edf4" stroke="#cbd5e1" stroke-width="1" />
          <path d="M70 34 C 70 22 80 16 90 18 C 100 20 106 28 106 36 C 106 44 98 48 88 48 C 78 48 70 44 70 34 Z" fill="url(#hopanim-fur)" stroke="#cbd5e1" stroke-width="1" />
          <path d="M80 22 C 80 14 81 8 84 4 C 87 0 93 -1 96 3 C 98 6 97 10 94 12 C 92 13 90 12 89 10 C 88 14 87 18 87 22 Z" fill="url(#hopanim-fur)" stroke="#cbd5e1" stroke-width="1" />
          <path d="M82.4 21 C 82.4 15 83.2 10 85.4 6.6 L 88.4 9.4 C 87.2 13 86.4 17 86 21 Z" fill="#f9a8c0" />
          <path d="M86 5 C 89 2.6 93 2.4 95 4.6 C 93.6 4.4 91 4.8 88.6 7.6 Z" fill="#dbe3ee" />
          <circle cx="92" cy="31" r="2.8" fill="#1f2937" />
          <circle cx="93" cy="30" r="0.9" fill="#ffffff" />
          <ellipse cx="96" cy="39" rx="3" ry="1.8" fill="#f9a8c0" opacity=".6" />
          <path d="M103.6 34.4 Q 106 34.6 106.2 36.4 Q 104.8 37.6 103.2 36.8 Z" fill="#f472b6" />
          <path d="M104 38 Q 103 40.4 100.6 40" fill="none" stroke="#94a3b8" stroke-width="0.8" stroke-linecap="round" />
        </g>
      </defs>
    </svg>

    <!-- Hop plants that get eaten -->
    {#each plants as w, i (i)}
      <div class="hop-plant plant-{i + 1}">
        <svg viewBox="0 0 48 60" width={w} height={(w * 60) / 48}><use href="#hopanim-plant" /></svg>
      </div>
    {/each}

    <!-- The hopping HOPS rabbit -->
    <div class="hopper">
      <svg viewBox="3 -2 106 90" width="112" height="95"><use href="#hopanim-rabbit" /></svg>
    </div>
  </div>
{/if}

<style>
  .hop-container {
    position: fixed;
    top: 0;
    left: 0;
    width: 100%;
    height: 100%;
    pointer-events: none;
    z-index: var(--z-easter);
    overflow: hidden;
  }

  .hop-defs {
    position: absolute;
  }

  .hop-plant svg,
  .hopper svg {
    display: block;
    overflow: visible;
  }

  /* Hop plants scattered along the path */
  .hop-plant {
    position: absolute;
    bottom: 18%;
    filter: drop-shadow(1px 1px 2px rgba(0, 0, 0, 0.3));
    transform-origin: bottom center;
  }

  .plant-1 {
    left: 8%;
    animation: plant-eaten 3s ease-in-out forwards;
    animation-delay: 0s;
  }

  .plant-2 {
    left: 23%;
    animation: plant-eaten 3s ease-in-out forwards;
    animation-delay: 0s;
  }

  .plant-3 {
    left: 38%;
    animation: plant-eaten 3s ease-in-out forwards;
    animation-delay: 0s;
  }

  .plant-4 {
    left: 53%;
    animation: plant-eaten 3s ease-in-out forwards;
    animation-delay: 0s;
  }

  .plant-5 {
    left: 68%;
    animation: plant-eaten 3s ease-in-out forwards;
    animation-delay: 0s;
  }

  /* Plants get eaten as bunny passes by */
  @keyframes plant-eaten {
    0% {
      opacity: 1;
      transform: scale(1) rotate(-5deg);
    }
    /* Plant 1 eaten at 15% */
    14% {
      opacity: 1;
      transform: scale(1) rotate(-5deg);
    }
    17% {
      opacity: 0;
      transform: scale(0.3) rotate(20deg);
    }
    100% {
      opacity: 0;
      transform: scale(0) rotate(20deg);
    }
  }

  .plant-2 {
    animation-name: plant-eaten-2;
  }

  @keyframes plant-eaten-2 {
    0% {
      opacity: 1;
      transform: scale(1) rotate(3deg);
    }
    29% {
      opacity: 1;
      transform: scale(1) rotate(3deg);
    }
    32% {
      opacity: 0;
      transform: scale(0.3) rotate(-15deg);
    }
    100% {
      opacity: 0;
      transform: scale(0) rotate(-15deg);
    }
  }

  .plant-3 {
    animation-name: plant-eaten-3;
  }

  @keyframes plant-eaten-3 {
    0% {
      opacity: 1;
      transform: scale(1) rotate(-8deg);
    }
    44% {
      opacity: 1;
      transform: scale(1) rotate(-8deg);
    }
    47% {
      opacity: 0;
      transform: scale(0.3) rotate(25deg);
    }
    100% {
      opacity: 0;
      transform: scale(0) rotate(25deg);
    }
  }

  .plant-4 {
    animation-name: plant-eaten-4;
  }

  @keyframes plant-eaten-4 {
    0% {
      opacity: 1;
      transform: scale(1) rotate(6deg);
    }
    59% {
      opacity: 1;
      transform: scale(1) rotate(6deg);
    }
    62% {
      opacity: 0;
      transform: scale(0.3) rotate(-20deg);
    }
    100% {
      opacity: 0;
      transform: scale(0) rotate(-20deg);
    }
  }

  .plant-5 {
    animation-name: plant-eaten-5;
  }

  @keyframes plant-eaten-5 {
    0% {
      opacity: 1;
      transform: scale(1) rotate(-4deg);
    }
    74% {
      opacity: 1;
      transform: scale(1) rotate(-4deg);
    }
    77% {
      opacity: 0;
      transform: scale(0.3) rotate(18deg);
    }
    100% {
      opacity: 0;
      transform: scale(0) rotate(18deg);
    }
  }

  .hopper {
    position: absolute;
    bottom: 20%;
    left: -120px;
    filter: drop-shadow(3px 3px 6px rgba(0, 0, 0, 0.4));
    animation: hop-across 3s ease-in-out forwards;
  }

  @keyframes hop-across {
    0% {
      left: -120px;
      bottom: 20%;
      transform: scaleX(1);
    }
    10% {
      bottom: 35%;
      transform: scaleX(1) rotate(-10deg);
    }
    15% {
      left: 10%;
      bottom: 20%;
      transform: scaleX(1) rotate(0deg);
    }
    25% {
      bottom: 40%;
      transform: scaleX(1) rotate(-15deg);
    }
    30% {
      left: 25%;
      bottom: 20%;
      transform: scaleX(1) rotate(0deg);
    }
    40% {
      bottom: 45%;
      transform: scaleX(1) rotate(-10deg);
    }
    45% {
      left: 40%;
      bottom: 20%;
      transform: scaleX(1) rotate(0deg);
    }
    55% {
      bottom: 50%;
      transform: scaleX(1) rotate(-20deg);
    }
    60% {
      left: 55%;
      bottom: 20%;
      transform: scaleX(1) rotate(0deg);
    }
    70% {
      bottom: 45%;
      transform: scaleX(1) rotate(-15deg);
    }
    75% {
      left: 70%;
      bottom: 20%;
      transform: scaleX(1) rotate(0deg);
    }
    85% {
      bottom: 35%;
      transform: scaleX(1) rotate(-10deg);
    }
    90% {
      left: 85%;
      bottom: 20%;
      transform: scaleX(1) rotate(0deg);
    }
    100% {
      left: calc(100% + 120px);
      bottom: 20%;
      transform: scaleX(1) rotate(0deg);
    }
  }

  /* Reduced motion: nothing hops and nothing is eaten. The rabbit sits still beside its plants for
     about 2 s, fading in and then out (well within the 3 s the easter egg lasts). */
  @media (prefers-reduced-motion: reduce) {
    .hop-container .hop-plant,
    .hop-container .hopper {
      opacity: 0;
      transform: none;
      animation: hop-still 2s ease-in-out forwards;
    }

    .hop-container .hopper {
      left: 80%;
      bottom: 18%;
    }
  }

  @keyframes hop-still {
    0% {
      opacity: 0;
    }
    20% {
      opacity: 1;
    }
    80% {
      opacity: 1;
    }
    100% {
      opacity: 0;
    }
  }
</style>
