/**
 * The one place a background category is made (Settings › Backgrounds and the background picker, both
 * through the one add form, CategoryAddForm, which checks the name first). Its icon is shown nowhere in
 * HOPS, so none is asked for: every background category gets the same one (the server needs one).
 */
import { createBackgroundCategory } from '$lib/utils/api';

/** The icon every background category has. */
export const BACKGROUND_CATEGORY_ICON = 'mdi:folder-image';

/** Adds one of your background categories called `name`; resolves to its id. A failure throws. */
export async function addBackgroundCategory(name: string): Promise<string> {
	const c = await createBackgroundCategory({ name, icon: BACKGROUND_CATEGORY_ICON });
	return c.id;
}
