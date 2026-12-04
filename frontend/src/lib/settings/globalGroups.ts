/**
 * Global settings groups: THE one table that says which group each global setting is
 * in, and in what order. Global settings stays one long page; these groups are its sections, and
 * the settings sidebar (phones: a chip row on the page) links to each one.
 *
 * A key the server sends that is not in this table is never hidden: it goes in an "Other" group
 * at the end. globalGroups.test.ts fails when the server's list of settings has a key this table lacks,
 * unless SET_ELSEWHERE names the one place it is set instead.
 */
import { DATE_STYLES, formatDate } from '$lib/utils/dateTime';
import { SETTING_CHOICE_WORDS, SETTING_LABELS } from '$lib/generated/settings';

export interface SettingGroupDef {
	/** The section's id, which is also its URL hash (#look-motion). */
	id: string;
	label: string;
	/** Its settings, in the order shown. */
	keys: readonly string[];
	/** Shown collapsed until opened (Advanced). */
	collapsed?: boolean;
}

export const GLOBAL_SETTING_GROUPS: readonly SettingGroupDef[] = [
	// Owner order (2026-11-16): the sidebar and the page sections follow this list.
	{ id: 'server', label: 'Server', keys: ['server.port', 'server.listen', 'log.level'] },
	// Task 128: next to the log level. Off until a server is saved; HOPS sends only to the server typed here.
	{
		id: 'syslog',
		label: 'Send logs to a syslog server',
		keys: ['syslog.server', 'syslog.port', 'syslog.protocol', 'syslog.min_level', 'syslog.tls_certificate']
	},
	{
		id: 'sign-in-security',
		label: 'Sign-in & security',
		keys: ['auth.session_lifetime_hours', 'auth.session_idle_hours', 'auth.login_rate_limit_per_min', 'proxy.trusted_cidrs']
	},
	{
		id: 'look-motion',
		label: 'Look & motion',
		keys: ['display.animations', 'folders.animated_backgrounds', 'display.signed_out_buttons', 'display.sticky_bars', 'display.date_style']
	},
	// Tenet 13 (Task 170): the one HOPS time zone every date and time is shown in.
	{ id: 'time-zone', label: 'Time zone', keys: ['time.zone'] },
	{ id: 'uploads', label: 'Uploads', keys: ['upload.max_bytes_background', 'upload.max_bytes_icon', 'upload.max_bytes_import', 'upload.max_bytes_backup'] },
	{ id: 'editing', label: 'Editing', keys: ['editmode.idle_timeout_minutes'] },
	{
		id: 'status-checks',
		label: 'Status checks',
		keys: ['status.checks_enabled', 'status.check_interval_minutes', 'status.check_timeout_seconds', 'status.dead_after_hours']
	},
	{
		id: 'discovery',
		label: 'Discovery',
		keys: ['discovery.max_parallel_probes', 'discovery.per_host_timeout_seconds', 'discovery.max_scan_minutes']
	},
	// One number (Task 172, owner 2026-11-25): it replaced 3.1's three backup settings.
	{ id: 'backups', label: 'Backups', keys: ['backup.count'] },
	{
		id: 'advanced',
		label: 'Advanced',
		collapsed: true,
		keys: ['http.read_header_timeout_seconds', 'http.read_timeout_seconds', 'http.write_timeout_seconds', 'http.idle_timeout_seconds']
	}
];

/**
 * Server registry keys that are NOT global settings, each with the one place it is set. They are never
 * listed on Global settings (not even in "Other"). Each is a named exception: globalGroups.test.ts checks
 * every other registry key is in the table, and that these are in the registry and not in the table.
 */
export const SET_ELSEWHERE: Readonly<Record<string, string>> = {
	// Task 140 (owner ruling): Your domain is typed for each scan on the New scan page. The key only
	// remembers the domain the last network scan used, so the next form starts filled with it.
	'discovery.domain': 'Settings › Discovery › New scan',
	// Syslog has no switch of its own: it is On exactly while a server is saved, so Server is where it is set.
	'syslog.enabled': 'Settings › Global settings › Send logs to a syslog server › Server'
};

