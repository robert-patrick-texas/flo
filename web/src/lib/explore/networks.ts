/**
 * The other end by network: each site and data center, and in the place of "Outside" each provider there. The API has no
 * one field for that, so two answers become one. Both are about the same flows: the second one is what the first calls
 * outside.
 */
import type { Schema } from '../api/client.ts';
import { chart, type Answer, type Question } from '../ask/ask.ts';
import { both, sum, type Value } from '../format.ts';
import { focus } from '../state/focus.svelte.ts';
import { isChosen } from '../state/terms.ts';
import { narrow } from './pick.ts';

type Row = Schema['Row'];
type Key = Schema['Key'];

export const SITE = 'far.site';
export const PROVIDER = 'far.provider';
/** The choice of both, for a chart that lets people choose its fields. */
export const NETWORK = { id: 'network', name: 'Other end: network' };
/** The site of every address outside (contract/query.md). */
const OUTSIDE = '1';
const REST: Key = { id: '', name: 'All others', rest: true };

/**
 * A question by the other end. It keeps all networks after a click on one of them, a site as well as a provider. `also` is
 * another field that the chart is about.
 */
export function byNetwork(part: Parameters<typeof chart>[0], also = PROVIDER): Question {
	const q = chart(part, SITE);
	const own = (q.selection ?? []).filter((t) => !isChosen(t, PROVIDER) && !isChosen(t, also));
	return { ...q, selection: own };
}

/** The same question about the providers of what is outside. */
export const outsideOf = (q: Question): Question => ({
	...q,
	group_by: (q.group_by ?? []).map((f) => (f === SITE ? PROVIDER : f)),
	selection: [...(q.selection ?? []), { field: SITE, op: 'is', values: [OUTSIDE] }]
});

const withKey = (row: Row, column: number, key: Key): Row => ({
	...row,
	key: row.key.map((k, i) => (i === column ? key : k))
});

/** Two measured amounts. undefined is a direction that nobody asked for, and it stays so. */
const add = (a: Value, b: Value): number | null =>
	a === undefined && b === undefined ? (undefined as unknown as null) : sum([a, b]);

/**
 * One of the answers may cut an application that the other one names. Then that one joins the rest in both: named in one
 * answer alone, it would show a part of its traffic as all of it.
 */
function level(rows: readonly Row[], other: readonly Row[], column: number): Row[] {
	const cut = other.some((r) => r.key[column]?.rest);
	const named = new Set(other.map((r) => r.key[column]?.id));
	return rows.map((r) => {
		const key = r.key[column];
		return cut && key && !key.rest && !named.has(key.id) ? withKey(r, column, REST) : r;
	});
}

/** The IDs then say the field too: "far.site:105" and "far.provider:1301". */
export function split(places: Answer, outside: Answer): Answer {
	const at = places.columns.indexOf(SITE);
	const named = (row: Row, field: string): Row => {
		const key = row.key[at];
		if (!key || key.rest) return withKey(row, at, REST);
		const name = field === PROVIDER && key.id === '0' ? 'Other Internet' : key.name;
		return withKey(row, at, { ...key, id: `${field}:${key.id}`, name });
	};
	let inside = places.rows.filter((r) => r.key[at]?.id !== OUTSIDE || r.key[at]?.rest);
	let beyond = outside.rows;
	// Without the row "Outside", the limit cut it off or there is none: its providers would then count twice.
	if (inside.length === places.rows.length) beyond = [];
	places.columns.forEach((_, i) => {
		if (i === at || beyond.length === 0) return;
		inside = level(inside, outside.rows, i);
		beyond = level(beyond, places.rows, i);
	});
	const rest = beyond.length > 0 ? outside.rest : null;
	return {
		...places,
		rows: [...inside.map((r) => named(r, SITE)), ...beyond.map((r) => named(r, PROVIDER))],
		rest: rest
			? {
					count: places.rest.count + rest.count,
					row: {
						...places.rest.row,
						in: add(places.rest.row.in, rest.row.in),
						out: add(places.rest.row.out, rest.row.out)
					}
				}
			: places.rest
	};
}

/** The largest values of a column. The others become one, so that the sum stays. */
export function cut(answer: Answer, column: number, most: number): Answer {
	const weight = new Map<string, number>();
	for (const r of answer.rows) {
		const key = r.key[column];
		if (key && !key.rest) weight.set(key.id, (weight.get(key.id) ?? 0) + both(r));
	}
	const kept = new Set(
		[...weight]
			.sort((a, b) => b[1] - a[1])
			.slice(0, most)
			.map(([id]) => id)
	);
	return {
		...answer,
		rows: answer.rows.map((r) => (kept.has(r.key[column]?.id ?? '') ? r : withKey(r, column, REST)))
	};
}

/** "far.provider:1301" as the field and the value of a term. */
export function endOf(id: string): { field: string; id: string } {
	const at = id.indexOf(':');
	return { field: id.slice(0, at), id: id.slice(at + 1) };
}
export const pickEnd = (id: string, name: string): void => narrow([{ ...endOf(id), name }]);
export const pickedEnds = (): string[] =>
	[SITE, PROVIDER].flatMap((f) => focus.picked(f).map((id) => `${f}:${id}`));
