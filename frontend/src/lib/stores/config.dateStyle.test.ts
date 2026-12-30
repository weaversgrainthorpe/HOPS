import { describe, it, expect } from 'vitest';
import { get } from 'svelte/store';
import { config } from './config';
import { dateStyle } from '#lib/utils/dateTime.ts';

// The style HOPS sent is applied only when it changes: an unrelated config update carrying the old
// copy never puts back a style Global settings has just saved (review DT2, scenario C).
describe('config → Date and time style', () => {
	it('applies a served style once, and an unchanged copy never overrides a newer saved one', () => {
		config.set({ format: 0, configRevision: '', signedOutButtons: true, timeZone: 'UTC', dashboards: [], dateStyle: 'iso' });
		expect(get(dateStyle)).toBe('iso');
		dateStyle.set('us'); // Global settings saved US; the config re-read has not landed yet
		config.update((c) => (c ? { ...c, dashboards: [] } : c)); // an unrelated update, old copy
		expect(get(dateStyle)).toBe('us');
		config.set({ format: 0, configRevision: '', signedOutButtons: true, timeZone: 'UTC', dashboards: [], dateStyle: 'numeric' });
		expect(get(dateStyle)).toBe('numeric');
	});
	it('never applies a style it doesn\'t know', () => {
		config.set({ format: 0, configRevision: '', signedOutButtons: true, timeZone: 'UTC', dashboards: [], dateStyle: 'named' });
		config.set({ format: 0, configRevision: '', signedOutButtons: true, timeZone: 'UTC', dashboards: [], dateStyle: 'klingon' as never });
		expect(get(dateStyle)).toBe('named');
	});
});
