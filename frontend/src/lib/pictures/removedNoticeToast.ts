/**
 * Task 195 (owner, 2026-11-27): "the first admin to log in will be informed of missing internet links
 * … with an option to go to that page". The admin notice is shown inside Settings; signed in anywhere
 * else (a dashboard), the admin is told by THE short message with a button that goes there: the pattern
 * of Duplicate's "Open" toast (a toast with an action that opens a page in this tab, R8), held 10
 * seconds as that one is when it has more to say. Once per list of removed pictures, per sign-in: a
 * sign-out forgets, so the next sign-in tells again until the notice is dismissed in Settings.
 */
import { toast } from '#lib/stores/toast.ts';
import { REMOVED_PICTURES_HREF } from './removedPictures';
import type { Notice } from '#lib/generated/wire.ts';

/** What this needs of a notice, as GET /api/config sends it (the generated Notice). */
type ToldNotice = Partial<Notice>;

/**
 * The notices that say HOPS removed pictures: the store marks each one (an import's, an upgrade's or a restore's
 * report, by its kind and facts), never told apart here by the shape of its id.
 */
const isRemovedNotice = (n: ToldNotice) => typeof n.id === 'string' && n.picturesRemoved === true;

/** One notice, once per raise: the same notice raised again (a second import of that file) has a new moment. */
const toldKey = (n: ToldNotice) => `${n.id}@${typeof n.at === 'string' ? n.at : ''}`;

const STORE_KEY = 'hops_removed_pictures_told';
let told = new Set<string>();
let loaded = false;
/** This browser's session storage works; when it doesn't (a private window), only this page remembers. */
let stored = true;

function load(): void {
	if (loaded) return;
	loaded = true;
	try {
		const raw = sessionStorage.getItem(STORE_KEY);
		if (raw) told = new Set(JSON.parse(raw) as string[]);
	} catch {
		// No storage (a private window): told is kept for this page only; the notice in Settings stays.
		stored = false;
	}
}

function save(): void {
	if (!stored) return;
	try {
		sessionStorage.setItem(STORE_KEY, JSON.stringify([...told]));
	} catch {
		// As above: only this page remembers (a reload may tell once more; the notice in Settings stays).
		stored = false;
	}
}

/**
 * The words of the short message: the notice's own (the notice in Settings says the rest). Never "from other sites":
 * a picture file of the admin's own that was gone or damaged is on the list too.
 */
export const REMOVED_TOAST_TEXT =
	"Some pictures couldn't be kept. See which, where they were used and why on Settings › Database › Removed pictures.";

/** Whether this page last saw the admin signed in (a real sign-out is signed in → signed out, once checked). */
let wasSignedIn = false;

/**
 * Says it once for each new list while the admin is signed in, outside Settings (inside it the notice says
 * it; review 2, N2). Nothing is decided until HOPS has said whether this browser is signed in (`checked`):
 * every page load starts "signed out, not checked yet", which is never a sign-out. Only a real sign-out
 * forgets what was told. `go` opens a page in this tab.
 */
export function tellRemovedPictures(
	notices: readonly ToldNotice[],
	signedIn: boolean,
	checked: boolean,
	path: string,
	go: (href: string) => unknown
): void {
	if (!checked) return;
	load();
	if (!signedIn) {
		if (wasSignedIn && told.size) {
			told = new Set();
			save();
		}
		wasSignedIn = false;
		return;
	}
	wasSignedIn = true;
	if (path === '/settings' || path.startsWith('/settings/')) return; // the notice is there; nothing is used up
	const fresh = notices.filter((n) => isRemovedNotice(n) && !told.has(toldKey(n)));
	if (fresh.length === 0) return;
	for (const n of fresh) told.add(toldKey(n));
	save();
	toast.add({ type: 'warning', message: REMOVED_TOAST_TEXT, duration: 10000, action: { label: 'Open the list', onClick: () => void go(REMOVED_PICTURES_HREF) } });
}

/** For tests: a reload (the page starts again; this browser's session storage remembers). */
export function forgetPageState(): void {
	told = new Set();
	loaded = false;
	wasSignedIn = false;
}

/** For tests: forget everything. */
export function resetRemovedToast(): void {
	forgetPageState();
	stored = true;
}
