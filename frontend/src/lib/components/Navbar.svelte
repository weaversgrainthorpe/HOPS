<script lang="ts">
  import { config, configLoading, waitForFirstLoad, currentRoute, dashboardHref, signedOutButtonsHidden } from '#lib/stores/config.ts';
  import { visibleDashboards } from '#lib/stores/viewerVisible.ts';
  import { page } from '$app/state';
  import { tick, untrack } from 'svelte';
  import { visibleView } from '#lib/utils/hoverCard.ts';
  import type { Header } from '#lib/generated/wire.ts';
  import { isAuthenticated, authChecked, waitForAuthChecked, logout, sessionUnsettled, whenPasswordSettled } from '#lib/stores/auth.ts';
  import { goto } from '$app/navigation';
  import { theme } from '#lib/stores/theme.ts';
  import { editMode, editEntry, toggleEditMode, enableEditMode } from '#lib/stores/editMode.ts';
  import { session } from '#lib/stores/editSession.ts';
  import { textSize, increaseTextSize, decreaseTextSize, canIncrease, canDecrease, textSizeConfigs } from '#lib/stores/textSize.ts';
  import { startParty } from '#lib/stores/easterEggs.ts';
  import { awayMode, setAway } from '#lib/stores/awayMode.ts';
  import { dashboardHasAway } from '#lib/utils/tileUrl.ts';
  import { isInstalledApp } from '#lib/utils/installedApp.ts';
  import { phoneScreen, editTooNarrow, EDIT_TOO_NARROW_TEXT } from '#lib/stores/phoneScreen.ts';
  import { toast } from '#lib/stores/toast.ts';
  import Icon from '@iconify/svelte';
  import ThemePickerModal from './admin/ThemePickerModal.svelte';
  import ExportModal from './admin/ExportModal.svelte';
  import HelpModal from './HelpModal.svelte';
  import AboutModal from './AboutModal.svelte';
  import LoginDialog from './LoginDialog.svelte';
  import BackendStatus from './BackendStatus.svelte';
  import { serverVersion } from '#lib/stores/network.ts';
  import { latestVersion, refreshLatestVersion, forgetLatestVersion, showsNewerDot, ABOUT_LABEL, ABOUT_LABEL_NEWER } from '#lib/stores/latestVersion.ts';

  let { onSearch }: { onSearch?: () => void } = $props();

  const appVersion = __APP_VERSION__;
  // The server's version when it is this page's release (a dev build adds its build number,
  // a release candidate its label); the commit code stays in About, to keep the bar short.
  let shownVersion = $derived(
    $serverVersion && $serverVersion.split('-')[0] === appVersion
      ? $serverVersion.replace(/\.[0-9a-f]{8}$/, '')
      : appVersion
  );

  let currentPath = $derived(page.url.pathname);

  // Easter egg: triple-click the logo in edit mode for a party (PartyTime.svelte)
  let logoClickCount = $state(0);
  let logoClickTimer: ReturnType<typeof setTimeout> | null = null;

  function handleLogoClick(e: MouseEvent) {
    // Only intercept clicks in edit mode
    if (!$editMode) return;

    // Prevent navigation while counting clicks
    e.preventDefault();

    logoClickCount++;

    if (logoClickTimer) {
      clearTimeout(logoClickTimer);
    }

    if (logoClickCount >= 3) {
      startParty();
      logoClickCount = 0;
    } else {
      logoClickTimer = setTimeout(() => {
        logoClickCount = 0;
      }, 500);
    }
  }
  // The admin pages: Settings (the admin home) and the tools under /admin.
  let isAdminPage = $derived(
    currentPath === '/settings' || currentPath.startsWith('/settings/') ||
    currentPath === '/admin' || currentPath.startsWith('/admin/')
  );
  // Every page but "/" (it only forwards to a dashboard, or says there is none) and the admin pages (they
  // have their own UI): a dashboard, or Add to HOPS, whose bar keeps the menu of dashboards.
  let isDashboardPage = $derived(currentPath !== '/' && !isAdminPage);
  // Add to HOPS has no dashboard to edit: the pencil hides there, as on "/" and the admin pages, unless an edit
  // was left open behind it (the pencil is the way out).
  let onAddPage = $derived(currentPath === '/add');
  let showThemePicker = $state(false);
  let showExport = $state(false);
  let showHelp = $state(false);
  let showAbout = $state(false);
  // A newer HOPS on GitHub: a dot on ⓘ for a signed-in admin only (an overlay, so nothing in the bar moves).
  $effect(() => {
    if ($isAuthenticated) untrack(() => void refreshLatestVersion());
    else untrack(() => forgetLatestVersion());
  });
  let newerDot = $derived(showsNewerDot($latestVersion, $isAuthenticated));
  // A narrow screen (480 px and narrower, Task 92): dashboards only, so no gear, no sign in or out, no Edit
  // and no Export; ☰ holds Text size, Theme, Help and About.
  const phone = $derived($phoneScreen);
  // A window narrower than 720 px (Task 109) can't edit or open Settings: no gear, no Export, and signed in,
  // a quiet note in the pencil's place saying how to get them back (EDIT_TOO_NARROW_TEXT). Signed out, the
  // pencil stays, as the way to sign in (the note shows once signed in). The phone width is inside this.
  const tooNarrow = $derived($editTooNarrow);
  // The page the sign-in dialog was opened on (null: closed). The dialog belongs to that page:
  // navigating anywhere else (Back, a link, /settings with its own dialog) closes it, so it can
  // never sign in to edit a different dashboard or stack on Settings' own sign-in dialog.
  let loginPath = $state<string | null>(null);
  // A narrow screen (480 px and narrower) never signs in: phones show dashboards only (Task 92).
  let showLogin = $derived(loginPath !== null && loginPath === currentPath && isDashboardPage && !phone);
  $effect(() => {
    if (loginPath !== null && loginPath !== currentPath) loginPath = null;
  });
  // Turning narrow closes it for good: widening again doesn't bring it back.
  $effect(() => {
    if (phone) untrack(() => (loginPath = null));
  });

  // "Show the edit and Settings buttons when signed out" off: a tidier bar for viewers, nothing
  // more (the /settings address still asks for the password). A session the last check couldn't
  // settle counts as a way in still needed, and a session that ended mid-edit keeps its pencil,
  // the way out of edit mode.
  let buttonsHidden = $derived($signedOutButtonsHidden && !$isAuthenticated && !$sessionUnsettled);
  let showPencil = $derived(
    isDashboardPage && ((!buttonsHidden && !onAddPage) || $editMode) && !(tooNarrow && $isAuthenticated)
  );
  // The gear's hover and screen-reader name: signed in, it says so, as its green dot does (Task 181).
  let gearName = $derived($isAuthenticated ? "Settings (you're signed in)" : 'Settings');

  // Signed in on a dashboard in a window too narrow to edit: the note, in the pencil's place. (Settings and
  // Add to HOPS show the same words as their page, NeedsBiggerScreen; there is no note there.)
  let showTooNarrowNote = $derived(isDashboardPage && !onAddPage && tooNarrow && $isAuthenticated);
  // A click or tap on the note says its words in the usual short message (a touch screen has no hover).
  // Once at a time: a second press while it shows adds no second copy.
  function sayTooNarrow() {
    if ($toast.some((t) => t.message === EDIT_TOO_NARROW_TEXT)) return;
    toast.info(EDIT_TOO_NARROW_TEXT);
  }
  // An installed app has no address bar, so /settings can't be typed there: its gear always stays.
  const installedApp = isInstalledApp();
  let showGear = $derived((!buttonsHidden || installedApp) && !tooNarrow);

  // The pencil is on every dashboard page. Logged out, it signs in first, in
  // place (no trip to the admin page), then starts editing this dashboard.
  // Pressed before the page knows enough, it waits, and shows that it does: for HOPS's answer to who is
  // signed in (a signed-in admin is never asked to sign in), then for the dashboards' first load (never
  // "no dashboard here" while they are on their way). Gone elsewhere meanwhile, the press no longer counts.
  let pencilWait = $state<'' | 'Checking sign-in…' | 'Loading…'>('');
  let pencilBusy = $derived(pencilWait !== '' || $editEntry?.busy === true);
  async function handlePencil() {
    if (pencilBusy) return;
    const pressedOn = currentPath;
    try {
      if (!$isAuthenticated && !$authChecked) {
        pencilWait = 'Checking sign-in…';
        await waitForAuthChecked();
      }
      if ($isAuthenticated && !$config && $configLoading) {
        pencilWait = 'Loading…';
        await waitForFirstLoad();
      }
    } finally {
      pencilWait = '';
    }
    if (currentPath !== pressedOn) return;
    if (!$isAuthenticated) loginPath = currentPath;
    else if ($editMode) void toggleEditMode();
    else editOnceSettled(pressedOn);
  }

  // Editing starts once the user may act: a forced password change (its dialog can't be
  // dismissed) comes first.
  let cancelPendingEdit: (() => void) | null = null;
  function handleLoginSuccess() {
    const signedInOn = loginPath;
    loginPath = null;
    editOnceSettled(signedInOn);
  }
  function editOnceSettled(pressedOn: string | null) {
    cancelPendingEdit?.();
    cancelPendingEdit = whenPasswordSettled(() => {
      cancelPendingEdit = null;
      // Only the dashboard the pencil was pressed on: a forced password change may have
      // taken long enough for the user to go elsewhere.
      if (currentPath === pressedOn) void enableEditMode();
    });
  }
  $effect(() => () => cancelPendingEdit?.());

  // Sign out from anywhere (a shared tablet). Unsaved edits are asked about first (logout()
  // returns false if the user keeps editing). An admin page needs a session, so leave it; a
  // dashboard stays, read-only.
  async function handleLogout() {
    const done = await logout();
    if (done && isAdminPage) await goto('/');
  }

  // Every dashboard for the switcher, in display (Settings) order.
  // Admin-only ones reach a signed-in admin only (the server never sends them to a viewer), marked (Task 93).
  // Signed out (a copy held from before a failed sign-out) or on a narrow screen, never listed (viewerVisible).
  let navDashboards = $derived(
    $visibleDashboards.map((d) => ({ id: d.id, name: d.name, path: dashboardHref(d.path), adminOnly: d.adminOnly === true }))
  );

  // ---- the dashboard switcher: signed in, the title is a menu button listing every
  // dashboard, the current one marked; choosing one navigates (a plain link, so the unsaved-changes
  // guard in +layout applies). Enter, Space or ArrowDown opens it on the current dashboard (ArrowUp on
  // the last); the arrows, Home and End move (wrapping); Escape closes it and focus returns to the title;
  // Tab or a press outside closes it. Signed out: a plain title, no switcher (no users or roles). On a narrow
  // screen it is the switcher for everyone (Task 92), and there is none when the title is hidden.
  let switcherOpen = $state(false);
  let switcherBtn = $state<HTMLButtonElement | null>(null);
  let switcherMenu = $state<HTMLElement | null>(null);
  /** Keeps the open menu on screen: px it is moved sideways from centred under the title. */
  let menuShift = $state(0);
  /** The page's width when a menu opens (the switcher's or ☰'s): the window less the scrollbar's room the page always
   *  keeps (visibleView; documentElement.clientWidth says the whole window then). Both menus are placed and capped by it,
   *  so neither runs under that room (Task 191 review 2, finding 7). */
  let menuPageWidth = $state(0);
  const switcherItems = () => Array.from(switcherMenu?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? []);
  async function openSwitcher(focus: 'current' | 'last') {
    menuShift = 0;
    menuPageWidth = visibleView().width;
    switcherOpen = true;
    await tick();
    if (switcherMenu) {
      const r = switcherMenu.getBoundingClientRect();
      const view = menuPageWidth;
      const margin = 8;
      if (r.left < margin) menuShift = margin - r.left;
      else if (r.right > view - margin) menuShift = Math.max(margin - r.left, view - margin - r.right);
    }
    const items = switcherItems();
    const current = items.findIndex((el) => el.getAttribute('aria-current') === 'page');
    (focus === 'last' ? items[items.length - 1] : items[current >= 0 ? current : 0])?.focus();
  }
  function closeSwitcher(refocus = false) {
    switcherOpen = false;
    if (refocus) switcherBtn?.focus();
  }
  function onSwitcherKey(e: KeyboardEvent) {
    if (e.key === 'ArrowDown' || e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      e.stopPropagation();
      void openSwitcher('current');
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      e.stopPropagation();
      void openSwitcher('last');
    } else if (e.key === 'Escape' && switcherOpen) {
      e.preventDefault();
      e.stopPropagation();
      closeSwitcher(true);
    }
  }
  function onSwitcherMenuKey(e: KeyboardEvent) {
    const items = switcherItems();
    const at = items.indexOf(document.activeElement as HTMLElement);
    // The menu's keys are its own (the page's shortcuts, e.g. arrow-key tile moves, never see them).
    const go = (i: number) => {
      e.preventDefault();
      e.stopPropagation();
      items[(i + items.length) % items.length]?.focus();
    };
    if (e.key === 'ArrowDown') go(at + 1);
    else if (e.key === 'ArrowUp') go(at - 1);
    else if (e.key === 'Home') go(0);
    else if (e.key === 'End') go(items.length - 1);
    else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      closeSwitcher(true);
    } else if (e.key === ' ' && at >= 0) {
      // Space chooses, as Enter does (a link only answers Enter by itself).
      e.preventDefault();
      e.stopPropagation();
      items[at].click();
    } else if (e.key === 'Enter') {
      e.stopPropagation(); // the link's own Enter navigates
    } else if (e.key === 'Tab') closeSwitcher();
  }
  // A press anywhere outside the title and its menu closes it.
  function onWindowPointerDown(e: PointerEvent) {
    if (navMenuOpen) {
      const t = e.target as Node | null;
      if (!(t && (navMenuBtn?.contains(t) || navMenuEl?.contains(t)))) closeNavMenu();
    }
    if (!switcherOpen) return;
    const t = e.target as Node | null;
    if (t && (switcherBtn?.contains(t) || switcherMenu?.contains(t))) return;
    closeSwitcher();
  }
  // Going to another page closes it.
  $effect(() => {
    void currentPath;
    untrack(() => closeSwitcher());
  });

  let themeIcon = $derived(
    $theme === 'dark' ? 'mdi:weather-night' :
    $theme === 'light' ? 'mdi:weather-sunny' :
    'mdi:theme-light-dark'
  );

  // Header config from the current dashboard (or defaults). While editing, the
  // header shows the edit session's draft (the Header dialog edits the draft).
  let pageDashboard = $derived($currentRoute);
  let headerConfig = $derived(
    ($editMode && $session && pageDashboard && $session.dashboardId === pageDashboard.id
      ? $session.draft.header
      : pageDashboard?.header) as Header | undefined
  );
  // Home/Away (per browser, signed in or not): shown only on a dashboard with at least one tile that
  // has an away address (while editing, the draft's), so it is never a control that does nothing.
  let showAway = $derived(
    isDashboardPage &&
      dashboardHasAway($editMode && $session && pageDashboard && $session.dashboardId === pageDashboard.id ? $session.draft : pageDashboard)
  );
  // The header as the server sends it: absent = the HOPS logo and the dashboard's name.
  let showLeft = $derived(headerConfig?.left !== 'none');
  let showCenter = $derived(headerConfig?.title !== 'none');
  let leftText = $derived(headerConfig?.left === 'own' ? headerConfig.leftText : undefined);
  let centerTitle = $derived(headerConfig?.title === 'own' ? headerConfig.titleText : undefined);
  /** The title: the header's own, else the dashboard's name — centred in the bar. */
  let titleText = $derived(showCenter ? centerTitle || pageDashboard?.name || '' : '');
  /** On a dashboard the title is the switcher for everyone, signed in or not, on a phone and a computer
   *  alike (Task 92 for phones, owner ruling 2026-11-20; computers too, owner 2026-11-23): a viewer's list holds
   *  only the dashboards they can open (the server leaves out Admin only ones).
   *  With the title hidden (the header's title "none"), an admin on a computer still gets a compact
   *  "Dashboards ▾" in the title's place; otherwise there is none. */
  let showSwitcher = $derived(isDashboardPage && (titleText ? true : !phone && $isAuthenticated));
  $effect(() => {
    if (!showSwitcher) untrack(() => closeSwitcher());
  });
  // ---- the bar never outgrows the screen, and the title stays centred: the lowest level of
  // compaction (CSS .c1–.c7) at which the bar fits, the title is whole and it sits in the bar's centre.
  // When no level centres it (a long title on a phone), the lowest level at which the bar fits with the
  // title whole — the title then sits as near the centre as the wider side allows, never overlapping
  // it; controls are never dropped for a centring that cannot happen. Measured on the bar's own width (a window resize) and whenever what it holds changes; all before
  // the next paint (a ResizeObserver callback, then microtasks), so no level flashes. The bar's width
  // never depends on the level, so this never loops. Nothing is hidden or moved into a menu but the
  // levels' own (least useful first); the text-size buttons never hide from a wider screen's bar. On a
  // phone (480 px and narrower, Task 91) the text size, theme, Help and About live in the ☰ menu instead
  // (text size always there, so a user who enlarged the text can always make it smaller); the levels then
  // only take the gaps, the version and the title's size.
  const MAX_COMPACT = 7;
  /** The level at which Help and About leave the bar for a ☰ menu (Task 193; before, they were hidden here).
   *  fitBar measures each level as drawn, so the ☰ button's own width is counted. */
  const HELP_MENU_LEVEL = 5;
  let navContentEl = $state<HTMLElement | null>(null);
  let titleEl = $state<HTMLElement | null>(null);
  let compact = $state(0);
  /** Wider than a phone and short of room: Help and About are in ☰ (a phone's ☰ always holds them). */
  let helpInMenu = $derived(!phone && compact >= HELP_MENU_LEVEL);
  let fitting = false;
  let fitAgain = false;
  /** While fitBar measures, the controls' transitions are off: a button mid-animation (a padding or
   *  width easing to a level's value) would be measured at a size it is about to leave. */
  let measuring = $state(false);
  /** How the bar sits now: fits (no sideways overflow, the title whole) and centred (the title's middle
   *  on the bar's). No title: centred trivially. `spills`: the bar or its centre box overflows sideways. */
  function barState(): { fits: boolean; centred: boolean; spills: boolean } {
    const bar = navContentEl;
    if (!bar) return { fits: true, centred: true, spills: false };
    let spills = bar.scrollWidth > bar.clientWidth + 0.5;
    // The compact "Dashboards ▾" never shrinks: squeezed, it spills out of the centre box.
    const center = bar.querySelector<HTMLElement>('.nav-center');
    if (center && center.scrollWidth > center.clientWidth + 0.5) spills = true;
    let fits = !spills;
    const title = titleEl;
    if (!title) return { fits, centred: true, spills };
    const text = title.querySelector<HTMLElement>('.title-text');
    if (text && text.scrollWidth > text.clientWidth + 0.5) fits = false;
    // To the sub-pixel too: scrollWidth and clientWidth are whole pixels, so a title cut by less than one
    // (a 63.6 px box for 64.0 px of text, its ellipsis drawn) would pass as whole. A Range measures the whole
    // text even where it is cut (Task 193 review F1).
    if (fits && text && typeof document.createRange === 'function') {
      const range = document.createRange();
      range.selectNodeContents(text);
      const tcs = getComputedStyle(text);
      const box = text.getBoundingClientRect().width - (parseFloat(tcs.paddingLeft) || 0) - (parseFloat(tcs.paddingRight) || 0);
      const whole = typeof range.getBoundingClientRect === 'function' ? range.getBoundingClientRect().width : 0;
      if (box > 0 && whole > box + 0.05) fits = false;
    }
    const cs = getComputedStyle(bar);
    const b = bar.getBoundingClientRect();
    const t = title.getBoundingClientRect();
    const barMid = (b.left + (parseFloat(cs.paddingLeft) || 0) + b.right - (parseFloat(cs.paddingRight) || 0)) / 2;
    return { fits, centred: Math.abs((t.left + t.right) / 2 - barMid) <= 0.5, spills };
  }
  async function fitBar() {
    if (!navContentEl) return;
    if (fitting) {
      fitAgain = true;
      return;
    }
    fitting = true;
    // A wide ☰ open: the levels tried below draw Help and About as buttons, so its menu would be drawn again
    // with focus lost to the page. Close it, and focus goes to ☰ once the bar is settled (review F3).
    const menuHadFocus = !phone && navMenuOpen && !!navMenuEl?.contains(document.activeElement);
    if (!phone && navMenuOpen) navMenuOpen = false;
    measuring = true;
    try {
      do {
        fitAgain = false;
        let best = -1;
        let fallback = -1;
        for (let level = 0; level <= MAX_COMPACT; level++) {
          compact = level;
          await tick();
          const { fits, centred } = barState();
          if (fits && centred) {
            best = level;
            break;
          }
          if (fits && fallback < 0) fallback = level;
        }
        // Nothing fits: the last level, the title shortened.
        const pick = best >= 0 ? best : fallback >= 0 ? fallback : MAX_COMPACT;
        if (compact !== pick) {
          compact = pick;
          await tick();
        }
      } while (fitAgain);
    } finally {
      fitting = false;
      measuring = false;
    }
    if (menuHadFocus) {
      await tick();
      navMenuBtn?.focus();
    }
  }
  $effect(() => {
    if (!navContentEl || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => void fitBar());
    ro.observe(navContentEl);
    return () => ro.disconnect();
  });
  // Web fonts change the title's width without resizing the bar: fit again once they load.
  $effect(() => {
    if (typeof document === 'undefined' || !document.fonts) return;
    const fonts = document.fonts;
    const refit = () => void fitBar();
    let live = true;
    void fonts.ready.then(() => {
      if (live) refit();
    });
    fonts.addEventListener('loadingdone', refit);
    return () => {
      live = false;
      fonts.removeEventListener('loadingdone', refit);
    };
  });
  // ---- phones (480 px and narrower, the bar's phone width): one ☰ menu (Task 91) holds Text size, Theme,
  // Help and About, so the bar keeps only the logo, the status dot, the title, Home/Away, Search and ☰
  // (Task 92: a narrow screen shows dashboards only, no editing, Settings or signing in). It copies the
  // dashboard switcher above: Enter, Space or ArrowDown opens it on its first item (ArrowUp on the last); the arrows, Home and End move (wrapping); Escape closes it and focus
  // returns to ☰; Tab, a press outside, another page or a wider screen closes it. The text-size buttons
  // keep it open (a user often steps more than once); every other item closes it and acts.
  let navMenuOpen = $state(false);
  let navMenuBtn = $state<HTMLButtonElement | null>(null);
  let navMenuEl = $state<HTMLElement | null>(null);
  /** Keeps the open menu on screen: px it is moved sideways from its place under ☰. */
  let navMenuShift = $state(0);
  const navMenuItems = () =>
    Array.from(navMenuEl?.querySelectorAll<HTMLElement>('[role="menuitem"]:not(:disabled)') ?? []);
  async function openNavMenu(focus: 'first' | 'last') {
    navMenuShift = 0;
    menuPageWidth = visibleView().width;
    navMenuOpen = true;
    await tick();
    if (navMenuEl) {
      const r = navMenuEl.getBoundingClientRect();
      const view = menuPageWidth;
      const margin = 8;
      if (r.left < margin) navMenuShift = margin - r.left;
      else if (r.right > view - margin) navMenuShift = Math.max(margin - r.left, view - margin - r.right);
    }
    const items = navMenuItems();
    (focus === 'last' ? items[items.length - 1] : items[0])?.focus();
  }
  function closeNavMenu(refocus = false) {
    if (!navMenuOpen) return;
    navMenuOpen = false;
    if (refocus) navMenuBtn?.focus();
  }
  function onNavMenuBtnKey(e: KeyboardEvent) {
    if (e.key === 'ArrowDown' || e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      e.stopPropagation();
      void openNavMenu('first');
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      e.stopPropagation();
      void openNavMenu('last');
    } else if (e.key === 'Escape' && navMenuOpen) {
      e.preventDefault();
      e.stopPropagation();
      closeNavMenu(true);
    }
  }
  function onNavMenuKey(e: KeyboardEvent) {
    const items = navMenuItems();
    const at = items.indexOf(document.activeElement as HTMLElement);
    // The menu's keys are its own (the page's shortcuts, e.g. arrow-key tile moves, never see them).
    const go = (i: number) => {
      e.preventDefault();
      e.stopPropagation();
      items[(i + items.length) % items.length]?.focus();
    };
    if (e.key === 'ArrowDown') go(at + 1);
    else if (e.key === 'ArrowUp') go(at - 1);
    else if (e.key === 'Home') go(0);
    else if (e.key === 'End') go(items.length - 1);
    else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      closeNavMenu(true);
    } else if (e.key === 'Enter' || e.key === ' ') {
      e.stopPropagation(); // the button's own Enter and Space press it
    } else if (e.key === 'Tab') closeNavMenu();
  }
  /** A menu item that acts: the menu closes first. */
  function fromMenu(run: () => unknown) {
    return () => {
      // ☰ takes focus first, so a dialog opened from the menu returns focus to ☰ when it closes (as the
      // bar's own Theme, Help and About buttons get it back).
      closeNavMenu(true);
      void run();
    };
  }
  // A disabled text-size button can't hold focus: at the end of the range, focus moves to the other one.
  function textSizeFromMenu(step: () => void) {
    step();
    void tick().then(() => {
      if (navMenuOpen && document.activeElement instanceof HTMLButtonElement && document.activeElement.disabled) navMenuItems()[0]?.focus();
    });
  }
  // Going to another page, or no ☰ any more (wider than a phone with room for Help and About), closes it.
  $effect(() => {
    void currentPath;
    untrack(() => closeNavMenu());
  });
  // (Not while fitBar tries each level in turn: only the level it settles on counts.)
  $effect(() => {
    if (!phone && !helpInMenu && !measuring) untrack(() => closeNavMenu());
  });

  // What the bar holds: edit mode, signed in or not, the page, the title, the text size.
  $effect(() => {
    void [$editMode, $isAuthenticated, buttonsHidden, showGear, isDashboardPage, showLeft, showCenter, leftText, titleText, showSwitcher, $textSize, showAway, $awayMode, phone];
    untrack(() => void fitBar());
  });
