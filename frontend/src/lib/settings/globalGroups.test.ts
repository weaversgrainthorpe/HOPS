import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { SETTING_KEYS } from '$lib/generated/settings';

// Every setting the server has, in its order: generated from the server's own list (npm run twins).
const registry = { keys: SETTING_KEYS };
import { OPTION_LABELS, GLOBAL_SETTING_GROUPS, OTHER_GROUP, SETTING_LABELS, DASHBOARD_DEFAULT_KEYS, SET_ELSEWHERE, globalSettingsPath, groupSettings, jumpBehaviour, settingLabel } from './globalGroups';

// THE grouping table for Global settings (group → ordered keys). The server's list of settings is the
// generated one (lib/generated/settings.ts, kept current by the twins guard), so a new server setting
// fails here until it is placed.
describe('global settings grouping table', () => {
	it('is the settings table, in order', () => {
		expect(GLOBAL_SETTING_GROUPS.map((g) => [g.id, g.label])).toEqual([
			['server', 'Server'],
			['syslog', 'Send logs to a syslog server'],
			['sign-in-security', 'Sign-in & security'],
			['look-motion', 'Look & motion'],
			['time-zone', 'Time zone'],
			['uploads', 'Uploads'],
			['editing', 'Editing'],
			['status-checks', 'Status checks'],
			['discovery', 'Discovery'],
			['backups', 'Backups'],
			['advanced', 'Advanced']
		]);
		const keysOf = (id: string) => GLOBAL_SETTING_GROUPS.find((g) => g.id === id)!.keys;
		// Task 128: next to the log level, On/Off first and the certificate (TLS only) last.
		expect(keysOf('syslog')).toEqual([
			'syslog.server', 'syslog.port', 'syslog.protocol', 'syslog.min_level', 'syslog.tls_certificate'
		]);
		expect(keysOf('sign-in-security')).toEqual([
			'auth.session_lifetime_hours', 'auth.session_idle_hours', 'auth.login_rate_limit_per_min', 'proxy.trusted_cidrs'
		]);
		// The signed-out buttons and the Date and time style are in Look & motion (there is no "General" group).
		expect(keysOf('look-motion')).toEqual([
			'display.animations', 'folders.animated_backgrounds', 'display.signed_out_buttons', 'display.sticky_bars', 'display.date_style'
		]);
		expect(keysOf('editing')).toEqual(['editmode.idle_timeout_minutes']);
		expect(keysOf('status-checks')).toEqual([
			'status.checks_enabled', 'status.check_interval_minutes', 'status.check_timeout_seconds', 'status.dead_after_hours'
		]);
		expect(keysOf('discovery')).toEqual([
			'discovery.max_parallel_probes', 'discovery.per_host_timeout_seconds', 'discovery.max_scan_minutes'
		]);
		expect(keysOf('uploads')).toEqual(['upload.max_bytes_background', 'upload.max_bytes_icon', 'upload.max_bytes_import', 'upload.max_bytes_backup']);
		// Task 172: one number replaces the three backup settings.
		expect(keysOf('backups')).toEqual(['backup.count']);
		expect(SETTING_LABELS['backup.count']).toBe('Number of backups kept');
		expect(keysOf('server')).toEqual(['server.port', 'server.listen', 'log.level']);
		// The four HTTP timeouts, in Advanced, collapsed until opened.
		expect(keysOf('advanced')).toEqual([
			'http.read_header_timeout_seconds', 'http.read_timeout_seconds', 'http.write_timeout_seconds', 'http.idle_timeout_seconds'
		]);
		expect(GLOBAL_SETTING_GROUPS.filter((g) => g.collapsed).map((g) => g.id)).toEqual(['advanced']);
	});

	it('names every place on the page one way: Settings › Global settings › <group>', () => {
		expect(globalSettingsPath()).toBe('Settings › Global settings');
		expect(globalSettingsPath('backups')).toBe('Settings › Global settings › Backups');
		expect(globalSettingsPath('advanced')).toBe('Settings › Global settings › Advanced');
	});

	it('tags the per-dashboard defaults, and only those', () => {
		expect([...DASHBOARD_DEFAULT_KEYS].sort()).toEqual([
			'editmode.idle_timeout_minutes', 'folders.animated_backgrounds', 'status.check_interval_minutes', 'status.check_timeout_seconds'
		]);
	});

	it('lists each key once, and group ids are unique and not "other"', () => {
		const keys = GLOBAL_SETTING_GROUPS.flatMap((g) => g.keys);
		expect(new Set(keys).size).toBe(keys.length);
		const ids = GLOBAL_SETTING_GROUPS.map((g) => g.id);
		expect(new Set(ids).size).toBe(ids.length);
		expect(ids).not.toContain(OTHER_GROUP.id);
	});

	it('has every key the server registry has (shared fixture with the Go suite)', () => {
		expect(registry.keys.length).toBeGreaterThan(0);
		const inTable = new Set(GLOBAL_SETTING_GROUPS.flatMap((g) => g.keys));
		// Only the named exceptions (set elsewhere) are left out; every other key must be placed.
		const missing = registry.keys.filter((k) => !inTable.has(k) && !Object.hasOwn(SET_ELSEWHERE, k));
		expect(missing, 'add these keys to GLOBAL_SETTING_GROUPS').toEqual([]);
	});

	// Task 140: the one exception, by name. It is a real registry key, not in the table, and says where it is set.
	it('leaves out only Your domain, which is set on Settings › Discovery › New scan', () => {
		expect(SET_ELSEWHERE).toEqual({
			'discovery.domain': 'Settings › Discovery › New scan',
			// No switch of its own: syslog is On exactly while a server is saved.
			'syslog.enabled': 'Settings › Global settings › Send logs to a syslog server › Server'
		});
		const inTable = new Set(GLOBAL_SETTING_GROUPS.flatMap((g) => g.keys));
		for (const k of Object.keys(SET_ELSEWHERE)) {
			expect(registry.keys, `${k} is not a server key`).toContain(k);
			expect(inTable.has(k), `${k} is set elsewhere, so it is not on Global settings`).toBe(false);
			expect(SETTING_LABELS[k], `${k} has no Global settings label`).toBeUndefined();
		}
	});

	it('lists no key the server registry no longer has', () => {
		const known = new Set(registry.keys);
		const stale = GLOBAL_SETTING_GROUPS.flatMap((g) => g.keys).filter((k) => !known.has(k));
		expect(stale, 'remove these keys from GLOBAL_SETTING_GROUPS').toEqual([]);
	});
});

