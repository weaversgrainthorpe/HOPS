import { vi } from 'vitest';
import type { CategoryNotEmpty } from '#lib/generated/wire.ts';

/**
 * HOPS's own refusal to delete a category with something in it and nowhere given to move it (409, the generated wire
 * form; its words are store.DeleteCategory's), for a page test whose delete then goes through the real api.ts: the test
 * proves the page reads what HOPS sends, not an error the test made up. The caller undoes it (vi.unstubAllGlobals).
 */
export function hopsRefusesCategoryDelete(inCategory: number, has: string): void {
	const body: CategoryNotEmpty = {
		error: `Couldn't make the change, nothing was changed: it has ${has}. Choose where they go, then delete the category.`,
		inCategory
	};
	vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status: 409 })));
}
