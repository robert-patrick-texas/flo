/** Coverage over time as stretches: 250 sites by 800 cells are too many to draw one by one, and most are the same. */
import type { Schema } from '../api/client.ts';
import type { Values } from '../charts/series.ts';

export type CellState = 'complete' | 'part' | 'silent' | 'unknown';
export interface Stretch {
	/** The first cell, and the one after the last. */
	from: number;
	to: number;
	state: CellState;
	value: number | null;
}

/** null is not known, and 0 is a silent router: they are not the same. */
const stateOf = (v: number | null): CellState =>
	v === null ? 'unknown' : v >= 1 ? 'complete' : v > 0 ? 'part' : 'silent';

export function stretchesOf(values: Values): Stretch[] {
	const out: Stretch[] = [];
	for (const [i, value] of values.entries()) {
		const last = out.at(-1);
		if (last && last.value === value) last.to = i + 1;
		else out.push({ from: i, to: i + 1, state: stateOf(value), value });
	}
	return out;
}

const gapsOf = (values: Values): number => values.filter((v) => v === null || v < 1).length;
export const gaps = (row: Schema['CoverageRow']): number => gapsOf(row.in) + gapsOf(row.out);

/** The mean of a row, or null when a part of it is not known: then nobody can say the share of the whole. */
export function shareOf(values: Values): number | null {
	if (values.length === 0) return null;
	let sum = 0;
	for (const v of values) {
		if (v === null) return null;
		sum += v;
	}
	return sum / values.length;
}

/** Rows that broke, with the most missing first; then sites that no router ever counts; then those that are complete. */
const rank = (row: Schema['CoverageRow']): number => (gaps(row) === 0 ? 2 : row.no_router ? 1 : 0);
export const worstFirst = (rows: readonly Schema['CoverageRow'][]): Schema['CoverageRow'][] =>
	rows.toSorted(
		(a, b) =>
			rank(a) - rank(b) ||
			gaps(b) - gaps(a) ||
			a.site.name.localeCompare(b.site.name, 'en', { numeric: true })
	);
