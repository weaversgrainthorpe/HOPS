import { confirm } from './confirmModal';
import { toast } from './toast';
import { clearRecent } from '#lib/utils/recentTiles.ts';

/** Clear history (the Recently used row's menu, and Theme settings): asks first, as every Clear does. */
export async function askClearRecent(): Promise<void> {
	const ok = await confirm({
		title: 'Clear the Recently used history?',
		message: "HOPS forgets which tiles you open most in this browser, on every dashboard. The row fills again as you open tiles. Your tiles stay as they are. This can't be undone.",
		confirmText: 'Clear history',
		confirmStyle: 'danger'
	});
	if (!ok) return;
	clearRecent();
	toast.success('Recently used history cleared in this browser');
}
