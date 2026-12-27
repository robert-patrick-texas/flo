/** Steps of a heatmap, 1 to 9, and the places of its five highest cells. */
export interface Heat {
	step: (v: number) => number;
	/** 1 to 5 for the highest, and 0 for all others. */
	rank: (row: number, col: number) => number;
	/** null: no cell is known. */
	high: number | null;
	/** The smallest cell that is not 0. */
	low: number | null;
	/** How many times the one before each color is. null: the steps are equal. */
	times: number | null;
}

/** `even`: equal steps, for one thing over time. Else each step is a multiple, for things of very different size. */
export function heatOf(
	value: readonly (readonly (number | null | undefined)[])[],
	even: boolean
): Heat {
	const cells = value
		.flatMap((row, r) => row.map((v, c) => ({ v: v ?? 0, r, c })))
		.filter((x) => x.v > 0)
		.sort((a, b) => b.v - a.v);
	const high = cells[0]?.v ?? 0;
	const known = value.some((row) => row.some((v) => v != null));
	const low = cells.at(-1)?.v ?? 0;
	const f = even ? (v: number): number => v : Math.log;
	const span = high > low ? f(high) - f(low) : 0;
	const ranks = new Map(cells.slice(0, 5).map((x, i) => [`${x.r}/${x.c}`, i + 1]));
	return {
		high: known ? high : null,
		low: known ? low : null,
		times: even || span === 0 ? null : Math.exp(span / 8),
		step: (v) => (span === 0 ? 9 : 1 + Math.round(((f(v) - f(low)) / span) * 8)),
		rank: (r, c) => ranks.get(`${r}/${c}`) ?? 0
	};
}
