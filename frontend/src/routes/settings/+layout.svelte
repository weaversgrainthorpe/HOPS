<script lang="ts">
  import { errorReason } from '#lib/utils/errors.ts';
  import OtherRestartWays from '#lib/components/shared/OtherRestartWays.svelte';
  import { onMount, onDestroy } from 'svelte';
  import { goto, afterNavigate } from '$app/navigation';
  import { page } from '$app/state';
  import Icon from '@iconify/svelte';
  import { toast } from '#lib/stores/toast.ts';
  import { isAuthenticated, authChecked, sessionUnsettled, mustChangePassword, logout, isAdminOnlyPath } from '#lib/stores/auth.ts';
  import { isBackendOffline, backendStatus } from '#lib/stores/backendStatus.ts';
  import { config, migrationFailure, refreshServerNotices, needsWholeConfig, ensureFullConfig } from '#lib/stores/config.ts';
  import OtherDashboardsStatus from '#lib/components/OtherDashboardsStatus.svelte';
  import LoginDialog from '#lib/components/LoginDialog.svelte';
  import SessionCheckNotice from '#lib/components/SessionCheckNotice.svelte';
  import ConnectionNotice from '#lib/components/shared/ConnectionNotice.svelte';
  import MigrationFailed from '#lib/components/MigrationFailed.svelte';
  import NoticesBanner from '#lib/components/NoticesBanner.svelte';
  import NeedsBiggerScreen from '#lib/components/NeedsBiggerScreen.svelte';
  import { phoneScreen, editTooNarrow, EDIT_TOO_NARROW_TEXT } from '#lib/stores/phoneScreen.ts';
  import { globalNav, onGroupLinkClick } from '#lib/settings/globalNav.ts';
  import { SECTIONS, DISCOVERY_PAGES, DASHBOARD_PAGES, DATABASE_PAGES, APP_TITLE, settingsDocumentTitle } from '#lib/settings/settingsPages.ts';

  // Settings is the one admin home, one page per section: this shell is shared
  // by all of them. It holds what every settings page needs: the sidebar, the MigrationFailed and
  // notices on top, and the sign-in. Logged out, ANY settings address asks for the password in
  // place (the same dialog as the dashboard pencil) and then shows that same page; Cancel goes
  // back where you came from. An expired session asks again, in place.

  let { children } = $props();

  // The sections and the Discovery, Dashboards and Database sub-lists: one list, whose labels are the pages'
  // titles (settingsPages.ts).
  const sections = SECTIONS;

  let pathname = $derived(page.url.pathname);
  const isCurrent = (href: string) => pathname === href || pathname.startsWith(`${href}/`);

  const discoveryPages = DISCOVERY_PAGES;
  let onDiscovery = $derived(isCurrent('/settings/discovery'));
  const dashboardPages = DASHBOARD_PAGES;
  let onDashboards = $derived(isCurrent('/settings/dashboards'));
  // The page in view: the longest address that matches, else the section's first page.
  const currentOf = (pages: Array<{ href: string }>, path: string) =>
    pages.filter((p) => path === p.href || path.startsWith(`${p.href}/`)).sort((x, y) => y.href.length - x.href.length)[0]?.href ?? pages[0].href;
  let discoveryCurrent = $derived(currentOf(discoveryPages, pathname));
  // Every settings page names itself in the browser tab ("Icons — HOPS"), from the same list as the
  // sidebar. Svelte doesn't put the title back when Settings is left, so leaving does.
  let documentTitle = $derived(settingsDocumentTitle(pathname));
  // Only a title Settings itself set: a page opened next may already have set its own.
  onDestroy(() => {
    if (typeof document !== 'undefined' && document.title === documentTitle) document.title = APP_TITLE;
  });
  let dashboardsCurrent = $derived(currentOf(dashboardPages, pathname));
  const databasePages = DATABASE_PAGES;
  let onDatabase = $derived(isCurrent('/settings/database'));
  let databaseCurrent = $derived(currentOf(databasePages, pathname));

  // The navbar's height: the phones' chip row sticks just under it (as on Global settings).
  let navbarH = $state(0);
  onMount(() => {
    const nav = document.querySelector('nav.navbar');
    if (!(nav instanceof HTMLElement) || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => (navbarH = nav.getBoundingClientRect().height));
    ro.observe(nav);
    return () => ro.disconnect();
  });

  // The menu scrolls by itself when it is taller than the window, so it follows the page: the item in view (a
  // section, or its group or page) is kept in the menu's own view. Never while the pointer is on the menu: you
  // are choosing there, and it must not move under you. Only the menu's own scroll position is set, so a page
  // that is gliding to a group is not stopped.
  let menuEl = $state<HTMLElement | null>(null);
  $effect(() => {
    void [pathname, $globalNav.active, $globalNav.groups];
    if (!menuEl || menuEl.matches(':hover')) return;
    const item = menuEl.querySelector('[aria-current="location"]') ?? menuEl.querySelector('[aria-current="page"]');
    if (!item) return;
    const menu = menuEl.getBoundingClientRect();
    const at = item.getBoundingClientRect();
    const spare = 8;
    if (at.top < menu.top + spare) menuEl.scrollTop -= menu.top + spare - at.top;
    else if (at.bottom > menu.bottom - spare) menuEl.scrollTop += at.bottom - (menu.bottom - spare);
  });

  // Where Cancel on the sign-in dialog goes: the page you came from, else "/". Never an admin
  // page (another settings page included): signed out, it would send you straight back here
  // (a loop you can't leave). The shell stays mounted across the settings pages, so moving
  // between them keeps the page you originally came from.
  let previous = $state<string | null>(null);
  afterNavigate((nav) => {
    const from = nav?.from?.url;
    if (from && !isAdminOnlyPath(from.pathname)) previous = from.pathname + from.search + from.hash;
  });

  // Set while Sign out runs: the page is being left, so neither the admin content nor a sign-in
  // dialog shows meanwhile.
  let leaving = $state(false);
  // The check couldn't say: SessionCheckNotice says why, and Sign in there opens the dialog anyway.
  let signInAnyway = $state(false);
  // Logged out (once the first auth check has answered — never on a guess): sign in here.
  let needsLogin = $derived($authChecked && !$isAuthenticated && (!$sessionUnsettled || signInAnyway));
  // The admin content needs a session and no pending forced password change (its dialog can't
  // be dismissed, and the server refuses the rest until it is done).
  let ready = $derived($authChecked && $isAuthenticated && !$mustChangePassword);
  // The sidebar and the page show together, only while signed in.
  let showShell = $derived(ready && !leaving);
  // Settings needs a window at least 720 px wide (Task 109; a phone, 480 px and narrower, Task 92, is inside
  // that): narrower, the bigger-screen panel shows instead. Opened narrow, nothing behind it is mounted or
  // loaded (no admin reads that a phone being signed out would answer with a second "signed out" message). A
  // window that turns narrow while a page is open keeps that page mounted, hidden behind the panel, so
  // nothing typed there is lost: widening shows it again as it was.
  let shellSeenWide = $state(false);
  $effect(() => {
    if (showShell && !$editTooNarrow) shellSeenWide = true;
    else if (!showShell) shellSeenWide = false;
  });
  let loadsAllowed = $derived(ready && !$editTooNarrow);

  function toDashboard() {
    const to = previous ?? '/';
    // An address that isn't one of HOPS's pages (a mistyped one you came from) opens as a full page load.
    void goto(to).catch(() => { location.href = to; });
  }

  // Too narrow for Settings but wide enough to sign in (481 to 719 px): the panel offers Sign in to someone who isn't
  // signed in, as this address is their only way in when the edit and Settings buttons are hidden from visitors
  // (Task 7.27). It opens on the button, never by itself; signed in, they go on to their dashboards. A dialog open
  // when the window becomes a phone's closes, and one that becomes wide enough gets Settings' own.
  let narrowSignIn = $state(false);
  $effect(() => {
    if (!$editTooNarrow || $phoneScreen) narrowSignIn = false;
  });

  // Backup problems are only sent to a signed-in admin, so the notices are read again once
  // signed in (the page may have loaded signed out). A failed read says so (refreshNotices).
  $effect(() => {
    if (loadsAllowed) void refreshServerNotices();
  });

  // Settings works on every dashboard: arriving from a dashboard page that holds only the index of
  // the others, or the signed-out view (loaded before signing in, without some tile settings), the
  // whole config is loaded first and the page waits for it (Loading… / Couldn't load…, with Retry),
  // never showing reports or lists, or saving, from part of it.
  let partialHeld = $derived(needsWholeConfig($config));
  function loadAll() {
    // A failure is shown by OtherDashboardsStatus (otherDashboards), not here.
    return ensureFullConfig().catch(() => undefined); // nsf: allow A failure is shown by OtherDashboardsStatus, with Retry.
  }
  $effect(() => {
    if (loadsAllowed && partialHeld) void loadAll();
  });

  async function handleLogout() {
    // logout() asks about unsaved edits first; false = the user kept editing.
    leaving = true;
    try {
      if (!(await logout())) {
        leaving = false;
        return;
      }
      await goto('/');
    } catch (e) {
      // Signed out but still here: say why, and show the sign-in dialog rather than an empty page.
      leaving = false;
      toast.error(`Signed out, but couldn't leave Settings: ${errorReason(e)}`);
    }
  }
