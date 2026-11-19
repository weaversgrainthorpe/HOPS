/**
 * The one place a background category is made (Settings › Backgrounds and the background picker, both
 * through the one add form, CategoryAddForm, which checks the name first). A new category starts with no
 * icon (Task 87: a category's icon is optional), and Edit… on Settings › Backgrounds can give it one (it
 * opens straight after Add category there, Task 85).
 */
import { createBackgroundCategory } from '$lib/utils/api';

/** Adds one of your background categories called `name`, with no icon; resolves to its id. A failure throws. */
export async function addBackgroundCategory(name: string): Promise<string> {
	const c = await createBackgroundCategory({ name, icon: '' });
	return c.id;
}
