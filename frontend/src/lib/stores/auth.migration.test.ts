import { describe, it, expect, vi } from 'vitest';
import { get } from 'svelte/store';

// Task 113 fix round 1 (F5): signed out, a failed migration says only "Sign in to see why". After
// signing in, the page reads the config again as the admin and shows the real reason, without a
// manual reload.
vi.mock('#lib/utils/api.ts', async (importOriginal) => {
	const actual = await importOriginal<typeof import('#lib/utils/api.ts')>();
	return { ...actual, getConfig: vi.fn(), checkAuth: vi.fn(), setSessionExpiredHandler: vi.fn() };
});

import * as api from '#lib/utils/api.ts';
import { isAuthenticated, mustChangePassword } from './auth';
import { migrationFailure, migrationFailureKind, migrationFailureHint } from './config';

describe('signing in after a failed migration', () => {
	it('reads the config again and shows the admin the real reason', async () => {
		const getConfig = api.getConfig as unknown as ReturnType<typeof vi.fn>;
		// The reason is its kind and the server's plain words (fix round 25: never technical words): an upgrade that was
		// refused, with the upgrade's own words as its hint (the only kind the server sends the signed-in admin).
		const hint = "HOPS couldn't read your saved dashboards, so it didn't change anything. Start HOPS again to try once more.";
		getConfig.mockRejectedValue(new api.MigrationFailedError('upgrade', hint));
		mustChangePassword.set(false);
		isAuthenticated.set(false);
		migrationFailure.set("HOPS isn't available right now.");
		migrationFailureKind.set('unavailable');

		isAuthenticated.set(true);
		await vi.waitFor(() => expect(get(migrationFailureKind)).toBe('upgrade'));
		expect(get(migrationFailureHint)).toBe(hint);
		expect(get(migrationFailure)).toBe("HOPS couldn't update your saved dashboards to this version");
		expect(getConfig).toHaveBeenCalled();
	});
});
