/** Who sends to whom: the kinds of a matrix, its two sides in one order, and the pairs that share the most. */
import type { Schema } from '#lib/api/client.ts';
import { heatOf, type Heat } from '#lib/charts/heat.ts';
import { isNothing, type Seen } from '#lib/charts/known.ts';
import { grid, idOf, type Grid, type Ranked } from '#lib/charts/series.ts';
import { both, sum, whole, type Measure } from '#lib/format.ts';
import { isChosen, type Choice, type Term } from '#lib/state/terms.ts';
import type { Numbers } from '#lib/table/numbers.ts';

type Key = Schema['Key'];

export interface Kind {
	id: string;
	/** The tab. */
	name: string;
	/** One of them, and several. */
	one: string;
	many: string;
	field: string;
	/** The terms for one at this end and one at the other. A group alone is about the far end (contract/query.md). */
	near: string;
	far: string;
	steps: readonly number[];
	start: number;
}
const kind = (
	id: string,
	name: string,
	one: string,
	field: string,
	more: Partial<Kind> = {}
): Kind => ({
	id,
	name,
	one,
	many: name.toLowerCase(),
	field,
	near: field,
	far: `far.${field}`,
	steps: [6, 12, 25, 50],
	start: 12,
	...more
});
export const KINDS: readonly Kind[] = [
	kind('sites', 'Sites', 'site', 'site', { steps: [12, 25, 50, 100], start: 50 }),
	kind('regions', 'Regions', 'region', 'region'),
	kind('groups', 'Traffic groups', 'group', 'group', { near: 'near.group', far: 'group' }),
	kind('organizations', 'Organizations', 'organization', 'organization')
];

/** Outside, not known and none are no sites. */
const NO_SITE = new Set(['1', '2', '3']);
const isOne = (k: Kind, key: Key): boolean =>
	!key.rest && !(k.field === 'site' && NO_SITE.has(key.id));

/** Whether a term is about the matrix itself: it then keeps all its rows, and dims those that are not chosen. */
export const isOwn = (k: Kind, t: Term): boolean =>
	[k.near, k.far, `src.${k.field}`, `dst.${k.field}`].some((f) => isChosen(t, f));

/** The selection for one end and the other. Chosen already, the two go away again. */
export function withPair(choices: readonly Choice[], k: Kind, near: string, far: string): Choice[] {
	const has = (field: string, id: string): boolean =>
		choices.some((c) => isChosen(c.term, field) && c.term.values.join() === id);
	const others = choices.filter((c) => !isOwn(k, c.term));
	if (has(k.near, near) && has(k.far, far)) return others;
	const term = (field: string, id: string): Choice => ({ term: { field, op: 'is', values: [id] } });
	return [...others, term(k.near, near), term(k.far, far)];
}

/**
 * Which cells the choice is about: both ways of a pair, or the row and the column of what is chosen at one end alone. Without a
 * choice it is every cell.
 */
export const isLit =
	(near: readonly string[], far: readonly string[]) =>
	(from: string, to: string): boolean => {
		if (near.length > 0 && far.length > 0)
			return (near.includes(from) && far.includes(to)) || (far.includes(from) && near.includes(to));
		const one = [...near, ...far];
		return one.length === 0 || one.includes(from) || one.includes(to);
	};

export type Order = 'volume' | 'name';
export const ORDERS: readonly { id: Order; name: string }[] = [
	{ id: 'volume', name: 'Most traffic' },
	{ id: 'name', name: 'Name' }
];

const byName = new Intl.Collator('en', { numeric: true });

/**
 * A row sends and a column receives, and both sides have one order. Where nothing was cut from a side, it has every one of the
 * other side too. One that only received has a row: it sent nothing, or no router counts what it sends, and only a complete
 * answer knows which.
 */
