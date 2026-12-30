import type { vi } from 'vitest';
import type { SettingRow, SettingsAnswer, SettingsRuntime } from '#lib/generated/wire.ts';

/**
 * A whole GET /api/settings answer for a test, from the parts the test is about. A row that doesn't say
 * whether its value was chosen is chosen exactly when it differs from its default; the running HOPS is a
 * plain Linux one on port 8080; syslog is Off.
 */
export function settingsAnswer(a: { settings: object[]; runtime?: object; syslogOn?: boolean }): SettingsAnswer {
	const rows = a.settings.map((r) => {
		const row = r as SettingRow;
		return { ...row, chosen: row.chosen ?? ((row.list?.length ?? 0) > 0 || row.value !== row.default) };
	});
	const runtime: SettingsRuntime = { container: false, portMapped: false, os: 'linux', port: 8080, listen: 'all', ...a.runtime };
	return { settings: rows, runtime, syslogOn: a.syslogOn ?? false };
}

type Mock = ReturnType<typeof vi.fn>;

/** The listSettings mock, answering whole answers: what a test gives mockResolvedValue(Once) goes through settingsAnswer. */
export function answering(listSettings: unknown): Mock {
	const mock = listSettings as Mock;
	const always = mock.mockResolvedValue.bind(mock);
	const once = mock.mockResolvedValueOnce.bind(mock);
	mock.mockResolvedValue = ((a: Parameters<typeof settingsAnswer>[0]) => always(settingsAnswer(a))) as Mock['mockResolvedValue'];
	mock.mockResolvedValueOnce = ((a: Parameters<typeof settingsAnswer>[0]) => once(settingsAnswer(a))) as Mock['mockResolvedValueOnce'];
	return mock;
}
