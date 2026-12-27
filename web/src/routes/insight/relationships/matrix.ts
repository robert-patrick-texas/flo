/** Who sends to whom: the kinds of a matrix, its two sides in one order, and the pairs that share the most. */
import type { Schema } from '#lib/api/client.ts';
import { heatOf, type Heat } from '#lib/charts/heat.ts';
import { absent, isPlace, type Seen } from '#lib/charts/known.ts';
import { grid, idOf, REST, type Grid, type Ranked } from '#lib/charts/series.ts';
import { slight } from '#lib/frame/states.ts';
import { both, figure, percent, sum, whole, type Measure } from '#lib/format.ts';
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

/** Outside, not known and none are no sites, and 0 is no region, no group and no organization. */
const isOne = (k: Kind, key: Key): boolean =>
	!key.rest && key.id !== '0' && (k.field !== 'site' || isPlace(key.id));

/** One of a matrix by its ID. */
export const keyIn = (g: Grid, id: string | undefined): Key | undefined =>
	[...g.rows, ...g.cols].find((k) => !k.rest && k.id === id);

/** What one sends to another. undefined: the limit cut one of the two off that side. */
export function cellsOf(g: Grid): (from: string, to: string) => number | null | undefined {
	const [atRow, atCol] = [g.rows, g.cols].map((keys) => new Map(keys.map((k, i) => [idOf(k), i])));
	return (from, to) => g.value[atRow?.get(from) ?? -1]?.[atCol?.get(to) ?? -1];
}

/** Whether a term is about the matrix itself: it then keeps all its rows, and dims those that are not chosen. */
export const isOwn = (k: Kind, t: Term): boolean =>
	[k.near, k.far, `src.${k.field}`, `dst.${k.field}`].some((f) => isChosen(t, f));

/**
 * The ends of a pair, the near one first. Other terms can fix which one that is: a chosen site is always the near end, and then the
 * pair the other way around has no traffic. What goes out in a cell has its sender at the near end, and what comes in has
 * its receiver there. For a router, in and out say something else.
 */
export function inOrder(a: Seen, others: boolean, from: string, to: string): [string, string] {
	if (!others || a.asked?.view === 'interface') return [from, to];
	let [first, second] = [0, 0];
	for (const { key, in: got, out } of a.rows) {
		const [x, y] = key.map(idOf);
		if (x === from && y === to) [first, second] = [first + (out ?? 0), second + (got ?? 0)];
		if (x === to && y === from) [first, second] = [first + (got ?? 0), second + (out ?? 0)];
	}
	return second > first ? [to, from] : [from, to];
}

/** The selection for one end and the other. Chosen already, the two go away again. */
export function withPair(choices: readonly Choice[], k: Kind, near: string, far: string): Choice[] {
	const has = (field: string, id: string): boolean =>
		choices.some((c) => isChosen(c.term, field) && c.term.values.join() === id);
	const others = choices.filter((c) => !isOwn(k, c.term));
	if (has(k.near, near) && has(k.far, far)) return others;
	const term = (field: string, id: string): Choice => ({ term: { field, op: 'is', values: [id] } });
	// Beside a region, "site" alone is also met by another site of the region with this one at the far end.
	const own = near === far ? `near.${k.field}` : k.near;
	return [...others, term(own, near), term(k.far, far)];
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
	const without = absent(answer, answer.columns);
	const value = (r: Key, c: Key): number | null | undefined => {
		const [i, k] = [atRow.get(idOf(r)), atCol.get(idOf(c))];
		if (i !== undefined && k !== undefined) return g.value[i]?.[k];
		const v = without(r, c);
		if (i !== undefined || complete || v !== 0) return v;
		return slight(answer.info) ? undefined : null;
	};
	return { rows, cols, value: rows.map((r) => cols.map((c) => value(r, c))) };
}

export interface Pair extends Ranked {
	near: Key;
	far: Key;
}
/** What each two share, both ways together, the largest first. In is what the first one receives. */
function pairsIn(g: Grid): Pair[] {
	const cell = cellsOf(g);
	const all = new Map([...g.rows, ...g.cols].filter((x) => !x.rest).map((x) => [x.id, x]));
	const list = [...all.values()];
	return list
		.flatMap((near, i) =>
			list.slice(i + 1).map((far): Pair => {
				const [out, back] = [cell(near.id, far.id) ?? null, cell(far.id, near.id) ?? null];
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
const isPair = (k: Kind, p: Pair): boolean => isOne(k, p.near) && isOne(k, p.far);
/** The pairs of two sites, two regions and so on. */
export const pairsOf = (k: Kind, g: Grid): Pair[] => pairsIn(g).filter((p) => isPair(k, p));

/** Which pairs the page is about: those of what is chosen at one end alone. Two chosen ends are a pair, with a panel of its own. */
export function isAbout(k: Kind, terms: readonly Term[]): (p: Pair) => boolean {
	const [near = [], far = []] = [k.near, k.far].map((f) =>
		terms.filter((t) => isChosen(t, f)).flatMap((t) => t.values)
	);
	const lit = isLit(near, far);
	return (p) => (near.length > 0 && far.length > 0) || lit(p.near.id, p.far.id);
}

/** The name of this list in a pin: its question is that of the matrix. */
export const PAIRS = 'pairs';

/** "Larger, but not between two sites: S03 and Outside, with 20%." Nothing where the largest pair of all is one of those. */
export function larger(
	k: Kind,
	answer: Seen,
	g: Grid,
	about: (p: Pair) => boolean = () => true
): string {
	const p = pairsIn(g).find(about);
	if (!p || isPair(k, p)) return '';
	const share = shareOf(p, answer);
	return `Larger, but not between two ${k.many}: ${p.near.name} and ${p.far.name}, with ${share === null ? figure(p, answer.measure) : percent(share)}.`;
}

/** Whether the limit cut some off. */
export const isCut = (g: Grid): boolean => [...g.rows, ...g.cols].some((k) => k.rest);

/**
 * Whether no pair can be larger than the first one. The limit keeps those with the most traffic, and two that it cut can share more
 * with each other. What they have is in the cells of the rest: a pair is in two of these at most.
 */
export function isLargest(g: Grid, pairs: readonly Pair[]): boolean {
	const [first, ...others] = pairs;
	if (!first || !isCut(g)) return true;
	const row = g.rows.findIndex((k) => idOf(k) === REST);
	const col = g.cols.findIndex((k) => idOf(k) === REST);
	const most =
		2 * Math.max(0, ...[...(g.value[row] ?? []), ...g.value.map((r) => r[col])].map((v) => v ?? 0));
	return (
		both(first) >= most &&
		others.every((p) => (p.in !== null && p.out !== null) || both(p) + most <= both(first))
	);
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

/** Whether two amounts are not of the same traffic. Two rates can differ a little: each is over the minutes with data. */
export const isOther = (a: number | null, b: number | null): boolean =>
	a !== null && b !== null && Math.abs(a - b) > 0.01 * Math.max(a, b);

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
