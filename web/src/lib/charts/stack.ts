/** The geometry of the time chart: edges of the bands, one scale or two, gaps, and the places of the names. */
import { step } from '../format.ts';
import type { Band, Series, Values } from './series.ts';

export type Mode = 'both' | 'in' | 'out' | 'total';
export type Dir = 'in' | 'out' | 'sum';
export interface Edge {
	lo: number[];
	hi: number[];
}
export type Run = readonly [number, number];
export interface Box {
	x0: number;
	x1: number;
	y0: number;
	y1: number;
}
/** One half of a mirrored chart, or one whole chart. */
export interface Side {
	dir: Dir;
	up: boolean;
	top: number;
	bottom: number;
	/** The place of 0, and the height of one unit. */
	zero: number;
	per: number;
	max: number;
	/** The largest value on the same scale: both halves of a mirrored chart have one unit. */
	most: number;
	tick: number;
	edges: Edge[];
	runs: Run[];
	gaps: Run[];
}

/**
 * What a chart can draw. An answer about one direction may still be on the page when both are chosen, and different hosts in and
 * out are never added up.
 */
export const modeOf = (s: Pick<Series, 'dirs' | 'measure'>, mode: Mode): Mode =>
	s.dirs.length === 1 && s.dirs[0]
		? s.dirs[0]
		: mode === 'total' && s.measure === 'hosts'
			? 'both'
			: mode;

export function valuesOf(band: Pick<Band, 'in' | 'out'>, dir: Dir): Values {
	if (dir !== 'sum') return band[dir];
	return band.in.map((v, i) => {
		const w = band.out[i];
		return v === null || w == null ? null : v + w;
	});
}

/** Lower and upper edge of each band, in the order given. A gap has no edge of its own: it is not drawn. */
export function edges(all: readonly Values[], n: number): Edge[] {
	let base = new Array<number>(n).fill(0);
	return all.map((values) => {
		const lo = base;
		const hi = lo.map((b, i) => b + (values[i] ?? 0));
		base = hi;
		return { lo, hi };
	});
}

/** Runs of points that have data in every band. */
export function runs(all: readonly Values[], n: number): Run[] {
	return stretches(n, (i) => all.every((v) => v[i] != null));
}

/** The stretches of points for which something holds. */
export function stretches(n: number, holds: (i: number) => boolean): Run[] {
	const out: Run[] = [];
	let from = -1;
	for (let i = 0; i <= n; i++) {
		const has = i < n && holds(i);
		if (has && from < 0) from = i;
		if (!has && from >= 0) {
			out.push([from, i - 1]);
			from = -1;
		}
	}
	return out;
}

/** The space between two charts, one above the other. */
const BETWEEN = 30;
/** A direction with almost nothing keeps this share of the height, so that it is seen. */
const LEAST = 0.1;

function side(
	bands: readonly Band[],
	dir: Dir,
	n: number
): Omit<Side, 'up' | 'top' | 'bottom' | 'zero' | 'per' | 'tick' | 'most'> {
	const all = bands.map((b) => valuesOf(b, dir));
	const e = edges(all, n);
	const r = runs(all, n);
	const last = e.at(-1)?.hi ?? [];
	let max = 0;
	for (const [a, b] of r) for (let i = a; i <= b; i++) max = Math.max(max, last[i] ?? 0);
	return { dir, max, edges: e, runs: r, gaps: stretches(n, (i) => all.some((v) => v[i] == null)) };
}

/** `lines` is about how many lines of a grid fit into the whole height. */
export function sides(
	bands: readonly Band[],
	n: number,
	mode: Mode,
	split: boolean,
	top: number,
	bottom: number,
	lines: number
): Side[] {
	const height = bottom - top;
	if (mode === 'both' && !split) {
		const up = side(bands, 'in', n);
		const down = side(bands, 'out', n);
		const all = up.max + down.max || 1;
		const a = Math.max(up.max * 1.05, all * LEAST);
		const b = Math.max(down.max * 1.05, all * LEAST);
		const per = height / (a + b);
		const zero = top + a * per;
		const tick = step(a + b, lines);
		const most = Math.max(up.max, down.max);
		return [
			{ ...up, up: true, top, bottom: zero, zero, per, tick, most },
			{ ...down, up: false, top: zero, bottom, zero, per, tick, most }
		];
	}
	const dirs: Dir[] = mode === 'both' ? ['in', 'out'] : [mode === 'total' ? 'sum' : mode];
	const each = (height - BETWEEN * (dirs.length - 1)) / dirs.length;
	return dirs.map((dir, k) => {
		const s = side(bands, dir, n);
		const from = top + k * (each + BETWEEN);
		const room = s.max * 1.05 || 1;
		// Outbound alone still hangs from its line. In two charts both stand, so that both read alike.
		const up = dirs.length > 1 || dir !== 'out';
		return {
			...s,
			up,
			top: from,
			bottom: from + each,
			zero: up ? from + each : from,
			per: each / room,
			most: s.max,
			tick: step(room, lines / dirs.length)
		};
	});
}

export const yOf = (s: Side, v: number): number => s.zero + (s.up ? -1 : 1) * v * s.per;

/** The lines of the grid of one side, without the line of 0. */
export function lines(s: Side): number[] {
	const most = Math.floor((s.bottom - s.top) / s.per / s.tick);
	return Array.from({ length: most }, (_, i) => (i + 1) * s.tick);
}

export function area(
	e: Edge,
	parts: readonly Run[],
	x: (i: number) => number,
	y: (v: number) => number
): string {
	const p = (i: number, v: number): string => `${x(i).toFixed(1)},${y(v).toFixed(1)}`;
	return parts
		.map(([a, b]) => {
			const top: string[] = [];
			const low: string[] = [];
			for (let i = a; i <= b; i++) {
				top.push(p(i, e.hi[i] ?? 0));
				low.push(p(i, e.lo[i] ?? 0));
			}
			// One point alone would have no width. The only one there is lasts for the whole period.
			if (a === b) {
				const end = (e.hi.length === 1 ? x(1) : x(a) + 1.5).toFixed(1);
				top.push(`${end},${y(e.hi[a] ?? 0).toFixed(1)}`);
				low.push(`${end},${y(e.lo[a] ?? 0).toFixed(1)}`);
			}
			return 'M' + top.join('L') + 'L' + low.reverse().join('L') + 'Z';
		})
		.join('');
}

export interface Spot {
	i: number;
	y: number;
	room: number;
}
/** The best place for a word inside a band: where a box of its width has the most room above and below. */
export function place(
	e: Edge,
	half: number,
	y: (v: number) => number,
	parts: readonly Run[]
): Spot {
	let best: Spot = { i: -1, y: 0, room: 0 };
	// Not every place is tried, but at each one the whole word is: a band can be thin at one point alone.
	const by = Math.max(1, Math.floor(half / 4));
	for (const [a, b] of parts)
		for (let i = a + half; i <= b - half; i += by) {
			let low = Infinity;
			let high = -Infinity;
			for (let k = i - half; k <= i + half && low - high > best.room; k++) {
				const p = y(e.lo[k] ?? 0);
				const q = y(e.hi[k] ?? 0);
				low = Math.min(low, Math.max(p, q));
				high = Math.max(high, Math.min(p, q));
			}
			if (low - high > best.room) best = { i, y: (low + high) / 2, room: low - high };
		}
	return best;
}

export const meet = (a: Box, b: Box): boolean =>
	a.x0 < b.x1 && a.x1 > b.x0 && a.y0 < b.y1 && a.y1 > b.y0;
