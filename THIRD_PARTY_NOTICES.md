# Third-party notices

HOPS is MIT licensed (see [LICENSE](LICENSE)). It ships with the following
third-party software, icon sets, background photos and data, each under its own
licence.

<!-- software: start (written by scripts/build-licences.sh; don't change it by hand) -->
## Software built into HOPS

HOPS and the HOPS helper are built from the open-source software below. A few
pieces are only in HOPS for some systems (Linux, macOS or Windows). Each piece's
own licence text is in the licence texts HOPS carries: the Dashboard Icons
paragraph, under the icon sets below, says where to find them.

In HOPS:

| Software | Version | Licence | Copyright |
|----------|---------|---------|-----------|
| Go | 1.27.5 | BSD 3-Clause License | Copyright 2009 The Go Authors. |
| github.com/dustin/go-humanize | v1.0.1 | MIT License | Copyright (c) 2005-2008  Dustin Sallings <dustin@spy.net> |
| github.com/google/uuid | v1.6.0 | BSD 3-Clause License | Copyright (c) 2009,2014 Google Inc. All rights reserved. |
| github.com/mattn/go-isatty | v0.0.20 | MIT License | Copyright (c) Yasuhiro MATSUMOTO <mattn.jp@gmail.com> |
| github.com/ncruces/go-strftime | v1.0.0 | MIT License | Copyright (c) 2022 Nuno Cruces |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | BSD 3-Clause License | Copyright (c) 2012 The Go Authors. All rights reserved. |
| golang.org/x/crypto | v0.60.0 | BSD 3-Clause License | Copyright 2009 The Go Authors. |
| golang.org/x/exp | v0.0.0-20251023183803-a4bb9ffd2546 | BSD 3-Clause License | Copyright 2009 The Go Authors. |
| golang.org/x/image | v0.47.0 | BSD 3-Clause License | Copyright 2009 The Go Authors. |
| golang.org/x/net | v0.64.0 | BSD 3-Clause License | Copyright 2009 The Go Authors. |
| golang.org/x/sys | v0.50.0 | BSD 3-Clause License | Copyright 2009 The Go Authors. |
| gopkg.in/yaml.v3 | v3.0.1 | MIT License, Apache License 2.0 | Copyright (c) 2006-2010 Kirill Simonov; Copyright (c) 2006-2011 Kirill Simonov; Copyright (c) 2011-2019 Canonical Ltd |
| modernc.org/libc | v1.67.6 | BSD 3-Clause License, MIT License | Copyright (c) 2017 The Libc Authors. All rights reserved. |
| modernc.org/mathutil | v1.7.1 | BSD 3-Clause License | Copyright (c) 2014 The mathutil Authors. All rights reserved. |
| modernc.org/memory | v1.11.0 | BSD 3-Clause License | Copyright (c) 2017 The Memory Authors. All rights reserved. |
| modernc.org/sqlite | v1.46.1 | BSD 3-Clause License, public domain | Copyright (c) 2017 The Sqlite Authors. All rights reserved. |
| @iconify/svelte | 5.1.0 | MIT License | Copyright (c) 2020-PRESENT Vjacheslav Trushkin |
| @sveltejs/kit | 3.7.0 | MIT License | Copyright (c) 2020 [these people](https://github.com/sveltejs/kit/graphs/contributors) |
| clsx | 2.1.1 | MIT License | Copyright (c) Luke Edwards <luke.edwards05@gmail.com> (lukeed.com) |
| devalue | 6.0.4 | MIT License | Copyright (c) 2018-19 [these people](https://github.com/rich-harris/devalue/graphs/contributors) |
| dijkstrajs | 1.0.3 | MIT License | Copyright (C) 2008 Wyatt Baldwin <self@wyattbaldwin.com> |
| qrcode | 1.5.4 | MIT License | Copyright (c) 2012 Ryan Day |
| rolldown | 1.6.0 | MIT License | Copyright (c) 2024-present VoidZero Inc. & Contributors |
| svelte | 5.57.3 | MIT License | Copyright (c) 2016-2025 [Svelte Contributors](https://github.com/sveltejs/svelte/graphs/contributors) |
| vite | 8.4.6 | MIT License | Copyright (c) 2019-present, VoidZero Inc. and Vite contributors |

golang.org/x/net carries the **Public Suffix List** (<https://publicsuffix.org/>),
which is under the Mozilla Public License 2.0
(<https://www.mozilla.org/MPL/2.0/>). HOPS uses it unchanged. The copy in HOPS is
publicsuffix.org's public_suffix_list.dat, git revision d6c92f1bbb7433e5db7b8405c25d4035fb8ff376 (2026-02-06T07:36:33Z).

In the HOPS helper:

| Software | Version | Licence | Copyright |
|----------|---------|---------|-----------|
| Go | 1.27.5 | BSD 3-Clause License | Copyright 2009 The Go Authors. |
| golang.org/x/sys | v0.49.0 | BSD 3-Clause License | Copyright 2009 The Go Authors. |
<!-- software: end -->

## Icon sets built into HOPS

| Set | Where it is used | Licence | Source |
|-----|------------------|---------|--------|
| **Material Design Icons** (Pictogrammers) | HOPS's own symbols, and icons you choose by name (`mdi:…`); the whole set is built into HOPS | Apache License 2.0 | <https://github.com/Templarian/MaterialDesign> (via the `@iconify-json/mdi` package, 1.2.3) |
| **Simple Icons** (Simple Icons Collaborators) | Brand icons you choose by name (`simple-icons:…`); the whole set (Simple Icons 16.36.0) is built into HOPS | CC0 1.0 Universal | <https://github.com/simple-icons/simple-icons> (via `@iconify-json/simple-icons`, 1.2.101) |
| **Dashboard Icons** (homarr-labs) | App and service icons (`/api/icons/dashboard/…`) | Apache License 2.0 | <https://github.com/homarr-labs/dashboard-icons> |
| **Font Awesome Free 6** (Fonticons, Inc.) | Icons you choose by name (`fa6-solid:…`, `fa6-regular:…`, `fa6-brands:…`), and the icons imports from Homer and Dashy bring in | Icons: CC BY 4.0 | <https://fontawesome.com/license/free> (via `@iconify-json/fa6-solid`, `fa6-regular` and `fa6-brands`) |
| **Iconoir** (Luca Burgio) | Icons you choose by name (`iconoir:…`); the whole set (Iconoir 7.12.1) is built into HOPS | MIT License (its text below) | <https://github.com/iconoir-icons/iconoir> (via `@iconify-json/iconoir`, 1.2.12) |

Font Awesome Free credit, as CC BY 4.0 asks: *Icons from Font Awesome Free
by Fonticons, Inc., CC BY 4.0* (<https://creativecommons.org/licenses/by/4.0/>).
**About HOPS** gives this credit too. The icons are used unchanged.

Dashboard Icons are changed in one way: HOPS makes the icons' files smaller,
where it can, without changing how they look. Apache License 2.0 asks that
changes are stated. The text of Apache License 2.0 is in the licence texts HOPS
carries: in HOPS, open **About HOPS** (the ⓘ in the top bar, or in its ☰ menu)
and click **download the licence texts**.

Simple Icons' brand logos: the icons themselves are CC0, but each logo is a
trademark of its owner. HOPS shows a logo only to name the service a tile
opens; that doesn't mean the owner endorses HOPS or you. Before using a logo
anywhere else, check that brand's own guidelines (Simple Icons' disclaimer:
<https://github.com/simple-icons/simple-icons/blob/develop/DISCLAIMER.md>).

Iconoir's licence (MIT), for the Iconoir icons built into HOPS:

> MIT License
>
> Copyright (c) 2021 Luca Burgio
>
> Permission is hereby granted, free of charge, to any person obtaining a copy
> of this software and associated documentation files (the "Software"), to deal
> in the Software without restriction, including without limitation the rights
> to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
> copies of the Software, and to permit persons to whom the Software is
> furnished to do so, subject to the following conditions:
>
> The above copyright notice and this permission notice shall be included in all
> copies or substantial portions of the Software.
>
> THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
> IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
> FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
> AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
> LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
> OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
> SOFTWARE.

## Background photos

70 of HOPS's 96 built-in backgrounds are photos. The other 26 are pictures HOPS
draws itself: they are HOPS's own, under HOPS's MIT licence.

All 70 photos come from Unsplash and are used under the **Unsplash License**
(<https://unsplash.com/license>), not under HOPS's MIT licence. The Unsplash
License allows free use, commercial or not, with no permission or credit
needed. In that page's own words:

> All images can be downloaded and used for free

> Commercial and non-commercial purposes

> No permission needed (though attribution is appreciated!)

It also sets limits, among them: "Images cannot be sold without significant
modification." Read the licence before you use the photos outside HOPS.

HOPS's copies are resized to 1,920 pixels wide and stored as WebP.

| Background | File | Photographer | Source |
|------------|------|--------------|--------|
| Dark server racks | `network-grid.jpg` | Taylor Vick | Page: <https://unsplash.com/photos/cable-network-M5tzZtFCOfs>; picture: <https://images.unsplash.com/photo-1558494949-ef010cbdcc31> |
| Patch panel cables | `data-center.jpg` | Jordan Harrison | Page: <https://unsplash.com/photos/blue-utp-cord-40XgDxBfYXM>; picture: <https://images.unsplash.com/photo-1544197150-b99a580bb7a8> |
| City lights from orbit | `fiber-optics.jpg` | NASA | Page: <https://unsplash.com/photos/photo-of-outer-space-Q1p7bh3SHj8>; picture: <https://images.unsplash.com/photo-1451187580459-43490279c0fa> |
| Wi-Fi router | `network-cables.jpg` | Compare Fibre | Page: <https://unsplash.com/photos/white-router-on-white-table-hXVVNB6Qctg>; picture: <https://images.unsplash.com/photo-1606904825846-647eb07f5be2> |
| Blue mesh wave | `switch-panel.jpg` | Uriel SC | Page: <https://unsplash.com/photos/white-mesh-fabric-under-blue-light-11KDtiUWRq4>; picture: <https://images.unsplash.com/photo-1590859808308-3d2d9c515b1a> |
| Wiring a circuit board | `abstract-network.jpg` | Victor Aznabaev | Page: <https://unsplash.com/photos/breadboard-wiring-pjTU9Edzc1g>; picture: <https://images.unsplash.com/photo-1527356900876-cae61d8d8462> |
| Code on a monitor | `tech-lines.jpg` | Fotis Fotopoulos | Page: <https://unsplash.com/photos/black-computer-keyboard-DuHKoV44prg>; picture: <https://images.unsplash.com/photo-1571171637578-41bc2dd41cd2> |
| Soldering at the bench | `data-center-aisle.jpg` | Svitlanka Dlinnaya | Page: <https://unsplash.com/photos/a-person-is-working-on-some-electrical-equipment-Ou6MDRwsFOY>; picture: <https://images.unsplash.com/photo-1727377255383-fb304fb08262> |
| Fiber optics | `rack-servers.jpg` | JJ Ying | Page: <https://unsplash.com/photos/purple-and-blue-light-digital-wallpaper-8bghKxNU1j0>; picture: <https://images.unsplash.com/photo-1597733336794-12d05021d510> |
| Computer processor | `server-hardware.jpg` | Stan Hutter | Page: <https://unsplash.com/photos/a-close-up-of-a-cpu-chip-on-a-table-2W_xwTDeSmM>; picture: <https://images.unsplash.com/photo-1682068548081-50aa8b92c8c1> |
| Red circuit board | `server-closeup.jpg` | Michael Dziedzic | Page: <https://unsplash.com/photos/red-and-black-circuit-board-aQYgUYwnCsM>; picture: <https://images.unsplash.com/photo-1580584126903-c17d41830450> |
| Container terminal from above | `container-ship.jpg` | CHUTTERSNAP | Page: <https://unsplash.com/photos/aerial-photo-of-cargo-crates-fN603qcEA7g>; picture: <https://images.unsplash.com/photo-1494412651409-8963ce7935a7> |
| Shipping containers | `shipping-containers.jpg` | Andy Li | Page: <https://unsplash.com/photos/cargo-ships-docked-at-the-pier-during-day-CpsTAUPoScw>; picture: <https://images.unsplash.com/photo-1578575437130-527eed3abbec> |
| Container ship | `blue-containers.jpg` | Ian Taylor | Page: <https://unsplash.com/photos/blue-and-red-cargo-ship-on-sea-during-daytime-jOqJbvo1P9g>; picture: <https://images.unsplash.com/photo-1605745341112-85968b19335b> |
| Warehouse shelves | `container-port.jpg` | Adrian Sulyok | Page: <https://unsplash.com/photos/yellow-and-white-plastic-box-lot-sczNLg6rrhQ>; picture: <https://images.unsplash.com/photo-1586528116311-ad8dd3c8310d> |
| Engineering workshop | `electronics-workbench.jpg` | Artem Beliaikin | Page: <https://unsplash.com/photos/lathe-machine-SiA697XF2ds>; picture: <https://images.unsplash.com/photo-1579107821380-a2f5df32d67f> |
| PC hardware | `pc-hardware.jpg` | Christian Wiediger | Page: <https://unsplash.com/photos/white-and-black-round-light-KV2vFOYItcY>; picture: <https://images.unsplash.com/photo-1587202372775-e229f172b9d7> |
| LED gaming setup | `led-gaming.jpg` | amjed omaf | Page: <https://unsplash.com/photos/two-computer-monitors-sitting-on-top-of-a-desk-xkG_QtMhTbo>; picture: <https://images.unsplash.com/photo-1632603093711-0d93a0bcc6cc> |
| Bright kitchen | `home-automation.jpg` | roam in color | Page: <https://unsplash.com/photos/two-cooking-pots-on-kitchen-island-zzMb7jacyBc>; picture: <https://images.unsplash.com/photo-1556912173-46c336c7fd55> |
| Light bulbs | `smart-lighting.jpg` | Lucas Santos | Page: <https://unsplash.com/photos/a-couple-of-light-bulbs-hanging-from-a-ceiling-8PK8WYVxWZo>; picture: <https://images.unsplash.com/photo-1623192094462-f2456bdb1544> |
| Modern interior | `modern-interior.jpg` | dada design | Page: <https://unsplash.com/photos/a-living-room-with-a-couch-and-a-table-9KGB4HspwsM>; picture: <https://images.unsplash.com/photo-1653972233229-1b8c042d6d8e> |
| Open-plan living room | `cozy-home.jpg` | Spacejoy | Page: <https://unsplash.com/photos/white-and-brown-living-room-set-9M66C_w_ToM>; picture: <https://images.unsplash.com/photo-1618221195710-dd6b41faaea6> |
| Smart device | `smart-device.jpg` | HUUM | Page: <https://unsplash.com/photos/a-modern-black-thermostat-mounted-on-a-wall-j5UKEK7w8DQ>; picture: <https://images.unsplash.com/photo-1774876549476-254b00a5d648> |
| Circuit board | `circuit-board.jpg` | Alexandre Debiève | Page: <https://unsplash.com/photos/macro-photography-of-black-circuit-board-FO7JIlwjOtU>; picture: <https://images.unsplash.com/photo-1518770660439-4636190af475> |
| Digital matrix | `digital-matrix.jpg` | Moritz Erken | Page: <https://unsplash.com/photos/black-laptop-computer-turned-on-with-green-screen-QHDVlXhIacg>; picture: <https://images.unsplash.com/photo-1595928796398-1d0ac507eed0> |
| Code background | `code-background.jpg` | Florian Olivo | Page: <https://unsplash.com/photos/lines-of-html-codes-4hbJ-eymZ1o>; picture: <https://images.unsplash.com/photo-1542831371-29b0f74f9713> |
| Glowing circuit drawing | `green-circuit.jpg` | Adi Goldstein | Page: <https://unsplash.com/photos/teal-led-panel-EUsVwEOsblE>; picture: <https://images.unsplash.com/photo-1550751827-4bd374c3f58b> |
| Digital code | `digital-code.jpg` | Shahadat Rahman | Page: <https://unsplash.com/photos/shallow-focus-photography-of-computer-codes-BfrQnKBulYQ>; picture: <https://images.unsplash.com/photo-1555949963-ff9fe0c870eb> |
| Desk in the dark | `binary-code.jpg` | Nikita Kachanovsky | Page: <https://unsplash.com/photos/a-desk-with-a-computer-monitor-and-keyboard-on-it-OVbeSXRk_9E>; picture: <https://images.unsplash.com/photo-1510519138101-570d1dca3d66> |
| VR headset | `tech-abstract.jpg` | Vinicius "amnx" Amano | Page: <https://unsplash.com/photos/white-ceramic-teacup-on-saucer-on-table-qckXUZefhoU>; picture: <https://images.unsplash.com/photo-1617802690658-1173a812650d> |
| Night sky over hills | `starfield.jpg` | Vincentiu Solomon | Page: <https://unsplash.com/photos/silhouette-photo-of-mountain-during-night-time-ln5drpv_ImI>; picture: <https://images.unsplash.com/photo-1419242902214-272b3f66ee7a> |
| Bubble nebula | `galaxy.jpg` | NASA | Page: <https://unsplash.com/photos/nebula-rTZW4f02zY8>; picture: <https://images.unsplash.com/photo-1462331940025-496dfbfc7564> |
| Milky Way core | `nebula.jpg` | Shot by Cerqueira | Page: <https://unsplash.com/photos/galaxy-0o_GEzyargo>; picture: <https://images.unsplash.com/photo-1502134249126-9f3755a50d78> |
| Solar eclipse | `milky-way.jpg` | Mathew Schwartz | Page: <https://unsplash.com/photos/solar-eclipse-7YiZKj9A3DM>; picture: <https://images.unsplash.com/photo-1506443432602-ac2fcd6f54e0> |
| Andromeda galaxy | `purple-nebula.jpg` | Guillermo Ferla | Page: <https://unsplash.com/photos/black-hole-galaxy-illustration-Oze6U2m1oYU>; picture: <https://images.unsplash.com/photo-1543722530-d2c3201371e7> |
| Earth from space | `earth-from-space.jpg` | NASA | Page: <https://unsplash.com/photos/view-of-planet-earth-from-space-with-clouds-JZz2UYtHo1s>; picture: <https://images.unsplash.com/photo-1777047023536-8e47688b77f9> |
| Milky Way in blue | `cosmic-clouds.jpg` | Jeremy Thomas | Page: <https://unsplash.com/photos/blue-and-purple-galaxy-digital-wallpaper-E0AHdsENmDg>; picture: <https://images.unsplash.com/photo-1464802686167-b939a6910659> |
| Pink nebula | `deep-space.jpg` | Aldebaran S | Page: <https://unsplash.com/photos/orion-nebula-photograph-in-pink-purple-uXchDIKs4qI>; picture: <https://images.unsplash.com/photo-1608178398319-48f814d0750c> |
| Teal to navy | `dark-gradient.jpg` | Luke Chesser | Page: <https://unsplash.com/photos/light-blue-to-dark-blue-gradient-pJadQetzTkI>; picture: <https://images.unsplash.com/photo-1557683316-973673baf926> |
| Pink to orange | `blue-abstract.jpg` | Luke Chesser | Page: <https://unsplash.com/photos/dark-purple-to-red-to-orange-gradient-CxBx_J3yp9g>; picture: <https://images.unsplash.com/photo-1557682224-5b8590cd9ec5> |
| Indigo to pink | `purple-waves.jpg` | Luke Chesser | Page: <https://unsplash.com/photos/blue-to-purple-gradient-eICUFSeirc0>; picture: <https://images.unsplash.com/photo-1557682250-33bd709cbe85> |
| Pastel blend | `soft-gradient.jpg` | MagicPattern | Page: <https://unsplash.com/photos/yellow-pink-and-blue-gradient-oPH_5xuMgQw>; picture: <https://images.unsplash.com/photo-1635776062043-223faf322554> |
| Pink fluid paint | `pink-gradient.jpg` | Pawel Czerwinski | Page: <https://unsplash.com/photos/pink-and-green-abstract-art-ruJm3dBXCqw>; picture: <https://images.unsplash.com/photo-1557672172-298e090bd0f1> |
| Cyan to violet | `teal-flow.jpg` | Luke Chesser | Page: <https://unsplash.com/photos/light-blue-to-purple-gradient-IGtutkXikuc>; picture: <https://images.unsplash.com/photo-1557683311-eac922347aa1> |
| Amber to red | `smooth-blue.jpg` | Luke Chesser | Page: <https://unsplash.com/photos/bright-orange-to-dark-red-gradient-tgrBcf7S_dY>; picture: <https://images.unsplash.com/photo-1557682260-96773eb01377> |
| Smartphone | `apps-mobile.jpg` | Jakub Żerdzicki | Page: <https://unsplash.com/photos/a-pink-and-white-cell-phone-sitting-on-top-of-a-table-wCD8sW9hFAs>; picture: <https://images.unsplash.com/photo-1722834228772-01d16b9bf83b> |
| Dashboard | `apps-dashboard.jpg` | Stephen Dawson | Page: <https://unsplash.com/photos/turned-on-monitoring-screen-qwtCeJ5cLYs>; picture: <https://images.unsplash.com/photo-1526628953301-3e589a6a8b74> |
| Coding | `apps-coding.jpg` | Jakub Żerdzicki | Page: <https://unsplash.com/photos/computer-screen-displaying-lines-of-code-vEmtcGx5nyQ>; picture: <https://images.unsplash.com/photo-1760548425298-22aa4b60fc16> |
| Web code badge | `apps-devops.jpg` | Jackson Sophat | Page: <https://unsplash.com/photos/a-computer-screen-with-the-word-html-on-it-wUbNvDTsOIc>; picture: <https://images.unsplash.com/photo-1632882765546-1ee75f53becb> |
| Terminal | `apps-terminal.jpg` | Gabriel Heinzer | Page: <https://unsplash.com/photos/command-line-interface-with-sudo-prompt-4Mw7nkQDByk>; picture: <https://images.unsplash.com/photo-1629654297299-c8506221ca97> |
| Vinyl records | `media-vinyl.jpg` | Andrea Cipriani | Page: <https://unsplash.com/photos/vinyl-record-spinning-on-turntable-GTIutdltrkA>; picture: <https://images.unsplash.com/photo-1603048588665-791ca8aea617> |
| Speakers | `media-speakers.jpg` | Zach M | Page: <https://unsplash.com/photos/wall-of-speakers-with-blue-lighting-BTxrgAoebTw>; picture: <https://images.unsplash.com/photo-1769461929909-90ad81432709> |
| Headphones | `media-headphones.jpg` | Ervo Rocks | Page: <https://unsplash.com/photos/pink-and-white-wireless-headphones-Zam8TvEgN5o>; picture: <https://images.unsplash.com/photo-1613040809024-b4ef7ba99bc3> |
| Cinema | `media-cinema.jpg` | Gabriela | Page: <https://unsplash.com/photos/rows-of-empty-theater-seats-with-colored-lighting-pvy8SCq5O1w>; picture: <https://images.unsplash.com/photo-1761344580244-767bc4e2e8c8> |
| Streaming | `media-streaming.jpg` | Glenn Carstens-Peters | Page: <https://unsplash.com/photos/turned-on-flat-screen-television-EOQhsfFBhRk>; picture: <https://images.unsplash.com/photo-1560169897-fc0cdbdfa4d5> |
| DJ mixer | `media-audio-waves.jpg` | Panagiotis Falcos | Page: <https://unsplash.com/photos/a-close-up-of-a-djs-control-board-akguWjJ1oR8>; picture: <https://images.unsplash.com/photo-1642784353725-5a79aaaaecab> |
| Studio | `media-studio.jpg` | Jacob Hodgson | Page: <https://unsplash.com/photos/black-and-gray-microphone-with-stand-5ULLwpOS5V8>; picture: <https://images.unsplash.com/photo-1627667049482-dd134b1f6366> |
| TV screen | `media-tv.jpg` | Zulfugar Karimov | Page: <https://unsplash.com/photos/an-old-television-set-sits-on-a-wooden-shelf-NGuLnUBFMbc>; picture: <https://images.unsplash.com/photo-1762329854982-9bb811c3be64> |
| Clouds | `weather-clouds.jpg` | engin akyurt | Page: <https://unsplash.com/photos/white-clouds-under-blue-sky-during-daytime-gJILnne_HFg>; picture: <https://images.unsplash.com/photo-1603437873662-dc1f44901825> |
| Storm | `weather-storm.jpg` | Daniel Lerman | Page: <https://unsplash.com/photos/a-large-storm-moving-across-the-sky-over-a-body-of-water-GBkssTODNT0>; picture: <https://images.unsplash.com/photo-1584820537082-8e19daff36bd> |
| Sunset | `weather-sunset.jpg` | Dave Hoefler | Page: <https://unsplash.com/photos/the-sun-is-setting-over-a-calm-lake-5C0X9h3UiuI>; picture: <https://images.unsplash.com/photo-1563306712-558ad59a1a01> |
| Rain | `weather-rain.jpg` | Max van den Oetelaar | Page: <https://unsplash.com/photos/a-window-with-rain-drops-on-it-at-night-1e60bqR1Ar0>; picture: <https://images.unsplash.com/photo-1643287146701-93c795880dda> |
| Lightning | `weather-lightning.jpg` | Michał Mancewicz | Page: <https://unsplash.com/photos/a-lightning-bolt-is-seen-in-the-sky-R9L7ukhBSgs>; picture: <https://images.unsplash.com/photo-1559087867-ce4c91325525> |
| Snow | `weather-snow.jpg` | detait | Page: <https://unsplash.com/photos/green-pine-trees-covered-with-snow-IPbClYwlSEA>; picture: <https://images.unsplash.com/photo-1609942898661-df968ca69709> |
| Fog | `weather-fog.jpg` | Thomas Griesbeck | Page: <https://unsplash.com/photos/evergreen-trees-in-dense-mountain-fog-BS-Uxe8wU5Y>; picture: <https://images.unsplash.com/photo-1476362555312-ab9e108a0b7e> |
| Aurora | `weather-aurora.jpg` | Vincent Guth | Page: <https://unsplash.com/photos/silhouette-of-trees-near-aurora-borealis-at-night-62V7ntlKgL8>; picture: <https://images.unsplash.com/photo-1483347756197-71ef80e95f73> |
| Hard drives | `storage-hard-drives.jpg` | William Warby | Page: <https://unsplash.com/photos/a-close-up-of-a-hard-drive-with-a-pair-of-scissors-ykyUSsbDviA>; picture: <https://images.unsplash.com/photo-1703319952940-ec62d23def39> |
| RGB PC fans | `storage-ssd.jpg` | Timothy Dykes | Page: <https://unsplash.com/photos/green-and-red-light-digital-wallpaper-81TdYe3YGaA>; picture: <https://images.unsplash.com/photo-1606414759315-51d7de3c6db9> |
| Blue-lit motherboard | `storage-data-center.jpg` | 卡晨 | Page: <https://unsplash.com/photos/black-and-white-computer-part-nCgosM9lsTE>; picture: <https://images.unsplash.com/photo-1608560610603-c7ebd7b0fc05> |
| Backup systems | `storage-backup.jpg` | Domaintechnik | Page: <https://unsplash.com/photos/server-rack-with-blinking-green-lights-VHmBX7FnXw0>; picture: <https://images.unsplash.com/photo-1762163516269-3c143e04175c> |

## Data

| Data | Where it is used | Licence | Source |
|------|------------------|---------|--------|
| Font Awesome's renamed-icon list (v4 and v5 names to v6) | Imports: an old Font Awesome name in a Homer or Dashy file is read as its v6 name (`backend/internal/converters/fa_renames.tsv`) | MIT (Font Awesome Free's code licence; its licence file is in the licence texts HOPS carries) | `js/v4-shims.js` (every v4 name) and the `aliases` of `metadata/icons.yml` (v5 names) in the `@fortawesome/fontawesome-free` 6.7.2 package, written by `backend/tools/farenames` |
| Material Design Icons', Font Awesome Free's and Iconoir's own icon categories (category names and the icon names in each, no pictures) | Settings › Icons and the icon picker: the **Category** list when one of these sets is chosen in **Source** (`backend/internal/iconsets/sets/categories.txt.gz`) | Material Design Icons: Apache License 2.0; Font Awesome Free: MIT (its code licence, which covers its category list; its licence file is in the licence texts HOPS carries), and the `@iconify-json/fa6-*` data it comes in is CC BY 4.0 (credited above); Iconoir: MIT (its text above) | The `metadata.json` of the `@iconify-json/mdi`, `fa6-solid`, `fa6-regular`, `fa6-brands` and `iconoir` packages, written by `frontend/scripts/generate-icon-bundle.mjs` |
| The Dashboard Icons project's icon categories (category names, tidied, and the names of the shipped icons in each; nothing else from the file) | Settings › Icons and the icon picker: the server uses them to put each app icon in a HOPS category (`backend/internal/builtinicons/dashboard_icon_categories.json`) | Apache License 2.0 | `metadata.json` of <https://github.com/homarr-labs/dashboard-icons>, commit 8c99982c59c1a2dd75b5353f92f115bc4131f30d (2026-11-23), written by `frontend/scripts/generate-dashboard-icon-categories.mjs` |
| Heimdall's app list, trimmed to each app's id, name and icon file | Imports: a Heimdall app is matched to a built-in Dashboard Icon by the app it is (`backend/internal/converters/heimdall_apps.tsv`) | MIT License (the project's licence file, as published, is in the licence texts HOPS carries) | <https://appslist.heimdall.site/list.json>, built from <https://github.com/linuxserver/Heimdall-Apps> |
| Time zone borders: every time zone's area, thinned to the map's size and each named as tzdata's `zone1970.tab` names it | Settings › Global settings › Time zone, the map under the row: each time zone's area, used to tell which time zone a click is in and to shade the land of the hour chosen or pointed at (no border is drawn). Two files in HOPS hold this data and are under the ODbL: HOPS's copy `frontend/scripts/zone-map/zone-shapes-2026f.json` and the map's own `frontend/src/lib/settings/zoneMap/zone-shapes.json` built from it | Open Database License (ODbL) 1.0, <https://opendatacommons.org/licenses/odbl/1-0/>: © OpenStreetMap contributors. Both files stay under the ODbL. HOPS shows the credit under the map: *Map: © OpenStreetMap contributors (ODbL)*. In a window too narrow for the map, a drop-down of the hours takes its place: no map data is drawn and only the hours file is loaded, so no credit is shown | timezone-boundary-builder release 2026f, `timezones.geojson.zip`, <https://github.com/evansiroky/timezone-boundary-builder>, written by `frontend/scripts/zone-map/refresh-zone-shapes.mjs` (run by hand once) and `frontend/scripts/generate-zone-map.mjs` |
| Natural Earth 1:110m land (`land-110m.json` from world-atlas 2.0.2) | Settings › Global settings › Time zone, the map under the row: the land the map draws (one simple outline of the world's land); HOPS's copy is `frontend/scripts/zone-map/land-110m.json`, built into `frontend/src/lib/settings/zoneMap/zone-shapes.json` | Public domain (Natural Earth); the world-atlas package under ISC (its licence below) | Natural Earth, <https://www.naturalearthdata.com/>, from world-atlas 2.0.2, <https://github.com/topojson/world-atlas> |
| Natural Earth 1:50m land, south of 60°S, with every time zone's area cut away | Not shown: Antarctica's land that no time zone covers (Marie Byrd Land and nearby islands) is kept, as land with no time zone, in HOPS's copy of the time zone borders (`frontend/scripts/zone-map/zone-shapes-2026f.json`), which the refresh writes; the map stops at 58°S, so the map's own file (`frontend/src/lib/settings/zoneMap/zone-shapes.json`) no longer carries it | Public domain (Natural Earth); the world-atlas package it comes in: ISC License, Copyright 2013-2019 Michael Bostock (below) | <https://www.naturalearthdata.com/>, as `land-50m.json` of the `world-atlas` package, 2.0.2, used only by `frontend/scripts/zone-map/refresh-zone-shapes.mjs` (run by hand once; installed in that folder only, never in a normal build) |
| tzdata's list of time zones (`zone1970.tab`) | Settings › Global settings › Time zone, the map under the row: the time zones on the map, in the list's order (an hour chosen from the sea, the hours along the bottom or the keyboard stands for the first one listed of its most common rules) (`frontend/src/lib/settings/zoneMap/zone-hours.json`, from HOPS's copy in `frontend/scripts/zone-map/zone1970.tab`) | Public domain | The tz database (tzdata 2026f), <https://www.iana.org/time-zones> |
| tzdata's time zone rules, in zic's one-file form (`tzdata.zi`, main form) | Settings › Global settings › Time zone: each time zone's hours (its standard offset from UTC, and its summer time and the dates it starts and ends), by which the map's hours are grouped, the summer-time tick box is set and the row is worded (`frontend/src/lib/settings/zoneMap/zone-hours.json`, worked out by `frontend/scripts/zone-map/zone-hours.mjs` from HOPS's copy in `frontend/scripts/zone-map/tzdata.zi`) | Public domain | The tz database (tzdata 2026f), <https://www.iana.org/time-zones>: built from the official `tzdata2026f.tar.gz` (SHA-256 01b4a91cec5167ed48c11e8ab78f2048cead78ce94b0cafcad0ae8c5a3044d3d) by the two steps of its own Makefile's `tzdata.zi` rule, run by `frontend/scripts/zone-map/refresh-tzdata.mjs` |
| tzdata's list of which old or merged time zone name stands for which zone now (`backward`) | Settings › Global settings › Time zone, the map under the row: a saved time zone of an old or merged name (Europe/Amsterdam, for example) counts as the zone `zone1970.tab` lists for it (Europe/Brussels), so the map shades its hour and the row says it (the links are kept in `frontend/src/lib/settings/zoneMap/zone-hours.json`); HOPS's copy is `frontend/scripts/zone-map/backward` | Public domain | The tz database (tzdata 2026f), <https://www.iana.org/time-zones> |

The world-atlas package's licence (ISC), for Natural Earth's land on the world map (1:110m) and in HOPS's copy of the time zone borders (1:50m):

> Copyright 2013-2019 Michael Bostock
>
> Permission to use, copy, modify, and/or distribute this software for any purpose
> with or without fee is hereby granted, provided that the above copyright notice
> and this permission notice appear in all copies.
>
> THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES WITH
> REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY AND
> FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY SPECIAL, DIRECT,
> INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER RESULTING FROM LOSS
> OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER
> TORTIOUS ACTION, ARISING OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF
> THIS SOFTWARE.
