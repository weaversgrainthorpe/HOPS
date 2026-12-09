import { describe, it, expect } from 'vitest';
import { SETTING_UNITS, unitText, withUnit, bigAmount, parseAmount, zeroOffOnAmount, amountProblem } from './units';
import { SETTING_LABELS } from './globalGroups';

describe('fixed units', () => {
	it('singular for exactly 1, plural otherwise', () => {
		expect(unitText('hour', 1)).toBe('hour');
		expect(unitText('hour', '1')).toBe('hour');
		expect(unitText('hour', 24)).toBe('hours');
		expect(unitText('minute', 0)).toBe('minutes');
		expect(unitText('second', '')).toBe('seconds');
		expect(withUnit('day', 1)).toBe('1 day');
		expect(withUnit('second', 10)).toBe('10 seconds');
	});

	it('every unit setting has a label that no longer carries the unit', () => {
		for (const key of Object.keys(SETTING_UNITS)) {
			expect(SETTING_LABELS[key], key).toBeTruthy();
			expect(SETTING_LABELS[key], key).not.toMatch(/\((seconds?|minutes?|hours?|days?)\)/);
		}
	});

	it('counts have a unit too: sign-ins, backups, devices', () => {
		expect(SETTING_UNITS['auth.login_rate_limit_per_min']).toBe('sign-in');
		expect(withUnit('sign-in', 20)).toBe('20 sign-ins');
		expect(withUnit('backup', 1)).toBe('1 backup');
		expect(withUnit('device', 128)).toBe('128 devices');
		expect(SETTING_UNITS['backup.count']).toBe('backup');
		expect(SETTING_UNITS['discovery.max_parallel_probes']).toBe('device');
	});

	// Owner "ok", 2026-12-09 (Ruling R30): a count of 1,000 or more has its thousands comma, in the one number style.
	it('a count of 1,000 or more has its comma: 1,000 backups; a refused amount says 1,440', () => {
		expect(withUnit('backup', 1000)).toBe('1,000 backups');
		expect(bigAmount('backup', 1000)).toBe('1,000 backups');
		expect(parseAmount('5000', { max: 1440 })).toEqual({ ok: false, error: 'Can be at most 1,440' });
	});

	it('big values are shown in the biggest whole unit', () => {
		expect(bigAmount('second', 3600)).toBe('1 hour');
		expect(bigAmount('second', 120)).toBe('2 minutes');
		// A length of time in THE shared words (owner, 2026-11-28: largest units first).
		expect(bigAmount('second', 90)).toBe('1 minute 30 seconds');
		expect(bigAmount('minute', 90)).toBe('1 hour 30 minutes');
		expect(bigAmount('second', 0)).toBe('0 seconds');
		expect(bigAmount('minute', 0)).toBe('0 minutes');
		expect(bigAmount('minute', 1440)).toBe('1 day');
		expect(bigAmount('minute', 240)).toBe('4 hours');
		expect(bigAmount('minute', 15)).toBe('15 minutes');
		expect(bigAmount('day', 3650)).toBe('3,650 days');
		expect(bigAmount('backup', 100)).toBe('100 backups');
	});
});

describe('amount of a tick-box setting', () => {
	it('accepts whole numbers from 1 up to the maximum', () => {
		expect(parseAmount('15', { max: 1440 })).toEqual({ ok: true, value: 15 });
		expect(parseAmount(7, {})).toEqual({ ok: true, value: 7 });
	});
	it('refuses empty, 0, fractions, negatives and too big, visibly', () => {
		for (const bad of ['', '  ', null, undefined, '1.5', '-2', 'abc']) expect(parseAmount(bad, { max: 10 }).ok).toBe(false);
		expect(parseAmount('0', {})).toEqual({ ok: false, error: 'Must be at least 1 (untick it to turn it off)' });
		expect(parseAmount('11', { max: 10 })).toEqual({ ok: false, error: 'Can be at most 10' });
	});
});

describe('the amount offered when a tick box is ticked on', () => {
	it('keeps a real amount, else the default when it is not 0, else 1', () => {
		expect(zeroOffOnAmount({ default: '15' }, 40)).toBe(40);
		expect(zeroOffOnAmount({ default: '15' })).toBe(15);
		expect(zeroOffOnAmount({ default: '15' }, 0)).toBe(15);
		expect(zeroOffOnAmount({ default: '0' })).toBe(1);
		expect(zeroOffOnAmount({ default: '0' }, '')).toBe(1);
		// Idle sign-out is ruled: 24 hours (1 day), not the smallest amount.
		expect(zeroOffOnAmount({ default: '0', key: 'auth.session_idle_hours' })).toBe(24);
		expect(zeroOffOnAmount({ default: '0', key: 'auth.session_idle_hours' }, 48)).toBe(48);
	});
});

// Ruling R30 (owner, 2026-12-09): a range of 1,000 or more has its comma; a port is a number, not a count, so it has none.
describe('a number box\'s refusal', () => {
	it('says the range in the one number style, a port without a comma', () => {
		expect(amountProblem('9999', { min: 5, max: 3600, unit: 'seconds' })).toBe('Enter a whole number of seconds from 5 to 3,600.');
		expect(amountProblem('0', { min: 1000 })).toBe('Enter a whole number, 1,000 or more.');
		expect(amountProblem('70000', { min: 1, max: 65535, plain: true })).toBe('Enter a whole number from 1 to 65535.');
	});
});
