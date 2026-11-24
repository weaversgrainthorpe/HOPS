/**
 * Where each Source's own categories are read from (Task 149): the generated modules, each its own
 * chunk through a dynamic import(), so none loads until its Source is chosen. (The server keeps its own
 * copy of the Dashboard Icons data to put its app-icon rows in HOPS categories, Task 154.) Kept apart
 * from setCategories.ts so tests can stand in for the data.
 */
import type { RawSetCategories, SetSource } from './setCategories';

export async function importSetCategories(source: SetSource): Promise<RawSetCategories> {
	const m =
		source === 'mdi'
			? await import('./set-categories-mdi')
			: source === 'dashboard'
				? await import('./set-categories-dashboard')
				: await import('./set-categories-fa');
	return m.SET_CATEGORIES as RawSetCategories;
}