describe('groupSettings', () => {
	const s = (key: string) => ({ key });

	it('orders groups and their keys by the table, whatever order the server sends', () => {
		const out = groupSettings([s('log.level'), s('display.animations'), s('server.port'), s('folders.animated_backgrounds')]);
		expect(out.map((g) => [g.id, g.items.map((i) => i.key)])).toEqual([
			['server', ['server.port', 'log.level']],
			['look-motion', ['display.animations', 'folders.animated_backgrounds']]
		]);
	});

	it('leaves out groups with no settings', () => {
		expect(groupSettings([s('editmode.idle_timeout_minutes')]).map((g) => g.id)).toEqual(['editing']);
		expect(groupSettings([])).toEqual([]);
	});

	it('never hides an unknown key: it goes in "Other", last, in the order sent', () => {
		const out = groupSettings([s('zeta.new'), s('log.level'), s('alpha.new')]);
		expect(out.map((g) => g.id)).toEqual(['server', 'other']);
		const other = out[1];
		expect(other.label).toBe('Other');
		expect(other.items.map((i) => i.key)).toEqual(['zeta.new', 'alpha.new']);
	});

	it('every registry key lands in a named group (none in "Other"), except a key set elsewhere, which is not listed', () => {
		const out = groupSettings(registry.keys.map(s));
		expect(out.find((g) => g.id === 'other')).toBeUndefined();
		const listed = out.flatMap((g) => g.items.map((i) => i.key));
		expect(listed.length).toBe(registry.keys.length - Object.keys(SET_ELSEWHERE).length);
		expect(listed).not.toContain('discovery.domain');
	});
});

