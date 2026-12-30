<script lang="ts">
	// Register the icons HOPS's own screens use before anything renders, so they draw at once.
	// See scripts/generate-icon-bundle.mjs and TENETS.md tenets 3 and 10.
	import '#lib/icons/offline-bundle.ts';
	// Every other built-in icon (Material Design, Simple Icons, Font Awesome, Iconoir) is sent by HOPS on demand
	// (never in the page's own JS, never from the internet: Task 171).
	import { registerHopsIcons } from '#lib/icons/hopsIcons.ts';
	import { onMount } from 'svelte';
	registerHopsIcons();
	// The icon component never fetches anything itself (Tasks 166 and 171): any other set is answered
	// "not found" in the page, never asked for.
	import { installIconifyGuard } from '#lib/icons/iconSets.ts';
	installIconifyGuard();
	import { reloadAnimationsOnReturn } from '#lib/settings/globalAnimations.ts';
	import { config, currentRoute, loadConfig, migrationFailure, refreshSettingsOnReturn, resolveDashboardRoute, settingsReturn, showMigrationFailedPage } from '#lib/stores/config.ts';
	import { beforeNavigate, goto } from '$app/navigation';
	import { cancelDropAnimations } from '#lib/editor/drag/dropAnimation.ts';
	import { get } from 'svelte/store';
	import { untrack } from 'svelte';
	import { guardNavigation, guardUnload } from '#lib/stores/editSession.ts';
	import { revealNavigation } from '#lib/stores/reveal.ts';
	import { page } from '$app/state';
	import { authChecked, initAuth, isAuthenticated, mustChangePassword, pageHasOutageNotice, sessionUnsettled } from '#lib/stores/auth.ts';
	import { tellRemovedPictures } from '#lib/pictures/removedNoticeToast.ts';
	import { isBackendOffline } from '#lib/stores/backendStatus.ts';
	import { initEditModeIdleWatcher } from '#lib/stores/editModeIdleWatcher.ts';
	import { initNarrowScreenWatcher } from '#lib/stores/narrowScreen.ts';
	import { initNetworkWatcher } from '#lib/stores/network.ts';
	import { recoverFromOutage } from '#lib/stores/outageRecovery.ts';
	import { startOfflineCopy } from '#lib/stores/offlineCopy.ts';
	import Navbar from '#lib/components/Navbar.svelte';
	import OfflineBanner from '#lib/components/OfflineBanner.svelte';
	import VersionMismatchBanner from '#lib/components/VersionMismatchBanner.svelte';
	import ConflictBanner from '#lib/components/ConflictBanner.svelte';
	import ParkedDraftBanner from '#lib/components/ParkedDraftBanner.svelte';
	import MigrationFailed from '#lib/components/MigrationFailed.svelte';
	import Toast from '#lib/components/Toast.svelte';
	import HoverCard from '#lib/components/shared/HoverCard.svelte';
	import ConfirmModal from '#lib/components/ConfirmModal.svelte';
	import ScriptRunPopup from '#lib/components/ScriptRunPopup.svelte';
	import ForcedPasswordModal from '#lib/components/admin/ForcedPasswordModal.svelte';
	import { navigateTiles } from '#lib/utils/tileNav.ts';
	import { safeOpenUrl } from '#lib/utils/url.ts';
	import { inPlaceAdd } from '#lib/utils/addToHops.ts';
	import SearchModal from '#lib/components/SearchModal.svelte';
	import { editMode, editEntry, enableEditMode, followRoute } from '#lib/stores/editMode.ts';
	import OtherDashboardsStatus from '#lib/components/OtherDashboardsStatus.svelte';
	import { initEditPresence } from '#lib/utils/editPresence.ts';
	import { initEditLease } from '#lib/stores/editLease.ts';
	import { APP_TITLE } from '#lib/settings/settingsPages.ts';
	import { globalAnimations, animationsValue } from '#lib/settings/globalAnimations.ts';
	import '../app.css';

	let { children } = $props();

	let showSearch = $state(false);
	// Settings and Add to HOPS say it themselves when the server can't be reached: one notice, not two.
	let pageHasNotice = $derived(pageHasOutageNotice(page.url.pathname, $isBackendOffline, $sessionUnsettled));

	// Unsaved edit-session changes: ask before leaving (leaving anyway discards
	// them). The reveal bookkeeping below only runs for a navigation that goes ahead.
	beforeNavigate((nav) => {
		// Only the address changes (a Global settings group link): the page stays, so nothing is left.
		if (nav.shallow && nav.type === 'goto') return;
		const { to } = nav;
		const seg = to?.params?.dashboard;
		const cfg = get(config);
		const r = seg && cfg ? resolveDashboardRoute(seg, cfg) : undefined;
		if (guardNavigation(nav, (href) => goto(href), r?.id ?? null)) return;
		cancelDropAnimations(); // no drop animation outlives the page it was drawn on
		revealNavigation(r ? r.id : null);
	});

	// THE motion switch (UI rulebook 60): the Animations setting on the root element, read by app.css's one
	// motion rule. The global setting when HOPS has sent it (Settings pages), else the copy every dashboard
	// carries; not known yet: On (animate unless the device asks for reduced motion).
	const motionMode = $derived(
		$globalAnimations ?? animationsValue($config?.dashboards?.[0]?.display?.animations) ?? 'on'
	);
	$effect(() => {
		document.documentElement.dataset.motion = motionMode;
	});

	// In edit mode the session follows the route's dashboard.
	$effect(() => {
		void $currentRoute;
		void $editMode;
		untrack(followRoute);
	});

	onMount(() => {
		// The "Add to HOPS" bookmark clicked on a HOPS page hands its /add address here, so /add opens
		// in place (keeping an edit in progress and the way back) instead of in a new tab.
		const w = window as Window & { hopsAdd?: (u: string) => void };
		w.hopsAdd = (u: string) => {
			// Made for this HOPS: /add opens here, in place (HOPS never opens itself in a new tab, Task 123).
			const here = inPlaceAdd(u, location.origin);
			if (here) {
				void goto(here);
				return;
			}
			// Made for another HOPS install (or not an /add address): it goes where it was made for, as the
			// bookmark does on any site, never into this HOPS.
			safeOpenUrl(u, '_blank');
		};
		const stopPresence = initEditPresence();
		const stopLease = initEditLease();
		initAuth();
		// A viewer page ("/" or a dashboard) loads only the dashboard it opens, plus the index of
		// the rest; the rest follow in the background. Every other page loads the whole config.
		if (page.route.id === '/') loadConfig({ dashboard: '' });
		else if (page.route.id === '/[dashboard]') loadConfig({ dashboard: page.params.dashboard ?? '' });
		else loadConfig();
		initNetworkWatcher(recoverFromOutage);
		void startOfflineCopy();
		initEditModeIdleWatcher();
		// A narrow screen shows dashboards only: no editing there, and a touch phone is signed out (Task 92).
		const stopNarrow = initNarrowScreenWatcher();
		// A setting changed in another tab shows here when this tab is back (visible or focused).
		const stopReturnRefresh = refreshSettingsOnReturn();
		const stopAnimationsReturn = reloadAnimationsOnReturn(settingsReturn);
		return () => {
			stopPresence();
			stopLease();
			stopReturnRefresh();
			stopAnimationsReturn();
			stopNarrow();
		};
	});

	// True when the user is typing into a real input — search hotkey must
	// not fire there (the "/" they pressed is their actual data).
	function isTextInputTarget(target: EventTarget | null): boolean {
		if (!(target instanceof HTMLElement)) return false;
		if (target.isContentEditable) return true;
		const tag = target.tagName;
		return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT';
	}

	function handleKeyDown(e: KeyboardEvent) {
		// Global "/" hotkey opens the search modal. Doesn't fire when typing
		// in an input/textarea/contenteditable, doesn't fire with modifiers,
		// doesn't fire when the modal is already open (let it handle "/").
		if (
			e.key === '/' &&
			!e.ctrlKey && !e.metaKey && !e.altKey &&
			!showSearch &&
			!isTextInputTarget(e.target)
		) {
			e.preventDefault();
			showSearch = true;
			return;
		}

		// Arrow-key navigation between tiles. Browse-mode only — edit mode
		// has its own interactions (drag handles, selection, hover
		// controls). Skipped when search is open or focus is in text input.
		if (
			!$editMode &&
			!showSearch &&
			!e.ctrlKey && !e.metaKey && !e.altKey &&
			!isTextInputTarget(e.target) &&
			(e.key === 'ArrowUp' || e.key === 'ArrowDown' || e.key === 'ArrowLeft' || e.key === 'ArrowRight')
		) {
			if (navigateTiles(e.key)) {
				e.preventDefault();
				return;
			}
		}

		// Edit-mode shortcuts (undo/redo/save, copy/cut/paste, delete) live in the
		// editor toolbar (EditToolbar), which is mounted only while editing.
	}

	// Task 195: pictures HOPS removed are told to the signed-in admin wherever they are (a dashboard too),
	// with a button straight to the list; inside Settings the admin notice says it too.
	$effect(() => {
		const notices = $config?.notices ?? [];
		const signedIn = $isAuthenticated;
		const checked = $authChecked;
		const path = page.url.pathname;
		untrack(() => tellRemovedPictures(notices, signedIn, checked, path, (href) => goto(href)));
	});