export function square(answer: Seen, order: Order): Grid {
	const g = grid(answer);
	const weight = new Map<string, number>();
	g.value.forEach((row, r) =>
		row.forEach((v, c) => {
			for (const k of [g.rows[r], g.cols[c]])
				if (k) weight.set(idOf(k), (weight.get(idOf(k)) ?? 0) + (v ?? 0));
		})
	);
	const complete = answer.info.coverage.status === 'complete';
	const fill = (own: readonly Key[], other: readonly Key[]): Key[] =>
		own.some((k) => k.rest)
			? [...own]
			: [...own, ...other.filter((k) => !k.rest && !own.some((o) => o.id === k.id))];
	const sort = (keys: Key[]): Key[] =>
		keys.sort(
			(a, b) =>
				Number(a.rest ?? false) - Number(b.rest ?? false) ||
				(order === 'name' ? 0 : (weight.get(idOf(b)) ?? 0) - (weight.get(idOf(a)) ?? 0)) ||
				byName.compare(a.name, b.name)
		);
	const [rows, cols] = [sort(fill(g.rows, g.cols)), sort(fill(g.cols, g.rows))];
	const place = (keys: readonly Key[]) => new Map(keys.map((k, i) => [idOf(k), i]));
	const [atRow, atCol] = [place(g.rows), place(g.cols)];
	const nothing = isNothing(answer, answer.columns);
	const value = (r: Key, c: Key): number | null => {
		const [i, k] = [atRow.get(idOf(r)), atCol.get(idOf(c))];
		if (i !== undefined && k !== undefined) return g.value[i]?.[k] ?? null;
		return i === undefined ? (complete ? 0 : null) : nothing(r, c) ? 0 : null;
	};
	return { rows, cols, value: rows.map((r) => cols.map((c) => value(r, c))) };
}

export interface Pair extends Ranked {
	near: Key;
	far: Key;
}
/**
 * What two of them share, both ways together, the largest first. In is what the first one receives.
 */
export function pairsOf(k: Kind, g: Grid): Pair[] {
	const [atRow, atCol] = [g.rows, g.cols].map((keys) => new Map(keys.map((x, i) => [x.id, i])));
	const cell = (from: Key, to: Key): number | null =>
		g.value[atRow?.get(from.id) ?? -1]?.[atCol?.get(to.id) ?? -1] ?? null;
	const all = new Map([...g.rows, ...g.cols].filter((x) => isOne(k, x)).map((x) => [x.id, x]));
	const list = [...all.values()];
	return list
		.flatMap((near, i) =>
			list.slice(i + 1).map((far): Pair => {
				const [out, back] = [cell(near, far), cell(far, near)];
				return {
					id: `${near.id} ${far.id}`,
					name: `${near.name} – ${far.name}`,
					in: back,
					out,
					near,
					far
				};
			})
		)
		.filter((p) => both(p) > 0)
		.sort((a, b) => both(b) - both(a));
}

/** The numbers behind the list of pairs. */
export const ofPairs = (pairs: readonly Pair[], measure: Measure): Numbers => ({
	columns: [
		{ name: 'One' },
		{ name: 'The other' },
		{ name: 'To the one', measure },
		{ name: 'To the other', measure }
	],
	rows: pairs.map((p) => ({ cells: [p.near.name, p.far.name, p.in ?? null, p.out ?? null] }))
});

/** The share of all traffic. null: a part of it is not known. */
export function shareOf(pair: Pair, answer: Seen): number | null {
	const [own, all] = [sum([pair.in, pair.out]), whole(answer.total, answer.measure)];
	return own === null || !all ? null : own / all;
}

/** The colors: over the whole table, or in each row by itself. A row then shows whom its own one sends to most. */
export function stepsOf(
	g: Grid,
	byRow: boolean
): { step: (r: number, c: number) => number; heat: Heat } {
	const heat = heatOf(g.value, false);
	const rows = byRow ? g.value.map((row) => heatOf([row], false)) : [];
	return { heat, step: (r, c) => (rows[r] ?? heat).step(g.value[r]?.[c] ?? 0) };
}