describe('jumpBehaviour', () => {
	it('glides only when Animations allows it on this device', () => {
		expect(jumpBehaviour('on', false)).toBe('smooth');
		expect(jumpBehaviour('on', true)).toBe('auto');
		expect(jumpBehaviour('always', true)).toBe('smooth');
		expect(jumpBehaviour('off', false)).toBe('auto');
		expect(jumpBehaviour(undefined, false)).toBe('auto');
		expect(jumpBehaviour('weird', false)).toBe('auto');
	});
});

describe('global setting labels', () => {
	it('gives every server registry key a human label (never the generated one)', () => {
		const missing = registry.keys.filter((k: string) => !Object.hasOwn(SET_ELSEWHERE, k) && !SETTING_LABELS[k]?.trim());
		expect(missing).toEqual([]);
	});

	it('uses the agreed wording', () => {
		expect(settingLabel('proxy.trusted_cidrs')).toBe('Trusted proxy addresses');
		expect(settingLabel('auth.login_rate_limit_per_min')).toBe('Failed sign-ins allowed per minute');
		expect(settingLabel('auth.session_lifetime_hours')).toBe('Stay signed in for');
		expect(settingLabel('auth.session_idle_hours')).toBe('Sign out when unused for');
		expect(settingLabel('upload.max_bytes_import')).toBe('Largest import file');
		expect(settingLabel('server.listen')).toBe('Listen on');
		expect(settingLabel('discovery.per_host_timeout_seconds')).toBe('Time per port');
	});

	it('labels are unique, and a key it does not know still reads as words', () => {
		const labels = Object.values(SETTING_LABELS);
		expect(new Set(labels).size).toBe(labels.length);
		expect(settingLabel('new.some_thing')).toBe('Some thing');
	});
});

// Task 72 (plain words 4.2, 4.4, guard 6): one label for one setting, and every choice in words.
describe('one name for each setting', () => {
	const goSrc = readFileSync(resolve(__dirname, '../../../../backend/internal/settings/settings.go'), 'utf8');
	const consts = new Map([...goSrc.matchAll(/^\s*(\w+)\s*=\s*"([^"]*)"/gm)].map((m) => [m[1], m[2]]));
	const val = (t: string) => (t.startsWith('"') ? t.slice(1, -1) : consts.get(t) ?? t);
	it('every server setting with a list has words for each of its choices', () => {
		// Within one definition only (never running on into the next one's list), whatever gofmt's alignment.
		const lists = [...goSrc.matchAll(/Key: (\w+), Type: "(?:enum|log_level)"(?:(?!Key: )[\s\S])*?Enum:\s*\[\]string\{([^}]*)\}/g)];
		expect(lists.length).toBeGreaterThanOrEqual(6);
		for (const [, keyConst, enumList] of lists) {
			const key = val(keyConst);
			for (const v of enumList.split(',').map((x) => val(x.trim()))) {
				expect(OPTION_LABELS[key]?.[v], `${key}=${v}`).toBeTruthy();
			}
		}
	});
	it("Edit dashboard › Settings names each row by its global setting's label", () => {
		const src = readFileSync(resolve(__dirname, '../components/admin/DashboardSettingsSection.svelte'), 'utf8');
		const rows = src.slice(src.indexOf('const ROWS'), src.indexOf('];', src.indexOf('const ROWS')));
		expect(rows).not.toMatch(/label: '/);
		expect(rows.match(/label: settingLabel\('/g)?.length).toBe(4);
	});
});
