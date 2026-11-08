import { describe, it, expect } from 'vitest';
import { SETTING_UNITS, unitText, withUnit, parseAmount, zeroOffOnAmount } from './units';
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

	it('the plain per-minute count is left alone', () => {
		expect(SETTING_UNITS['auth.login_rate_limit_per_min']).toBeUndefined();
		expect(SETTING_LABELS['auth.login_rate_limit_per_min']).toBe('Failed sign-ins allowed per minute');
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