</script>

{#snippet navMenu(full: boolean)}
  <!-- ☰ (Tasks 91 and 92, 193): on a phone it holds Text size, Theme, Help and About; on a wider screen whose bar
       has run out of room, Help and About only (owner, 2026-11-27: "When the bar runs out of room, a ☰ button
       appears and Help and About move into it, exactly as on phones."). Its look and keys are the dashboard
       switcher's. -->
  <div class="nav-menu">
    <button
      type="button"
      class="nav-menu-btn"
      bind:this={navMenuBtn}
      aria-label="Menu"
      title="Menu"
      aria-haspopup="menu"
      aria-expanded={navMenuOpen}
      aria-controls={navMenuOpen ? 'nav-phone-menu' : undefined}
      onclick={() => (navMenuOpen ? closeNavMenu() : void openNavMenu('first'))}
      onkeydown={onNavMenuBtnKey}
    >
      <span class="icon-wrapper">
        <Icon icon="mdi:menu" width="32" height="32" />
      </span>
      {#if newerDot}
        <!-- About's dot, on ☰ too: a newer HOPS is out. -->
        <span class="newer-dot" data-testid="menu-newer-dot" aria-hidden="true"></span>
      {/if}
    </button>
    {#if navMenuOpen}
      <!-- svelte-ignore a11y_interactive_supports_focus -->
      <div
        class="switcher-menu nav-menu-list"
        id="nav-phone-menu"
        role="menu"
        aria-label="Menu"
        style:--menu-shift="{navMenuShift}px"
        style:--page-width={menuPageWidth ? `${menuPageWidth}px` : null}
        bind:this={navMenuEl}
        onkeydown={onNavMenuKey}
      >
        {#if full}
          <div class="switcher-item nav-menu-row" role="group" aria-label="Text size: {textSizeConfigs[$textSize].label}">
            <span class="switcher-mark" aria-hidden="true"><Icon icon="mdi:format-size" width="18" height="18" /></span>
            <span class="switcher-name">Text size</span>
            <span class="text-size-controls" title="Text size: {textSizeConfigs[$textSize].label}">
              <button
                type="button"
                role="menuitem"
                tabindex="-1"
                onclick={() => textSizeFromMenu(decreaseTextSize)}
                class="text-size-btn"
                disabled={!canDecrease($textSize)}
                aria-label="Decrease text size"
                title="Decrease text size"
              >
                <span class="text-size-icon small">A</span>
                <Icon icon="mdi:arrow-down" width="10" height="10" class="text-size-arrow" />
              </button>
              <button
                type="button"
                role="menuitem"
                tabindex="-1"
                onclick={() => textSizeFromMenu(increaseTextSize)}
                class="text-size-btn"
                disabled={!canIncrease($textSize)}
                aria-label="Increase text size"
                title="Increase text size"
              >
                <span class="text-size-icon large">A</span>
                <Icon icon="mdi:arrow-up" width="10" height="10" class="text-size-arrow" />
              </button>
            </span>
          </div>
          <button type="button" role="menuitem" tabindex="-1" class="switcher-item nav-menu-item" onclick={fromMenu(() => (showThemePicker = true))}>
            <span class="switcher-mark" aria-hidden="true"><Icon icon={themeIcon} width="18" height="18" /></span>
            <span class="switcher-name">Theme</span>
          </button>
        {/if}
        <!-- Help and About are for everyone, signed in or not (owner, 2026-11-27); only the newer-version
             dot is the admin's. -->
        <button type="button" role="menuitem" tabindex="-1" class="switcher-item nav-menu-item" onclick={fromMenu(() => (showHelp = true))}>
          <span class="switcher-mark" aria-hidden="true"><Icon icon="mdi:help-circle-outline" width="18" height="18" /></span>
          <span class="switcher-name">Help</span>
        </button>
        <button
          type="button"
          role="menuitem"
          tabindex="-1"
          class="switcher-item nav-menu-item"
          aria-label={newerDot ? ABOUT_LABEL_NEWER : ABOUT_LABEL}
          title={newerDot ? ABOUT_LABEL_NEWER : undefined}
          onclick={fromMenu(() => (showAbout = true))}
        >
          <span class="switcher-mark" aria-hidden="true"><Icon icon="mdi:information-outline" width="18" height="18" /></span>
          <span class="switcher-name">{ABOUT_LABEL}</span>
          {#if newerDot}<span class="menu-dot" aria-hidden="true"></span>{/if}
        </button>
      </div>
    {/if}
  </div>
{/snippet}

<svelte:window onpointerdown={onWindowPointerDown} />

<nav class="navbar">
  <div
    class="nav-content"
    class:c1={compact >= 1}
    class:c2={compact >= 2}
    class:c3={compact >= 3}
    class:c4={compact >= 4}
    class:c5={compact >= 5}
    class:c6={compact >= 6}
    class:c7={compact >= 7}
    class:measuring
    bind:this={navContentEl}
  >
    <div class="nav-left">
      {#if showLeft}
        {#if leftText}
          <div class="custom-text">{leftText}</div>
        {:else}
          <a href="/" class="logo" onclick={handleLogoClick}>
            <img src="/logo.svg" alt="HOPS" />
            <span class="wordmark">HOPS</span>
            <span class="version">v{shownVersion}</span>
          </a>
        {/if}
      {/if}
      <!-- The backend status dot sits next to the logo. Without the logo (section hidden or custom
           text) it only appears when HOPS can't reach its server (offline / degraded). -->
      <BackendStatus quietWhenOk={!showLeft || !!leftText} />
    </div>

    <!-- The title, centred. Signed in, it is the dashboard switcher; with the title
         hidden, a compact "Dashboards ▾" switcher takes its place. On a narrow screen it is the switcher
         for everyone, and with the title hidden nothing is there (Task 92). -->
    {#snippet switcherButton(label: string, compactLabel: boolean)}
      <button
        type="button"
        class="switcher-btn"
        bind:this={switcherBtn}
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={switcherOpen}
        aria-controls={switcherOpen ? 'nav-switcher-menu' : undefined}
        title={label}
        onclick={() => (switcherOpen ? closeSwitcher() : void openSwitcher('current'))}
        onkeydown={onSwitcherKey}
      >
        {#if compactLabel}
          <!-- A phone's tightest levels show the icon in place of the word (the name keeps it). -->
          <Icon icon="mdi:view-dashboard-outline" class="switcher-compact-icon" width="24" height="24" />
          <span class="switcher-compact-text">Dashboards</span>
        {:else}
          <!-- Shortened with an ellipsis on a narrow bar: the full title is its tooltip (never silent). -->
          <span class="title-text" title={titleText}>{titleText}</span>
        {/if}
        <Icon icon="mdi:chevron-down" class="switcher-chevron" width="1em" height="1em" />
      </button>
    {/snippet}
    <div class="nav-center">
      {#if titleText}
        <h1 class="center-title" bind:this={titleEl} title={showSwitcher ? undefined : titleText}>
          {#if showSwitcher}
            {@render switcherButton(`${titleText} — switch dashboard`, false)}
          {:else}
            <span class="title-text" title={titleText}>{titleText}</span>
          {/if}
        </h1>
      {:else if showSwitcher}
        <!-- Not a title (no h1): the bar's centring treats it as no title (fitBar). -->
        <div class="switcher-compact">
          {@render switcherButton('Dashboards — switch dashboard', true)}
        </div>
      {/if}
      {#if showSwitcher && switcherOpen}
        <!-- svelte-ignore a11y_interactive_supports_focus -->
        <div
          class="switcher-menu"
          id="nav-switcher-menu"
          role="menu"
          aria-label="Dashboards"
          style:--menu-shift="{menuShift}px"
          style:--page-width={menuPageWidth ? `${menuPageWidth}px` : null}
          bind:this={switcherMenu}
          onkeydown={onSwitcherMenuKey}
        >
          {#each navDashboards as dashboard (dashboard.id)}
            <a
              href={dashboard.path}
              role="menuitem"
              tabindex="-1"
              class="switcher-item"
              class:active={currentPath === dashboard.path}
              aria-current={currentPath === dashboard.path ? 'page' : undefined}
              onclick={() => closeSwitcher()}
            >
              <span class="switcher-mark" aria-hidden="true">
                {#if currentPath === dashboard.path}<Icon icon="mdi:check" width="18" height="18" />{/if}
              </span>
              <span class="switcher-name">{dashboard.name}</span>
              {#if dashboard.adminOnly}<span class="badge badge--neutral" data-admin-only>Admin only</span>{/if}
            </a>
          {/each}
        </div>
      {/if}
    </div>

    <div class="nav-right">
      {#if showAway}
        <!-- Home/Away: which address tiles open in this browser. Away is a filled, labelled pill at
             every width, so the state is never just an icon. -->
        <button
          type="button"
          class="away-toggle"
          class:away={$awayMode}
          onclick={() => setAway(!$awayMode)}
          title={$awayMode
            ? 'Away: tiles open their away address (status is still checked at the home address). Click for Home.'
            : 'Home: tiles open their home address. Click for Away (your Tailscale, VPN or public address).'}
          aria-label={$awayMode ? 'Away mode on: tiles open away addresses. Switch to Home' : 'Home mode: tiles open home addresses. Switch to Away'}
        >
          <Icon icon={$awayMode ? 'mdi:earth' : 'mdi:home-outline'} width="24" height="24" />
          <span class="away-label">{$awayMode ? 'Away' : 'Home'}</span>
        </button>
      {/if}
      <button type="button" onclick={() => onSearch?.()} class="search-btn" title="Search (/)" aria-label="Search">
        <span class="icon-wrapper">
          <Icon icon="mdi:magnify" width="32" height="32" />
        </span>
      </button>

      {#if phone}
        {@render navMenu(true)}
      {:else}
      <!-- Text size and theme: on every page the bar is on, Settings included (Task 40) — the same choice
           (this browser's) everywhere, so Settings follows them too. -->
      <div class="text-size">
        <div class="text-size-controls" title="Text size: {textSizeConfigs[$textSize].label}">
          <button
            onclick={decreaseTextSize}
            class="text-size-btn"
            disabled={!canDecrease($textSize)}
            aria-label="Decrease text size"
            title="Decrease text size"
          >
            <span class="text-size-icon small">A</span>
            <Icon icon="mdi:arrow-down" width="10" height="10" class="text-size-arrow" />
          </button>
          <button
            onclick={increaseTextSize}
            class="text-size-btn"
            disabled={!canIncrease($textSize)}
            aria-label="Increase text size"
            title="Increase text size"
          >
            <span class="text-size-icon large">A</span>
            <Icon icon="mdi:arrow-up" width="10" height="10" class="text-size-arrow" />
          </button>
        </div>
      </div>
      <button onclick={() => showThemePicker = true} class="theme-toggle" title="Theme settings" aria-label="Theme settings">
        <span class="icon-wrapper">
          <Icon icon={themeIcon} width="32" height="32" />
        </span>
      </button>

      {#if $editMode && isDashboardPage && !tooNarrow}
        <button onclick={() => showExport = true} class="export-btn" title="Export dashboards (all, or one)" aria-label="Export dashboards">
          <span class="icon-wrapper">
            <Icon icon="mdi:export" width="32" height="32" />
          </span>
        </button>
      {/if}

      {#if helpInMenu}
        <!-- Short of room: Help and About move into ☰, as on a phone (owner, 2026-11-27). -->
        {@render navMenu(false)}
      {:else}
        <!-- Help and About are for everyone, signed in or not (owner, 2026-11-27); only the newer-version dot
             is the admin's. -->
        <button onclick={() => showHelp = true} class="help-btn" title="Help" aria-label="Help">
          <span class="icon-wrapper">
            <Icon icon="mdi:help-circle-outline" width="32" height="32" />
          </span>
        </button>

        <button onclick={() => showAbout = true} class="about-btn" title={newerDot ? ABOUT_LABEL_NEWER : ABOUT_LABEL} aria-label={newerDot ? ABOUT_LABEL_NEWER : ABOUT_LABEL}>
          <span class="icon-wrapper">
            <Icon icon="mdi:information-outline" width="32" height="32" />
          </span>
          {#if newerDot}
            <span class="newer-dot" data-testid="newer-dot" aria-hidden="true"></span>
          {/if}
        </button>
      {/if}

      {#if showPencil}
        <button
          onclick={handlePencil}
          class="edit-toggle"
          class:active={$editMode}
          aria-disabled={pencilBusy}
          aria-busy={pencilBusy}
          title={pencilWait || ($editEntry?.busy ? "Loading the other dashboards…" : $editMode ? "Exit edit mode" : $isAuthenticated ? "Enter edit mode" : tooNarrow ? "Sign in" : "Sign in to edit this dashboard")}
          aria-label={$editMode ? "Exit edit mode" : !$isAuthenticated && tooNarrow ? "Sign in" : "Enter edit mode"}
        >
          {#if pencilBusy}
            <Icon icon="mdi:loading" width="32" height="32" class="spin" />
          {:else}
            <Icon icon={$editMode ? 'mdi:pencil-off' : 'mdi:pencil'} width="32" height="32" />
          {/if}
          {#if $editMode}
            <span class="edit-label">Editing</span>
          {/if}
        </button>
      {/if}

      {#if showTooNarrowNote}
        <!-- Too narrow to edit (Task 109): a dimmed control (aria-disabled, never disabled, so it keeps focus
             and presses) with its reason as its hover and screen-reader name (rulebook 18), in the pencil's
             place. A click, tap or Enter shows the same words as a short message (fix round 1: touch has no
             hover). -->
        <button
          type="button"
          class="edit-too-narrow"
          data-testid="edit-too-narrow"
          aria-disabled="true"
          title={EDIT_TOO_NARROW_TEXT}
          aria-label={EDIT_TOO_NARROW_TEXT}
          onclick={sayTooNarrow}
        >
          <Icon icon="mdi:arrow-expand-horizontal" width="32" height="32" />
        </button>
      {/if}

      {/if}

      <!-- Settings is the admin home; logged out, it asks for the password in place. Signed in, the green dot
           says so, and so do its hover and screen-reader name (Task 181): the state isn't shown by colour only.
           Not known (the check couldn't say) is not signed in here, so it never claims to be. -->
      {#if showGear && !phone}
        <a href="/settings" class="admin-link" title={gearName} aria-label={gearName}>
          <Icon icon="mdi:cog" width="32" height="32" />
          {#if $isAuthenticated}
            <span class="admin-badge"></span>
          {/if}
        </a>
      {/if}

      {#if $isAuthenticated && !phone}
        <button type="button" onclick={handleLogout} class="logout-btn" title="Sign out" aria-label="Sign out">
          <Icon icon="mdi:logout" width="18" height="18" />
          <span class="logout-label">Sign out</span>
        </button>
      {/if}
    </div>
  </div>
</nav>

{#if showThemePicker}
  <ThemePickerModal onClose={() => showThemePicker = false} />
{/if}

{#if showExport}
  <ExportModal onClose={() => showExport = false} />
{/if}

{#if showHelp}
  <HelpModal onClose={() => showHelp = false} />
{/if}

{#if showAbout}
  <AboutModal onClose={() => showAbout = false} />
{/if}

{#if showLogin}
  <LoginDialog onSuccess={handleLoginSuccess} onCancel={() => (loginPath = null)} />
{/if}

<style>
  .navbar {
    background: var(--bg-secondary);
    border-bottom: 1px solid var(--border);
    position: sticky;
    top: 0;
    z-index: var(--z-navbar);
    backdrop-filter: blur(10px);
    /* On iOS standalone PWA the notch sits over the top of the navbar.
       Add the safe-area inset so brand + actions stay clear. */
    padding-top: env(safe-area-inset-top, 0);
  }

  .nav-content {
    /* The full width, with the same 2rem side gutter as the tab bar and canvas below, so the logo
       lines up with the first tab and the controls with the canvas's right edge. Match the navbar
       safe-area on the sides too, so the brand/actions don't sit under the rounded screen corners. */
    padding: 0 max(2rem, env(safe-area-inset-left, 0)) 0 max(2rem, env(safe-area-inset-right, 0));
    /* The logo, the title, the right-hand controls. The two sides share the spare width
       equally (flex: 1 1 0), so the title sits in the bar's centre; a side never shrinks below its
       own content, so when one is too wide the title moves over rather than overlap it, and fitBar
       compacts the controls until it is centred again (or the levels run out). */
    display: flex;
    align-items: center;
    gap: 2rem;
    height: var(--navbar-bar);
  }

  .nav-left {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    justify-content: flex-start;
    flex: 1 1 0;
  }

  .nav-left .logo {
    flex-shrink: 0;
  }

  /* The title's box: only as wide as the title (it shrinks, with an ellipsis, before anything
     overlaps); the switcher's menu hangs below it. */
  .nav-center {
    position: relative;
    display: flex;
    justify-content: center;
    flex: 0 1 auto;
    min-width: 0;
  }

  .center-title {
    display: flex;
    min-width: 0;
    margin: 0;
    font-size: 1.5rem;
    font-weight: 600;
    color: var(--text-primary);
    white-space: nowrap;
  }

  .title-text {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  /* Signed in: the title is the switcher's button — the title's own look, plus a chevron. */
  .switcher-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.125rem;
    min-width: 0;
    max-width: 100%;
    padding: 0.125rem 0.25rem 0.125rem 0.5rem;
    border: none;
    border-radius: 0.5rem;
    background: transparent;
    color: inherit;
    font: inherit;
    cursor: pointer;
    transition: background 0.2s;
  }

  /* The title hidden: a compact "Dashboards ▾", smaller than a title, never shrinking. */
  .switcher-compact {
    display: flex;
    flex: none;
    font-size: 1rem;
    font-weight: 600;
    color: var(--text-primary);
    white-space: nowrap;
  }

  .switcher-btn :global(.switcher-compact-icon) {
    display: none;
    flex: none;
  }

  .switcher-btn:hover,
  .switcher-btn[aria-expanded='true'] {
    background: var(--bg-tertiary);
  }

  .switcher-btn:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .switcher-btn :global(.switcher-chevron) {
    flex: none;
    color: var(--text-secondary);
  }

  .switcher-menu {
    position: absolute;
    top: calc(100% + 0.5rem);
    left: 50%;
    transform: translateX(calc(-50% + var(--menu-shift, 0px)));
    z-index: 1;
    display: flex;
    flex-direction: column;
    min-width: 12rem;
    /* The page's width (set when it opens: the window less the scrollbar's room), never 100vw, which has that room; at
       least 8 px clear each side (review 2, finding 7). */
    max-width: min(20rem, calc(var(--page-width, 100vw) - max(1rem, 16px)));
    max-height: min(60vh, 24rem);
    overflow-y: auto;
    padding: 0.25rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    box-shadow: 0 8px 24px var(--shadow);
  }

  .switcher-item {
    display: flex;
    align-items: center;
    gap: 0.375rem;
    padding: 0.5rem 0.75rem 0.5rem 0.375rem;
    border-radius: 0.375rem;
    color: var(--text-secondary);
    font-weight: 500;
    text-decoration: none;
    white-space: nowrap;
  }

  .switcher-mark {
    display: inline-flex;
    flex: none;
    width: 18px;
  }

  .switcher-name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .switcher-item:hover,
  .switcher-item:focus-visible {
    background: var(--bg-tertiary);
    color: var(--text-primary);
    outline: none;
  }

  /* The current dashboard: marked (the tick) and in the accent colour. */
  .switcher-item.active {
    background: var(--accent-solid);
    color: var(--on-accent);
  }

  /* The Admin only mark on the current row: the row's own text colour on the accent, outlined. The
     neutral badge's grey on its grey tint is under 2.5:1 there, and even a tint of this colour drops
     below 4.5:1 on several presets; this is --on-accent on --accent-solid, >= 4.5:1 in every preset. */
  .switcher-item.active .badge {
    color: var(--on-accent);
    background: transparent;
    box-shadow: inset 0 0 0 1px currentColor;
  }

  .switcher-item.active:focus-visible {
    outline: 2px solid var(--text-primary);
    outline-offset: -2px;
  }

  .custom-text {
    font-size: 1.25rem;
    font-weight: 600;
    color: var(--text-primary);
  }

  .logo {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    text-decoration: none;
    color: var(--text-primary);
    font-weight: 600;
    font-size: 1.25rem;
  }

  .logo img {
    width: 52px;
    height: 52px;
  }

  .version {
    font-size: var(--font-tiny);
    font-weight: 500;
    color: var(--text-primary);
    background: var(--bg-primary);
    padding: 0.125rem 0.375rem;
    border-radius: 0.25rem;
    margin-left: 0.25rem;
    opacity: 0.8;
  }

  .nav-right {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 1rem;
    flex: 1 1 0;
  }

  .search-btn, .theme-toggle, .admin-link, .edit-toggle, .edit-too-narrow, .export-btn, .help-btn, .about-btn, .nav-menu-btn {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.5rem;
    width: 44px;
    height: 44px;
    border-radius: 50%;
    background: var(--bg-tertiary);
    color: var(--text-secondary);
    border: none;
    text-decoration: none;
    cursor: pointer;
    transition: all 0.2s;
    position: relative;
    font-size: 32px;
  }

  .icon-wrapper {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 32px;
  }

  .search-btn:hover, .theme-toggle:hover, .admin-link:hover, .edit-toggle:hover, .export-btn:hover, .help-btn:hover, .about-btn:hover,
  .nav-menu-btn:hover, .nav-menu-btn[aria-expanded='true'] {
    background: var(--accent-solid);
    color: var(--on-accent);
  }

  .edit-toggle {
    width: auto;
    padding: 0 1rem;
    border-radius: 2rem;
  }

  /* aria-disabled, not disabled: the busy pencil keeps keyboard focus. */
  .edit-toggle[aria-disabled='true'] {
    opacity: var(--disabled-opacity);
    cursor: progress;
  }

  /* Too narrow to edit (Task 109): a disabled control (rulebook 18) that says why on hover and focus. A
     disabled button never changes on hover. */
  .edit-too-narrow {
    opacity: var(--disabled-opacity);
    cursor: default;
  }

  .edit-toggle.active {
    background: var(--warning-solid);
    color: white;
  }

  .edit-label {
    font-size: var(--font-small);
    font-weight: 500;
  }

  /* Home/Away: a pill like the pencil's. Away is filled and labelled at every width. */
  .away-toggle {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.35rem;
    height: 44px;
    min-width: 44px;
    padding: 0 0.85rem;
    border-radius: 2rem;
    background: var(--bg-tertiary);
    color: var(--text-secondary);
    border: none;
    cursor: pointer;
    white-space: nowrap;
    flex-shrink: 0;
    transition: all 0.2s;
    font-size: var(--font-small);
    font-weight: 600;
  }

  .away-toggle:hover {
    background: var(--accent-solid);
    color: var(--on-accent);
  }

  .away-toggle.away {
    background: var(--warning-solid);
    color: white;
  }

  .c3 .away-toggle:not(.away) .away-label {
    display: none;
  }

  .c3 .away-toggle:not(.away) {
    padding: 0;
  }

  .c4 .away-toggle {
    height: 40px;
    min-width: 40px;
  }

  .c4 .away-toggle.away {
    padding: 0 0.6rem;
  }

  /* Small: a text button next to the gear, not another big round icon. */
  .logout-btn {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    height: 32px;
    padding: 0 0.7rem;
    border-radius: 1rem;
    border: 1px solid var(--border);
    background: transparent;
    color: var(--text-secondary);
    font-size: var(--font-tiny);
    cursor: pointer;
    white-space: nowrap;
    transition: all 0.2s;
  }

  .logout-btn:hover {
    background: var(--bg-tertiary);
    color: var(--text-primary);
  }

  /* A newer HOPS: the theme accent (not red, it is news, not a fault); absolute, so nothing moves. */
  .newer-dot {
    position: absolute;
    top: 6px;
    right: 6px;
    width: 10px;
    height: 10px;
    background: var(--accent-solid);
    border-radius: 50%;
    border: 2px solid var(--bg-secondary);
    pointer-events: none;
  }

  .admin-badge {
    position: absolute;
    top: 8px;
    right: 8px;
    width: 8px;
    height: 8px;
    background: var(--color-success);
    border-radius: 50%;
    border: 2px solid var(--bg-secondary);
  }

  .text-size-controls {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    background: var(--bg-tertiary);
    border-radius: 1.5rem;
    padding: 0.25rem;
  }

  .text-size-btn {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 32px;
    border-radius: 50%;
    background: transparent;
    color: var(--text-secondary);
    border: none;
    cursor: pointer;
    transition: all 0.2s;
    position: relative;
  }

  .text-size-btn:hover:not(:disabled) {
    background: var(--accent-solid);
    color: var(--on-accent);
  }

  .text-size-btn:disabled {
    opacity: var(--disabled-opacity);
    cursor: not-allowed;
  }

  .text-size-icon {
    font-weight: 700;
    font-family: serif;
    line-height: 1;
  }

  .text-size-icon.large {
    font-size: 16px;
  }

  .text-size-icon.small {
    font-size: 12px;
  }

  .text-size-btn :global(.text-size-arrow) {
    position: absolute;
    top: 4px;
    right: 4px;
  }

  /* Tablet: tighten gaps and shrink the dashboard center title */
  @media (max-width: 1024px) {
    .nav-content {
      gap: 1rem;
      padding: 0 0.75rem;
    }

    .nav-left {
      gap: 0.125rem;
    }

    .center-title {
      font-size: 1.25rem;
    }

    .nav-right {
      gap: 0.5rem;
    }
  }

  /* Mobile landscape / small tablet. The text-size buttons show here too (they never hide, at any
     width): on a phone (480 px and narrower) they are in the ☰ menu. */
  @media (max-width: 768px) {
    .center-title {
      font-size: 1.125rem;
    }

    .logo img {
      width: 40px;
      height: 40px;
    }
  }

  /* Mobile portrait (480 px and narrower): Text size, Theme, Help and About are in the ☰ menu, and there is
     no gear, sign out or Edit (Tasks 91 and 92; the `phone` flag in the script uses this same width). The
     HOPS wordmark drops (the logo image is still there for branding). */
  @media (max-width: 480px) {
    .nav-content {
      padding: 0 0.5rem;
      gap: 0.5rem;
    }

    .wordmark {
      display: none;
    }

    .center-title {
      font-size: 1rem;
    }

    /* Slightly smaller buttons (40px vs 44px default) so all icons fit
       on ~400px phones. Icons stay at their native 32px — leaves a clean
       4px ring of padding inside each button. */
    .search-btn,
    .nav-menu-btn {
      width: 40px;
      height: 40px;
    }

    /* The title's switcher: a 40 px tap target (its width is the title's, shortened to no less). */
    .switcher-btn {
      min-height: 40px;
      min-width: 40px;
    }

    /* The text-size buttons: each a 40 px tap target, the pair one pill with no padding or gap. */
    .text-size-controls {
      gap: 0;
      padding: 0;
      border-radius: 20px;
    }

    .text-size-btn {
      width: 40px;
      height: 40px;
    }

    /* Home/Away on a phone: a 40 px target; Home an icon, Away still a labelled pill. */
    .away-toggle {
      height: 40px;
      min-width: 40px;
      padding: 0 0.55rem;
    }

    .away-toggle:not(.away) {
      padding: 0;
    }

    .away-toggle:not(.away) .away-label {
      display: none;
    }
  }

  /* Tiny phones (<360px): drop the version chip to avoid horizontal overflow. */
  @media (max-width: 360px) {
    .version {
      display: none;
    }
  }
  /* The bar never outgrows the screen (the page never scrolls sideways), at any width
     or text size: while it would, it steps down one level at a time (fitBar), least useful first —
     tighter gaps, no "Editing" label, no wordmark, smaller buttons and Sign out as an icon, Help
     and About moved into a ☰ menu (Task 193: never hidden, signed in or not), smaller text-size buttons (a phone keeps them
     at 40 px and tightens the gaps, padding and the title's own chrome instead), and last the version
     (a phone: the title a touch smaller, a hidden title's "Dashboards" an icon). The text-size buttons
     are NEVER hidden, phones included (they are the only text-size control: a user who enlarged the
     text must always be able to make it smaller again; on a phone they are in the ☰ menu, Task 91). The
     pencil, gear and Sign out always stay (phones keep their own rules above; the signed-out buttons
     setting is not a level). */
  /* No level changes the bar's side padding (Task 38): the padding is where the logo sits, and edit mode
     (the Export button, "Editing") or signing in changes what the bar holds, so a level that took the
     padding moved the logo sideways when edit mode turned on or off. The levels take the gaps instead. */
  @media (min-width: 481px) {
    .nav-content.c1 {
      gap: 1rem;
    }

    .c1 .nav-left {
      gap: 0.125rem;
    }

    .c1 .nav-right {
      gap: 0.5rem;
    }
  }

  /* The "Editing" label goes before the HOPS name (Task 5.A8c, S6): it is edit mode's own, so the room edit mode
     needs is taken there first and the name beside the logo stays put between view and edit mode (R9). */
  .c2 .edit-label {
    display: none;
  }

  .c3 .wordmark {
    display: none;
  }

  .nav-content.c4 {
    gap: 0.375rem;
  }

  .c4 .nav-left {
    gap: 0.125rem;
  }

  .c4 .nav-right {
    gap: 0.25rem;
  }

  .c4 .search-btn,
  .c4 .theme-toggle,
  .c4 .admin-link,
  .c4 .export-btn,
  .c4 .help-btn,
  .c4 .about-btn,
  .c4 .edit-too-narrow,
  .c4 .nav-menu-btn {
    width: 40px;
    height: 40px;
  }

  .c4 .edit-toggle {
    height: 40px;
    padding: 0 0.6rem;
  }

  .c4 .logout-label {
    display: none;
  }

  .c4 .logout-btn {
    padding: 0 0.5rem;
  }

  .measuring :global(*) {
    transition: none !important;
  }

  /* Level 5 moves Help and About into ☰ (helpInMenu, Task 193): no CSS of its own. */

  /* Smaller, never hidden: still a 28 px tap target each (wider screens; a phone keeps 40 px). From level 6
     a wider bar also takes the phone's room around the controls (the gaps and the title's own chrome, below;
     never the side padding, Task 38), giving back what ☰ takes (Task 193 review F2). */
  @media (min-width: 481px) {
    .c6 .text-size-controls {
      gap: 0;
      padding: 0.125rem;
    }

    .c6 .text-size-btn {
      width: 28px;
      height: 28px;
    }

    .nav-content.c6 {
      gap: 0.25rem;
    }
  }

  .c6 .nav-left {
    gap: 0;
  }

  .c6 .nav-right {
    gap: 2px;
  }

  /* The title's own chrome: the switcher's padding and its chevron's gap. */
  .c6 .switcher-btn {
    gap: 0;
    padding: 0.125rem 0 0.125rem 0.25rem;
  }

  .nav-content.c7 {
    gap: 2px;
  }

  /* Phones: the controls never go under 40 px, so the last steps take the room from around them —
     the gaps and the bar's side padding. */
  @media (max-width: 480px) {
    .nav-content.c6 {
      gap: 0.25rem;
      padding: 0 0.25rem;
    }

    .c7 .center-title {
      font-size: var(--font-small);
    }

    /* The compact "Dashboards ▾" never shrinks, so at the last level it becomes an icon. */
    .c7 .switcher-compact-text {
      display: none;
    }

    .c7 .switcher-btn :global(.switcher-compact-icon) {
      display: block;
    }
  }

  .c7 .version {
    display: none;
  }

  /* The text-size buttons' wrapper: their own box in the bar. */
  .text-size {
    position: relative;
    display: flex;
    align-items: center;
  }

  /* A phone's ☰ (Task 91): its menu hangs below it, its right edge under ☰'s, in the switcher's look. */
  .nav-menu {
    position: relative;
    display: flex;
    align-items: center;
  }

  .nav-menu-list {
    left: auto;
    right: 0;
    transform: translateX(var(--menu-shift, 0px));
  }

  .nav-menu-item {
    width: 100%;
    border: none;
    background: transparent;
    font: inherit;
    text-align: left;
    cursor: pointer;
  }

  /* Text size: its word, then the same two 40 px buttons as the bar's, which keep the menu open. */
  .nav-menu-row {
    padding-top: 0.125rem;
    padding-bottom: 0.125rem;
  }

  .nav-menu-row:hover {
    background: transparent;
    color: var(--text-secondary);
  }

  .nav-menu-row .text-size-controls {
    margin-left: auto;
  }

  .nav-menu-row .text-size-btn:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }

  /* About's newer-version dot, in its row (the same dot as on ☰). */
  .menu-dot {
    flex: none;
    width: 10px;
    height: 10px;
    margin-left: auto;
    border-radius: 50%;
    background: var(--accent-solid);
  }
</style>