/** The groups other pages link to, by id (one place for their ids and labels). */
export const groupById = (id: string): SettingGroupDef => GLOBAL_SETTING_GROUPS.find((g) => g.id === id)!;

/** "Settings › Global settings › Backups": the one way every page names a place on this page. */
export function globalSettingsPath(groupId?: string): string {
	return groupId ? `Settings › Global settings › ${groupById(groupId).label}` : 'Settings › Global settings';
}

/**
 * Each global setting's human label, shown on its row: HOPS's one list of them (generated from the
 * server's, which also names the settings in an upgrade's listing).
 */
export { SETTING_LABELS };

/**
 * The words of each choice of a setting with choices, by stored value: never the raw value. The
 * server's one list, plus the date style's, which are worked out here.
 */
export const OPTION_LABELS: Readonly<Record<string, Readonly<Record<string, string>>>> = {
	...SETTING_CHOICE_WORDS,
	// Each choice reads as an example of the current moment in that style ("18 Nov 2026, 14:02").
	'display.date_style': Object.defineProperties(
		{},
		Object.fromEntries(DATE_STYLES.map((st) => [st, { enumerable: true, get: () => formatDate(new Date(), 'dateTime', st) }]))
	) as Record<string, string>
};

/**
 * Settings that are only the default for each dashboard: a dashboard can set its own in its settings.
 * Their rows carry a "Default for dashboards" tag.
 */
export const DASHBOARD_DEFAULT_KEYS: ReadonlySet<string> = new Set([
	'editmode.idle_timeout_minutes',
	'folders.animated_backgrounds',
	'status.check_interval_minutes',
	'status.check_timeout_seconds'
]);

/** The words of the restart badge, its tooltip and the banner: one phrase everywhere. */
export const RESTART_BADGE = 'Applies after restart';
export const RESTART_TOOLTIP = 'Saved now; HOPS uses it after it restarts';

/** A setting's label; a key without one (a newer server) reads as its words, never hidden. */
export function settingLabel(key: string): string {
	return SETTING_LABELS[key] ?? key.split('.').slice(1).join(' ').replace(/_/g, ' ').replace(/^\w/, (c) => c.toUpperCase());
}

/** Where keys missing from the table go: last, never hidden. */
export const OTHER_GROUP = { id: 'other', label: 'Other' } as const;

export interface SettingGroup<T> {
	id: string;
	label: string;
	items: T[];
	collapsed?: boolean;
}

/** The settings in their groups, in table order; a group with none is left out. A key set elsewhere (SET_ELSEWHERE) isn't listed. */
export function groupSettings<T extends { key: string }>(settings: readonly T[]): SettingGroup<T>[] {
	const byKey = new Map(settings.map((s) => [s.key, s]));
	const placed = new Set<string>();
	const out: SettingGroup<T>[] = [];
	for (const g of GLOBAL_SETTING_GROUPS) {
		const items: T[] = [];
		for (const k of g.keys) {
			const s = byKey.get(k);
			if (s) {
				items.push(s);
				placed.add(k);
			}
		}
		if (items.length) out.push({ id: g.id, label: g.label, items, ...(g.collapsed ? { collapsed: true } : {}) });
	}
	const other = settings.filter((s) => !placed.has(s.key) && !Object.hasOwn(SET_ELSEWHERE, s.key));
	if (other.length) out.push({ id: OTHER_GROUP.id, label: OTHER_GROUP.label, items: other });
	return out;
}

/**
 * How a group link moves the page: a glide when the "Animations" setting allows motion on this
 * device (Always; or On without a reduced-motion request), otherwise a jump.
 */
export function jumpBehaviour(animations: string | undefined, reducedMotion: boolean): ScrollBehavior {
	if (animations === 'always') return 'smooth';
	if (animations === 'on' && !reducedMotion) return 'smooth';
	return 'auto';
}