</script>

<!-- One sub-list for every section that has one (Global settings' groups, Discovery's pages): the
     same markup and styles. `current` marks the link in view (aria-current="location"). -->
{#snippet subList(label: string, links: Array<{ href: string; label: string; id: string; onclick?: (e: MouseEvent) => void }>, current: string | null)}
  <ul class="sub-list" aria-label={label}>
    {#each links as l (l.id)}
      <li>
        <a
          class="sub-item"
          href={l.href}
          aria-current={current === l.id ? 'location' : undefined}
          onclick={l.onclick}
        >{l.label}</a>
      </li>
    {/each}
  </ul>
{/snippet}

<!-- Phones: a section's pages as a chip row on the page (the sidebar list is hidden). -->
{#snippet chipRow(label: string, pages: Array<{ href: string; label: string }>, current: string)}
  <nav class="group-chips" aria-label={label} style:--chips-top={navbarH ? `${navbarH}px` : undefined}>
    {#each pages as p (p.href)}
      <a
        class="group-chip"
        href={p.href}
        aria-current={current === p.href ? 'location' : undefined}
      >{p.label}</a>
    {/each}
  </nav>
{/snippet}

<svelte:head>
  <title>{documentTitle}</title>
</svelte:head>

{#if $editTooNarrow}
  <!-- Narrower than 720 px (Task 109), every Settings page shows this one panel instead, with no sidebar; signed
       out, it has Sign in. A phone (480 px and narrower, Task 92) shows dashboards only, with no sign-in, and
       keeps its own words. -->
  <NeedsBiggerScreen
    text={$phoneScreen ? 'Settings needs a bigger screen. Open HOPS on a tablet or computer to change things.' : EDIT_TOO_NARROW_TEXT}
    onBack={toDashboard}
    onSignIn={$authChecked && !$isAuthenticated && !$phoneScreen ? () => (narrowSignIn = true) : undefined}
  />
{/if}
{#if narrowSignIn && $editTooNarrow && !$phoneScreen}
  <LoginDialog
    intro="Sign in to open the dashboards that are for the admin only."
    onSuccess={() => {
      narrowSignIn = false;
      toDashboard();
    }}
    onCancel={() => (narrowSignIn = false)}
  />
{/if}
{#if !$editTooNarrow || shellSeenWide}
<div class="settings-shell" class:has-sidebar={showShell} hidden={$editTooNarrow} inert={$editTooNarrow}>
  {#if showShell}
    <aside class="sidebar">
      <div class="sidebar-inner" bind:this={menuEl}>
        <h1 class="sidebar-title">Settings</h1>
        <nav aria-label="Settings sections">
          <ul>
            {#each sections as sec (sec.href)}
              <li>
                <a
                  class="side-item"
                  href={sec.href}
                  aria-current={isCurrent(sec.href) ? 'page' : undefined}
                >
                  <Icon icon={sec.icon} width="18" />
                  <span>{sec.label}</span>
                </a>
                {#if sec.href === '/settings/global' && isCurrent(sec.href) && $globalNav.groups.length > 0}
                  <!-- Global settings' groups, only while on it; each jumps to its section. -->
                  {@render subList(
                    'Global settings groups',
                    $globalNav.groups.map((g) => ({ id: g.id, label: g.label, href: `/settings/global#${g.id}`, onclick: (e: MouseEvent) => onGroupLinkClick(e, g.id) })),
                    $globalNav.active
                  )}
                {:else if sec.href === '/settings/discovery' && onDiscovery}
                  <!-- Discovery's pages, while on any of them. -->
                  {@render subList(
                    'Discovery pages',
                    discoveryPages.map((d) => ({ id: d.href, label: d.label, href: d.href })),
                    discoveryCurrent
                  )}
                {:else if sec.href === '/settings/dashboards' && onDashboards}
                  <!-- Dashboards' pages, while on any of them. -->
                  {@render subList(
                    'Dashboards pages',
                    dashboardPages.map((d) => ({ id: d.href, label: d.label, href: d.href })),
                    dashboardsCurrent
                  )}
                {:else if sec.href === '/settings/database' && onDatabase}
                  <!-- Database's pages, while on any of them (Task 195). -->
                  {@render subList(
                    'Database pages',
                    databasePages.map((d) => ({ id: d.href, label: d.label, href: d.href })),
                    databaseCurrent
                  )}
                {/if}
              </li>
            {/each}
            <li class="logout-item">
              <button type="button" class="side-item" onclick={handleLogout}>
                <Icon icon="mdi:logout" width="18" />
                <span>Sign out</span>
              </button>
            </li>
          </ul>
        </nav>
      </div>
    </aside>
  {/if}

  <main class="settings-main">
    <div class="settings-content">
      {#if !showShell}
        <h1 class="page-title">Settings</h1>
      {/if}

      {#if $migrationFailure}
        <!-- On top: the stored data could not be upgraded, and HOPS changed nothing; the page says what to do (start the
             HOPS you had before), and Settings › Backups lists the backups to download. -->
        <MigrationFailed onSettingsPage signedIn={ready} onBackupsPage={page.url.pathname === '/settings/backups'} />
      {/if}

      {#if $isBackendOffline && !$sessionUnsettled}
        {#if $backendStatus.status === 'error'}
          <ConnectionNotice
            tone="error"
            icon="mdi:alert-circle-outline"
            title="The HOPS server is answering with errors"
            detail="Settings can't be changed until HOPS answers without errors. Click Retry. If this stays, restart HOPS the way you installed it (Other ways to restart HOPS, below): its Restart HOPS button may not work while it answers with errors."
            onretry={() => backendStatus.check()}
          />
          <div class="restart-ways" data-testid="error-restart-ways"><OtherRestartWays /></div>
        {:else}
          <ConnectionNotice
            title="Can't reach the HOPS server"
            detail="Settings can't be changed until HOPS answers. Check that HOPS is running, then press Retry."
            onretry={() => backendStatus.check()}
          />
        {/if}
      {/if}

      {#if leaving}
        <p class="muted" role="status">Signing out…</p>
      {:else if !$authChecked}
        <p class="muted" role="status">Checking sign-in…</p>
      {:else if $sessionUnsettled}
        <SessionCheckNotice waiting="Settings will open once HOPS can check your sign-in." onSignIn={() => (signInAnyway = true)} />
      {:else if needsLogin}
        <p class="muted">Sign in to manage HOPS.</p>
      {:else if $mustChangePassword}
        <p class="muted" role="status">Set a new password to continue.</p>
      {:else}
        {#if !$migrationFailure}
          <NoticesBanner />
        {/if}

        {#if onDiscovery}
          {@render chipRow('Discovery pages', discoveryPages, discoveryCurrent)}
        {:else if onDashboards}
          {@render chipRow('Dashboards pages', dashboardPages, dashboardsCurrent)}
        {:else if onDatabase}
          {@render chipRow('Database pages', databasePages, databaseCurrent)}
        {/if}

        {#if partialHeld}
          <OtherDashboardsStatus onRetry={loadAll} />
        {:else}
          <div class="page-body" class:greyed-out={$isBackendOffline} inert={$isBackendOffline}>
            {@render children()}
          </div>
        {/if}

      {/if}
    </div>
  </main>
</div>

{/if}

{#if needsLogin && !leaving && !$editTooNarrow}
  <LoginDialog intro="Sign in to open Settings." onSuccess={() => {}} onCancel={() => ($sessionUnsettled ? (signInAnyway = false) : toDashboard())} />
{/if}

<style>
  /* The sidebar follows the theme (owner, 2026-11-16: "otherwise why have a theme"): the theme's
     panel colour, page text, raised colour for hover and the accent for the current item. Checked
     for every preset in light and dark (settingsSidebarTheme.test.ts, settings-sidebar e2e):
       item text     --text-primary on --bg-secondary  >= 4.5:1
       hover         --text-primary on --bg-tertiary   >= 4.5:1
       current       --on-accent on --accent-solid      >= 4.5:1, and the current item's fill
                     --accent-solid on --bg-secondary   >= 3:1
       focus ring    --text-primary (as the item text) */
  /* Kept mounted behind the narrow screen's panel (Task 92): not shown. */
  .settings-shell[hidden] {
    display: none;
  }

  .settings-shell {
    --sb-bg: var(--bg-secondary);
    --sb-text: var(--text-primary);
    --sb-hover-bg: var(--bg-tertiary);
    --sb-hover-text: var(--text-primary);
    --sb-current-bg: var(--accent-solid);
    --sb-current-text: var(--on-accent);
    --sb-current-bar: var(--on-accent);
    --sb-sub-current-bar: var(--accent-solid);
    --sb-focus: var(--text-primary);
    --sb-border: var(--border);
    display: flex;
    align-items: stretch;
    min-height: calc(100vh - var(--navbar-bar));
    color: var(--text-primary);
  }

  .sidebar {
    flex: 0 0 15rem;
    background: var(--sb-bg);
    color: var(--sb-text);
    border-right: 1px solid var(--sb-border);
    padding: 1.5rem 0.75rem;
  }

  /* The menu stays in view below the sticky navbar while a long page scrolls. Taller than the window, it scrolls
     by itself, with a scrollbar at the sidebar's edge that always shows (so you can see there is more). The bar's
     room is always kept, in place of part of the padding, so the items don't move when a sub-list opens. */
  .sidebar-inner {
    --sb-bar: 10px;
    position: sticky;
    top: 5.5rem;
    max-height: calc(100vh - var(--navbar-height) - 1.5rem - 0.5rem);
    margin-inline: -0.75rem;
    padding-inline: 0.75rem calc(0.75rem - var(--sb-bar) + 4px);
    padding-bottom: 4px; /* the last item clears the edge when scrolled to the end */
    overflow-x: hidden;
    overflow-y: auto;
    scrollbar-gutter: stable;
    scrollbar-color: auto; /* not the page's: its own, below (app.css body) */
  }

  /* In every scrollbar's colours (--scrollbar-thumb is >= 3:1 on --bg-primary in every theme). */
  .sidebar-inner::-webkit-scrollbar {
    width: var(--sb-bar);
  }
  .sidebar-inner::-webkit-scrollbar-track {
    background: var(--bg-primary);
  }
  .sidebar-inner::-webkit-scrollbar-thumb {
    background: var(--scrollbar-thumb);
    border-radius: 5px;
  }
  @supports not selector(::-webkit-scrollbar) {
    .sidebar-inner {
      scrollbar-width: thin;
      scrollbar-color: var(--scrollbar-thumb) var(--bg-primary);
    }
  }

  .sidebar-title {
    margin: 0 0 1rem;
    padding: 0 0.75rem;
    font-size: 1.35rem;
    color: var(--sb-text);
  }

  .sidebar ul {
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .side-item {
    display: flex;
    align-items: center;
    gap: 0.65rem;
    width: 100%;
    padding: 0.6rem 0.75rem;
    border: none;
    border-left: 4px solid transparent;
    border-radius: 0.375rem;
    background: transparent;
    color: var(--sb-text);
    font: inherit;
    font-size: 1rem;
    text-align: left;
    text-decoration: none;
    cursor: pointer;
  }

  .side-item:hover {
    background: var(--sb-hover-bg);
    color: var(--sb-hover-text);
  }

  .side-item[aria-current='page'] {
    background: var(--sb-current-bg);
    border-left-color: var(--sb-current-bar);
    color: var(--sb-current-text);
    font-weight: 600;
  }

  .side-item:focus-visible {
    outline: 3px solid var(--sb-focus);
    outline-offset: -3px;
  }

  /* On the current item the ring goes outside it, on the menu colour (the page text colour there is
     >= 4.5:1, but not always 3:1 on the accent fill), with a thin inner ring in the item's own text
     colour. */
  .side-item[aria-current='page']:focus-visible {
    outline-offset: 2px;
    box-shadow: inset 0 0 0 2px var(--sb-current-text);
  }

  .side-item :global(svg) {
    flex-shrink: 0;
  }

  /* Global settings' groups: indented under it. The group in view gets the light bar and
     bold page text on the hover colour, with the accent bar. */
  .sidebar .sub-list {
    gap: 0.1rem;
    margin: 0.25rem 0 0.35rem 1.6rem;
    padding-left: 0.5rem;
    border-left: 1px solid var(--sb-border);
  }

  .sub-item {
    display: block;
    padding: 0.35rem 0.6rem;
    border-left: 3px solid transparent;
    border-radius: 0.3rem;
    color: var(--sb-text);
    font-size: var(--font-small);
    text-decoration: none;
  }

  .sub-item:hover {
    background: var(--sb-hover-bg);
    color: var(--sb-hover-text);
  }

  .sub-item[aria-current='location'] {
    background: var(--sb-hover-bg);
    border-left-color: var(--sb-sub-current-bar);
    color: var(--sb-hover-text);
    font-weight: 600;
  }

  .sub-item:focus-visible {
    outline: 3px solid var(--sb-focus);
    outline-offset: -3px;
  }

  /* The phones' chip row for a section's sub-pages (Global settings' groups, Discovery's pages):
     shared here. Wider than a phone the sidebar's sub-list does this job. */
  .settings-content :global(.group-chips) {
    display: none;
  }

  .logout-item {
    margin-top: 0.75rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--sb-hover-bg);
  }

  /* The content fills ALL the space to the right of the sidebar (.8–7.10), starting right
     beside it: no capped or centred column leaving an empty band. */
  .settings-main {
    flex: 1 1 auto;
    min-width: 0;
    padding: 2rem 2rem 4rem;
  }

  .settings-content {
    min-width: 0;
  }

  /* THE width rule for every settings page, one place for all of them: text and boxes
     alike use the full width. There is no reading-measure cap on prose (intro
     and heading text must not bunch into the first third of a wide screen).
     The empty-state box is a box, so it spans the width too; its sentence stays centred. */
  .page-body :global(.empty-state) {
    max-width: none;
  }

  .page-body :global(.empty-state p) {
    margin-inline: auto;
  }

  /* "‹ Discovery": the way back from a page that isn't in the sidebar, above its title (BackLink). */
  .page-title {
    margin: 0 0 1.5rem;
    font-size: var(--font-h1);
  }

  /* Shared by every settings page. */
  .settings-content :global(.section-title) {
    margin: 0 0 0.75rem;
  }

  /* A section's header: its title with the section's own actions on the same row (Dashboards'
     Import / New dashboard, Discovery's Diagnostics / Manage detectors / New Scan). */
  .settings-content :global(.section-header) {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 0.75rem;
    margin-bottom: 1rem;
  }

  .settings-content :global(.section-header .section-title) {
    margin: 0;
  }

  .settings-content :global(.section-actions) {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
  }

  /* Under "answering with errors": the hand restart list (every kind of install: the server can't say which). */
  .restart-ways {
    margin: 0 0 1rem;
    font-size: var(--font-small);
  }

  .settings-content :global(.lede) {
    color: var(--text-secondary);
    margin: 0 0 1rem;
  }

  .muted {
    color: var(--text-secondary);
  }

  /* Greyed out (and inert) while HOPS is out of reach: dimmed as every control that is off, still readable (R10). */
  .page-body.greyed-out {
    opacity: var(--disabled-opacity);
    user-select: none;
  }

  /* Tablets and narrow windows (1024 px and under, rulebook 61): the full layout, with a narrower
     sidebar and less padding, so it fits down to 720 px, the narrowest window Settings shows in (Task 109;
     never sideways scrolling). */
  @media (max-width: 1024px) {
    .sidebar {
      flex-basis: 11.5rem;
      padding-inline: 0.5rem;
    }
    .sidebar-inner {
      margin-inline: -0.5rem;
      padding-inline: 0.5rem 4px;
    }
    .settings-main {
      padding: 1.25rem 1rem 3rem;
    }
  }
  /* Phones: the sidebar becomes a section menu at the top of the page. */
  @media (max-width: 480px) {
    .settings-shell {
      flex-direction: column;
      min-height: 0;
    }

    .sidebar {
      flex: none;
      border-right: none;
      border-bottom: 1px solid var(--sb-border);
      padding: 0.9rem 1rem 1rem;
    }

    .sidebar-inner {
      position: static;
      max-height: none;
      margin-inline: 0;
      padding-inline: 0;
      overflow: visible;
    }

    /* Phones: the sub-pages are a chip row on the page instead. */
    .sidebar .sub-list {
      display: none;
    }

    .sidebar-title {
      margin-bottom: 0.6rem;
      padding: 0;
      font-size: 1.2rem;
    }

    .sidebar ul {
      flex-direction: row;
      flex-wrap: wrap;
      gap: 0.4rem;
    }

    .side-item {
      width: auto;
      padding: 0.45rem 0.7rem;
      border-left: none;
      border: 1px solid var(--sb-border);
      border-radius: 999px;
      font-size: var(--font-small);
    }

    .side-item[aria-current='page'] {
      border-color: var(--sb-current-bar);
    }

    .logout-item {
      margin-top: 0;
      padding-top: 0;
      border-top: none;
    }

    .settings-main {
      padding: 1.25rem 1rem 3rem;
    }

    /* One row of chips that scrolls sideways, kept at the top while the page scrolls. */
    .settings-content :global(.group-chips) {
      display: flex;
      gap: 0.4rem;
      position: sticky;
      top: var(--chips-top, 60px);
      z-index: 5;
      margin: 0 -1rem 1rem;
      padding: 0.5rem 1rem;
      overflow-x: auto;
      scrollbar-width: none;
      background: var(--bg-primary);
      border-bottom: 1px solid var(--border);
    }

    .settings-content :global(.group-chip) {
      flex: none;
      padding: 0.4rem 0.75rem;
      border: 1px solid var(--border);
      border-radius: 999px;
      background: var(--bg-secondary);
      color: var(--text-primary);
      font-size: var(--font-small);
      white-space: nowrap;
      text-decoration: none;
    }

    /* Text on the accent: --accent-solid with --on-accent (>= 4.5:1 on every preset). */
    .settings-content :global(.group-chip[aria-current='location']) {
      background: var(--accent-solid);
      border-color: var(--accent-solid);
      color: var(--on-accent);
      font-weight: 600;
    }

    .settings-content :global(.group-chip:focus-visible) {
      outline: 3px solid var(--accent);
      outline-offset: 2px;
    }

  }
</style>
