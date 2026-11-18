/** THE count format (UI rulebook 55): en-GB digit grouping, "2,297". */
export function formatCount(n: number): string {
	return n.toLocaleString('en-GB');
}
