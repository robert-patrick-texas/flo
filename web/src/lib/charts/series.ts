/** From an answer of the API to what the charts draw. A point without data stays null all the way. */
import {
	both,
	count as number,
	figure,
	isRate,
	sum,
	whole,
	type Measure,
	type Value
} from '../format.ts';
import type { Answer } from '../ask/ask.ts';
import type { Schema } from '../api/client.ts';
import { brief } from './brief.ts';
import { absent, BY_NUMBER, type Seen } from './known.ts';

export type Values = readonly (number | null)[];
type Row = Schema['Row'];
type Key = Schema['Key'];

/** The slots in the order of every stack, key and column. charts.css has the colors. */
export const ORDER = [1, 3, 5, 4, 6, 2, 7, 8, 0, 9] as const;
/** Unclassified has a color of its own, and a category without a color joins "Other". They are never added up. */
const UNCLASSIFIED = 0;
const OTHER = 9;
/** Traffic as a whole is no application: it is drawn in the two neutrals, one for each direction. */
export const PLAIN = -1;
/** Sites, routers and the like are no applications either: their bands take the two neutrals in turn. */
const NEUTRAL = [-2, -3] as const;
/** More bands than this cannot be told apart. The smaller ones join "Other". */
const MOST_BANDS = 9;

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
	/** When a point begins, in milliseconds. That of `n` is the end of the last one. */
	time: (i: number) => number;
	/** The length of a point. When the clocks change, one can be an hour longer or shorter: add no steps up, ask `time`. */
	step: number;
	/** How much of a point is inside the period, in milliseconds: the period can cut the first and the last one. */
	inside: (i: number) => number;
	n: number;
	measure: Measure;
	/** The directions that were asked for. */
	dirs: readonly ('in' | 'out')[];
	bands: Band[];
	total: Band;
	/** For each point, 0 to 1. null: not known. */
	covered: Values;
	peak: { at: number; dir: 'in' | 'out'; value: number } | null;
}

/** The slot of a category: that of the API, or one of the two grays. */
export const slotOf = (key: Pick<Key, 'id' | 'slot' | 'rest'>): number =>
	key.slot ? key.slot : key.id === '1' && !key.rest ? UNCLASSIFIED : OTHER;

/** The first word, for a narrow band and a small screen. Beside others that begin alike, `shorts` tells them apart. */
export function short(name: string): string {
	if (name === 'Microsoft 365') return 'M365';
	// "09:00" and "Monday", where 24 hours stand beside each other.
	if (/^\d\d:00$/.test(name)) return name.slice(0, 2);
	if (/^(Mon|Tues|Wednes|Thurs|Fri|Satur|Sun)day$/.test(name)) return name.slice(0, 3);
	const word = name.length <= 8 ? name : (name.split(' ')[0] ?? name);
	return word.length <= 9 ? word : word.slice(0, 7) + '…';
}
/** Each name whole where it has at most `most` letters, else its first word, and where that says too little, a part of it. */
export function shorts(names: readonly string[], most = 7): string[] {
	const words = names.map(short);
	const parts = brief(names, most);
	return names.map((name, i) => {
		const word = words[i] ?? name;
		const clear = !word.endsWith('…') && names.every((n, k) => n === name || words[k] !== word);
		return (name.length > most + 1 && clear ? word : parts[i]) ?? name;
	});
}

export function fill(slot: number, dir: 'in' | 'out' | 'sum' = 'in'): string {
	if (slot >= 0) return `var(--app-${slot})`;
	return slot === NEUTRAL[1] || (slot === PLAIN && dir === 'out')
		? 'var(--flow-out)'
		: 'var(--flow-in)';
}
/** Whether a band has one of two colors in turn: then its color says nothing of what it is. */
export const inTurn = (slot: number): boolean => slot < PLAIN;
/** The color of words that stand on a band. */
export const ink = (slot: number): string => fill(slot).replace(')', '-on)');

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

/** How much of each point lies inside the period. */
export const insideOf =
	(time: (i: number) => number, from: number, to: number) =>
	(i: number): number =>
		Math.max(0, Math.min(time(i + 1), to) - Math.max(time(i), from));

/** The times of steps that are all as long, in seconds. */
export function evenly(
	begin: string,
	seconds: number,
	info: { from: string; to: string }
): Pick<Series, 'time' | 'step' | 'inside'> {
	const [start, step] = [Date.parse(begin), seconds * 1000];
	const time = (i: number): number => start + i * step;
	return { time, step, inside: insideOf(time, Date.parse(info.from), Date.parse(info.to)) };
}

