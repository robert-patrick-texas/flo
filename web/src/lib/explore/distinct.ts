/**
 * The first row of each. A record that arrives between two pages moves the rows down, so the next page can begin with a row
 * that is already there.
 */
export function distinct<R>(rows: readonly R[], same: (row: R) => string): R[] {
	const seen = new Map<string, R>();
	for (const r of rows) if (!seen.has(same(r))) seen.set(same(r), r);
	return [...seen.values()];
}
