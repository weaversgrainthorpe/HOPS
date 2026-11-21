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
import { migrationFailure, migrationFailureKind } from './config';

describe('signing in after a failed migration', () => {
	it('reads the config again and shows the admin the real reason', async () => {
		const getConfig = api.getConfig as unknown as ReturnType<typeof vi.fn>;
		getConfig.mockRejectedValue(new api.MigrationFailedError('pre-migration backup failed: disk full', 'layout-upgrade-backup'));
		mustChangePassword.set(false);
		isAuthenticated.set(false);
		migrationFailure.set("HOPS couldn't start this dashboard data. Sign in to see why.");
		migrationFailureKind.set('layout-upgrade-backup');

		isAuthenticated.set(true);
		await vi.waitFor(() => expect(get(migrationFailure)).toBe('pre-migration backup failed: disk full'));
		expect(getConfig).toHaveBeenCalled();
	});
});
