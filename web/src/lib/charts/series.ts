/** From an answer of the API to what the charts draw. A point without data stays null all the way. */
import { both, sum, type Measure, type Value } from '../format.ts';
import type { Answer } from '../ask/ask.ts';
import type { Schema } from '../api/client.ts';

export type Values = readonly (number | null)[];
type Row = Schema['Row'];
type Key = Schema['Key'];

/** The slots in the order of every stack, key and column. charts.css has the colors. */
export const ORDER = [1, 3, 5, 4, 6, 2, 7, 8, 0, 9] as const;
/** Unclassified has a color of its own, and a category without a color joins "Other". They are never added up. */
const UNCLASSIFIED = 0;
const OTHER = 9;
/** Traffic as a whole is no application: it is drawn in the two neutrals. */
export const PLAIN = -1;

export interface Band {
	/** The ID, or "other". */
	key: string;
	name: string;
	short: string;
	slot: number;
	in: Values;
	out: Values;
	/** Over the whole period, without its gaps. */
	mean: { in: number | null; out: number | null };
}
export interface Series {
	/** The first point, and the length of one, in milliseconds. */
	start: number;
	step: number;
	n: number;
	measure: Measure;
	bands: Band[];
	total: Band;
	/** For each point, 0 to 1. null: not known. */
	covered: Values;
	peak: { at: number; dir: 'in' | 'out'; value: number } | null;
}

/** The slot of a category: that of the API, or one of the two grays. */
export const slotOf = (key: Pick<Key, 'id' | 'slot' | 'rest'>): number =>
	key.slot ? key.slot : key.id === '1' && !key.rest ? UNCLASSIFIED : OTHER;

/** For a narrow band and a small screen. */
export function short(name: string): string {
	if (name === 'Microsoft 365') return 'M365';
	const word = name.length <= 8 ? name : (name.split(' ')[0] ?? name);
	return word.length <= 9 ? word : word.slice(0, 7) + '.';
}

export const fill = (slot: number, dir: 'in' | 'out' | 'sum' = 'in'): string =>
	slot === PLAIN ? (dir === 'out' ? 'var(--flow-out)' : 'var(--flow-in)') : `var(--app-${slot})`;

const blank = (n: number): Values => new Array<null>(n).fill(null);

function add(rows: readonly Row[], key: 'points_in' | 'points_out', n: number): Values {
	return Array.from({ length: n }, (_, i) => sum(rows.map((r) => r[key]?.[i])));
}

function band(key: string, name: string, slot: number, rows: readonly Row[], n: number): Band {
	return {
		key,
		name,
		short: short(name),
		slot,
		in: rows.length > 0 ? add(rows, 'points_in', n) : blank(n),
		out: rows.length > 0 ? add(rows, 'points_out', n) : blank(n),
		mean: { in: sum(rows.map((r) => r.in)), out: sum(rows.map((r) => r.out)) }
	};
}

/** A series by application, by anything else, or of the whole. */
export function seriesOf(answer: Answer): Series {
	const n = answer.points ?? answer.total.points_in?.length ?? 0;
	const step = (answer.info.step ?? 60) * 1000;
	const isApp = answer.columns[0] === 'app';
	const own: Band[] = [];
	const rest: Row[] = answer.rest.count > 0 ? [answer.rest.row] : [];
	for (const [i, row] of answer.rows.entries()) {
		const key = row.key[0];
		if (!key) continue;
		const slot = isApp ? slotOf(key) : (ORDER[i] ?? OTHER);
		if (slot === OTHER || key.rest) rest.push(row);
		else own.push(band(key.id, key.name, slot, [row], n));
	}
	if (isApp) own.sort((a, b) => place(a.slot) - place(b.slot));
	if (rest.length > 0) own.push(band('other', 'Other', OTHER, rest, n));
	const total = band('total', 'Total', PLAIN, [answer.total], n);
	return {
		start: Date.parse(answer.start ?? answer.info.from),
		step,
		n,
		measure: answer.measure,
		bands: own.length > 0 ? own : [{ ...total, name: 'All traffic' }],
		total,
		covered: answer.covered ?? blank(n),
		peak:
			answer.peak && answer.peak.value > 0
				? { at: Date.parse(answer.peak.at), dir: answer.peak.direction, value: answer.peak.value }
				: null
	};
}
const place = (slot: number): number => (ORDER as readonly number[]).indexOf(slot);

export interface Ranked {
	id: string;
	name: string;
	detail?: string;
	slot?: number;
	in: number | null;
	out: number | null;
	before?: { in: number | null; out: number | null };
	trend?: Values;
}

/** The rows of a ranking. Column 0 gives the name, unless said otherwise. */
export function ranked(answer: Answer, column = 0): Ranked[] {
	const isApp = answer.columns[column] === 'app';
	return answer.rows.flatMap((row) => {
		const key = row.key[column];
		if (!key) return [];
		const known: Ranked = { id: key.id, name: key.name, in: row.in, out: row.out };
		if (key.detail) known.detail = key.detail;
		if (isApp) known.slot = slotOf(key);
		if (row.trend) known.trend = row.trend;
		if (row.before_in !== undefined || row.before_out !== undefined)
			known.before = { in: row.before_in ?? null, out: row.before_out ?? null };
		return [known];
	});
}

export interface Grid {
	rows: Key[];
	cols: Key[];
	/** value[row][column]. null: not known. 0: nothing. */
	value: (number | null)[][];
}

const total = (row: { in: Value; out: Value }): number | null =>
	row.in == null && row.out == null ? null : both(row);

/** The two columns of a cross as a table, the largest first. Applications keep the order of the stack. */
export function grid(answer: Answer, rowAt = 0, colAt = 1): Grid {
	const rows = new Map<string, Key>();
	const cols = new Map<string, Key>();
	const cells = new Map<string, number | null>();
	const weight = new Map<string, number>();
	for (const row of answer.rows) {
		const r = row.key[rowAt];
		const c = row.key[colAt];
		if (!r || !c) continue;
		const v = total(row);
		rows.set(idOf(r), r);
		cols.set(idOf(c), c);
		const at = idOf(r) + '\n' + idOf(c);
		cells.set(at, cells.has(at) ? sum([cells.get(at), v]) : v);
		weight.set('r' + idOf(r), (weight.get('r' + idOf(r)) ?? 0) + (v ?? 0));
		weight.set('c' + idOf(c), (weight.get('c' + idOf(c)) ?? 0) + (v ?? 0));
	}
	const order = (side: 'r' | 'c', field: string | undefined) => (a: Key, b: Key) =>
		Number(a.rest ?? false) - Number(b.rest ?? false) ||
		(field === 'app' ? place(slotOf(a)) - place(slotOf(b)) : 0) ||
		(weight.get(side + idOf(b)) ?? 0) - (weight.get(side + idOf(a)) ?? 0);
	const R = [...rows.values()].sort(order('r', answer.columns[rowAt]));
	const C = [...cols.values()].sort(order('c', answer.columns[colAt]));
	return {
		rows: R,
		cols: C,
		value: R.map((r) => C.map((c) => cells.get(idOf(r) + '\n' + idOf(c)) ?? 0))
	};
}
/** What a cut left over has no ID of its own. */
export const idOf = (key: Key): string => (key.rest ? 'rest' : key.id);
