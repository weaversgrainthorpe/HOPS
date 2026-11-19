/**
 * The one place a background category is made (Settings › Backgrounds and the background picker, both
 * through the one add form, CategoryAddForm, which checks the name first). Every category has an icon
 * (Task 82): the add form gives the kind's folder (as the server does when none is sent), and Edit… on
 * Settings › Backgrounds changes it (it opens straight after Add category there, Task 85).
 */
import { createBackgroundCategory } from '$lib/utils/api';
import { CATEGORY_DEFAULT_ICON } from '$lib/icons/categoryIcon';

/** Adds one of your background categories called `name` with `icon`; resolves to its id. A failure throws. */
export async function addBackgroundCategory(name: string, icon: string = CATEGORY_DEFAULT_ICON.background): Promise<string> {
	const c = await createBackgroundCategory({ name, icon: icon || CATEGORY_DEFAULT_ICON.background });
	return c.id;
}