/** A series by application, by anything else, or of the whole. */
export function seriesOf(answer: Answer): Series {
	const n = answer.points ?? answer.total.points_in?.length ?? 0;
	const step = (answer.info.step ?? 60) * 1000;
	const start = Date.parse(answer.start ?? answer.info.from);
	const starts = answer.starts && [...answer.starts, answer.info.to].map((t) => Date.parse(t));
	const time = (i: number): number => starts?.[i] ?? start + i * step;
	const [from, to] = [Date.parse(answer.info.from), Date.parse(answer.info.to)];
	const isApp = answer.columns[0] === 'app';
	// Bands that stand on each other are a sum, and different hosts have none.
	const hosts = answer.measure === 'hosts';
	const own: Band[] = [];
	const rest: Row[] = restOf(answer) && !hosts ? [answer.rest.row] : [];
	for (const [i, row] of hosts ? [] : answer.rows.entries()) {
		const key = row.key[0];
		if (!key) continue;
		const slot = isApp ? slotOf(key) : i < MOST_BANDS ? (NEUTRAL[i % 2] ?? OTHER) : OTHER;
		if (slot === OTHER || key.rest) rest.push(row);
		else own.push(band(key.id, key.name, slot, [row], n));
	}
	if (isApp) own.sort((a, b) => place(a.slot) - place(b.slot));
	if (rest.length > 0) own.push(band('other', 'Other', OTHER, rest, n));
	const names = shorts(own.map((b) => b.name));
	own.forEach((b, i) => (b.short = names[i] ?? b.short));
	const total = band('total', 'Total', PLAIN, [answer.total], n);
	return {
		time,
		step,
		inside: insideOf(time, from, to),
		n,
		measure: answer.measure,
		dirs: (['in', 'out'] as const).filter((d) => answer.total[d] !== undefined),
		bands: own.length > 0 ? own : [{ ...total, name: hosts ? 'Different hosts' : 'All traffic' }],
		total,
		covered: answer.covered ?? blank(n),
		peak:
			answer.peak && answer.peak.value > 0
				? { at: Date.parse(answer.peak.at), dir: answer.peak.direction, value: answer.peak.value }
				: null
	};
}
/** An amount of a cut point is smaller, and that is no fall of the traffic. A rate is not: it is over the part inside. */
export const isCut = (s: Series, i: number): boolean =>
	!isRate(s.measure) && (i === 0 || i === s.n - 1) && s.inside(i) < s.step;
/** Where a moment stands among the points: 2.5 is half way through the third. */
export function placeOf({ time, step, n }: Series, at: number): number {
	let i = Math.max(0, Math.min(n - 1, Math.floor((at - time(0)) / step)));
	while (i > 0 && time(i) > at) i--;
	while (i < n - 1 && time(i + 1) <= at) i++;
	return i + (at - time(i)) / (time(i + 1) - time(i));
}
const place = (slot: number): number => (ORDER as readonly number[]).indexOf(slot);

export interface Ranked {
	id: string;
	name: string;
	detail?: string;
	slot?: number;
	/** null: no data. undefined: this direction was not asked for. */
	in: Value;
	out: Value;
	before?: { in: Value; out: Value };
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
		if (answer.before) known.before = { in: row.before_in, out: row.before_out };
		return [known];
	});
}

/** The color of a row: that of its application, or the neutral one. */
export const colorOf = (r: Ranked): string => fill(r.slot ?? PLAIN);

/**
 * What has no row in a ranking, as one row without a page: what the limit cut off, and for hosts also the traffic without an
 * enterprise host at its near end. null: there is nothing.
 */
export function restOf(answer: Answer): Ranked | null {
	const { count, row } = answer.rest;
	if (count === 0 && both(row) === 0) return null;
	const name = count > 0 ? `${number(count)} more` : 'Other';
	const rest: Ranked = { id: '', name, in: row.in, out: row.out };
	if (answer.before) rest.before = { in: row.before_in, out: row.before_out };
	return rest;
}
/** The same in words, for the foot of a ranking: "82 more, 8.27 Gbps". */
export function restWords(answer: Answer): string | undefined {
	const rest = restOf(answer);
	return rest ? `${rest.name}, ${figure(rest, answer.measure)}` : undefined;
}

export interface Grid {
	rows: Key[];
	cols: Key[];
	/** value[row][column]. null: not known. 0: nothing. undefined: none seen (known.ts). */
	value: (number | null | undefined)[][];
}

/**
 * The two columns of a cross as a table, the largest first. Applications keep the order of the stack, and hours that of the
 * day. For different hosts, ask about one direction: two have no sum. A cell that a silent router could have filled is null.
 */
export function grid(answer: Seen, rowAt = 0, colAt = 1): Grid {
	const rows = new Map<string, Key>();
	const cols = new Map<string, Key>();
	const cells = new Map<string, number | null>();
	const weight = new Map<string, number>();
	for (const row of answer.rows) {
		const r = row.key[rowAt];
		const c = row.key[colAt];
		if (!r || !c) continue;
		const v = whole(row, answer.measure);
		rows.set(idOf(r), r);
		cols.set(idOf(c), c);
		const at = idOf(r) + '\n' + idOf(c);
		cells.set(
			at,
			cells.has(at) ? (answer.measure === 'hosts' ? null : sum([cells.get(at), v])) : v
		);
		weight.set('r' + idOf(r), (weight.get('r' + idOf(r)) ?? 0) + (v ?? 0));
		weight.set('c' + idOf(c), (weight.get('c' + idOf(c)) ?? 0) + (v ?? 0));
	}
	const order = (side: 'r' | 'c', field: string | undefined) => (a: Key, b: Key) =>
		Number(a.rest ?? false) - Number(b.rest ?? false) ||
		(field === 'app' ? place(slotOf(a)) - place(slotOf(b)) : 0) ||
		(BY_NUMBER.has(field ?? '') ? Number(a.id) - Number(b.id) : 0) ||
		(weight.get(side + idOf(b)) ?? 0) - (weight.get(side + idOf(a)) ?? 0);
	const R = [...rows.values()].sort(order('r', answer.columns[rowAt]));
	const C = [...cols.values()].sort(order('c', answer.columns[colAt]));
	const without = absent(answer, [answer.columns[rowAt] ?? '', answer.columns[colAt] ?? '']);
	const value = (r: Key, c: Key): number | null | undefined => {
		const v = cells.get(idOf(r) + '\n' + idOf(c));
		return v === undefined ? without(r, c) : v;
	};
	return { rows: R, cols: C, value: R.map((r) => C.map((c) => value(r, c))) };
}
/** What a cut left over has no ID of its own, and nobody can narrow to it. */
export const REST = 'rest';
export const idOf = (key: Key): string => (key.rest ? REST : key.id);
