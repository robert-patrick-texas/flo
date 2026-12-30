/** The order of a table. What is not known stands last, whichever way it is sorted. The server gives the same (testdata/sort-words.json). */
export type SortValue = string | number | null | undefined;

const words = new Intl.Collator('en', { numeric: true, sensitivity: 'base' });

export function sorted<T>(rows: readonly T[], value: (row: T) => SortValue, down: boolean): T[] {
	return rows
		.map((row) => [value(row), row] as const)
		.sort(([x], [y]) => {
			if (x == null || y == null) return Number(x == null) - Number(y == null);
			const by =
				typeof x === 'number' && typeof y === 'number'
					? x - y
					: words.compare(String(x), String(y));
			return down ? -by : by;
		})
		.map(([, row]) => row);
}
