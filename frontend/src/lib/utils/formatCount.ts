/** THE count format (UI rulebook 55): en-GB digit grouping, "2,297". */
export function formatCount(n: number): string {
	return n.toLocaleString('en-GB');
}

/** THE counted noun (rulebook 55): "1 tile", "12,345 tiles", in the one number style. */
export function countWords(n: number, one: string, many = `${one}s`): string {
	return `${formatCount(n)} ${n === 1 ? one : many}`;
}
