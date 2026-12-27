/** What a panel and a pin draw alike from an answer. */
import type { Answer } from '../ask/ask.ts';
import { absentSite } from '../charts/known.ts';
import { flowsOf } from '../charts/sankey.ts';
import { grid, idOf, PLAIN, restOf, short, type Grid, type Ranked } from '../charts/series.ts';
import { whole } from '../format.ts';

/** More columns than this have no room for figures. */
export const DENSE = 12;
/** A chart that is less wide has room for two columns of streams: the last ones. The table has them all. */
export const NARROW = 560;

/** The heads of a heatmap. A name opens the page of its thing. */
export const headsOf = (keys: Grid['rows'], page: (id: string) => string | undefined) =>
	keys.map((k) => ({
		id: idOf(k),
		name: k.name,
		short: short(k.name),
		href: k.rest ? undefined : page(k.id)
	}));

/** The squares of a ranking, with one part for all that was cut. */
export function sharesOf(a: Answer, rows: readonly Ranked[]) {
	const rest = restOf(a);
	return [...rows, ...(rest ? [rest] : [])].map((r) => ({
		id: r.id,
		name: r.name,
		value: whole(r, a.measure)
	}));
}

/** The streams between the columns, from this one on. */
export function streamsOf(a: Answer, from: number) {
	const fields = a.columns.slice(from);
	const app = fields.indexOf('app');
	const f = flowsOf(
		fields.slice(1).map((_, i) => grid(a, from + i, from + i + 1)),
		app
	);
	// Without an application nothing has a color of its own.
	return app < 0 ? { ...f, links: f.links.map((l) => ({ ...l, slot: PLAIN })) } : f;
}

/**
 * The traffic of a site on a map. Of one without a row, `absentSite` says what is known, and nobody knows it of a site that is
 * `later` than the answer.
 */
export function trafficOf(
	a: Answer,
	later?: ReadonlySet<number>
): (id: number) => number | null | undefined {
	const rows = new Map(a.rows.map((r) => [r.key[0]?.id ?? '', whole(r, a.measure)]));
	const without = absentSite(a);
	return (id) => {
		const row = rows.get(String(id));
		return row !== undefined ? row : later?.has(id) ? null : without(String(id));
	};
}
