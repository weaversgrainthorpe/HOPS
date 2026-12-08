import { describe, it, expect, vi } from 'vitest';
import { get } from 'svelte/store';

// Task 113 fix round 1 (F5): signed out, a failed migration says only "Sign in to see why". After
// signing in, the page reads the config again as the admin and shows the real reason, without a
// manual reload.
vi.mock('$lib/utils/api', async (importOriginal) => {
	const actual = await importOriginal<typeof import('$lib/utils/api')>();
	return { ...actual, getConfig: vi.fn(), checkAuth: vi.fn(), setSessionExpiredHandler: vi.fn() };
});

import * as api from '$lib/utils/api';
import { isAuthenticated, mustChangePassword } from './auth';
import { migrationFailure, migrationFailureKind, migrationFailureHint } from './config';

describe('signing in after a failed migration', () => {
	it('reads the config again and shows the admin the real reason', async () => {
		const getConfig = api.getConfig as unknown as ReturnType<typeof vi.fn>;
		// The reason is its kind and the server's plain words (fix round 25: never technical words).
		getConfig.mockRejectedValue(new api.MigrationFailedError('layout-upgrade-backup', 'HOPS could not save a copy of your data first'));
		mustChangePassword.set(false);
		isAuthenticated.set(false);
		migrationFailure.set("HOPS isn't available right now.");
		migrationFailureKind.set('unavailable');

		isAuthenticated.set(true);
		await vi.waitFor(() => expect(get(migrationFailureKind)).toBe('layout-upgrade-backup'));
		expect(get(migrationFailureHint)).toBe('HOPS could not save a copy of your data first');
		expect(get(migrationFailure)).toBe("HOPS couldn't update your saved dashboards to this version");
		expect(getConfig).toHaveBeenCalled();
	});
});