</script>

<svelte:head>
	<title>{APP_TITLE}</title>
</svelte:head>

<svelte:window onkeydown={handleKeyDown} onbeforeunload={guardUnload} />

<!-- A column at least as tall as the screen: the page area takes what the navbar and the
     banners leave, so a dashboard's tab panel can fill the rest. -->
<div class="app-root">
<Navbar onSearch={() => (showSearch = true)} />
{#if !pageHasNotice}
	<OfflineBanner />
{/if}
<VersionMismatchBanner />
<ConflictBanner />
<ParkedDraftBanner />
{#if $editEntry && $editEntry.dashboardId === $currentRoute?.id}
	<!-- The pencil waits for every dashboard: the same Loading / Couldn't load + Retry as search. -->
	<div class="edit-entry-status"><OtherDashboardsStatus onRetry={enableEditMode} /></div>
{/if}

<!-- dashboard-route: the same column layout as :has() below, for browsers without :has()
     (Firefox < 121, older kiosk WebViews), where the panel would otherwise stop short. -->
<div class="app-page" class:dashboard-route={page.route.id === '/[dashboard]' && !showMigrationFailedPage(page.url.pathname, $migrationFailure)}>
<!-- While the config migration has failed, only "/" (which shows the notice
     itself) and Settings (sign-in + Backups, the remedy) stay reachable;
     everything else shows the notice. -->
{#if showMigrationFailedPage(page.url.pathname, $migrationFailure)}
	<MigrationFailed />
{:else}
	{@render children()}
{/if}
</div>
</div>

{#if $mustChangePassword}
	<ForcedPasswordModal onClose={() => {}} />
{/if}

{#if showSearch}
	<SearchModal onClose={() => showSearch = false} />
{/if}

<!-- Remote script tiles: a run's output (or why this device can't run it); never stops a script on close. -->
<ScriptRunPopup />
<Toast />
<HoverCard />
<ConfirmModal />

<style>
	.app-root {
		display: flex;
		flex-direction: column;
		min-height: 100vh;
		min-height: 100dvh;
	}
	.edit-entry-status {
		background: var(--bg-secondary);
		border-bottom: 1px solid var(--border);
	}
	/* Grows into the space left below the navbar and banners. Other pages lay out as blocks,
	   as before; a dashboard page becomes a column so its panel can fill the rest. */
	.app-page {
		flex: 1 0 auto;
	}
	/* Two rules, not one list: a browser without :has() drops a whole selector list it can't parse. */
	.app-page.dashboard-route {
		display: flex;
		flex-direction: column;
	}
	.app-page:has(> :global(.dashboard)) {
		display: flex;
		flex-direction: column;
	}
</style>
