/** The places of the words on the time chart: names in their bands, the peak, and what is missing. No two of them touch. */
import { words } from '../format.ts';
import { clock, DAY, day, period, when } from '../time.ts';
import { PLAIN, type Band, type Series } from './series.ts';
import { meet, place, valuesOf, yOf, type Box, type Side } from './stack.ts';

interface Frame {
	x: (i: number) => number;
	x0: number;
	x1: number;
	size: number;
}
/** About the width of a letter of Overpass, as a share of its size. */
const LETTER = 0.54;
const SMALLEST = 12;

export interface Name {
	key: string;
	word: string;
	slot: number;
	x: number;
	y: number;
	px: number;
}

/** The largest size at which a name stays inside its band with room to spare: the full name first, then the short one. */
export function namesOf(
	bands: readonly Band[],
	side: Side,
	f: Frame & { n: number; most: number },
	keep: Box | null
): Name[] {
	const wide = (f.x1 - f.x0) / Math.max(1, f.n - 1);
	return bands.flatMap((b, k) => {
		const edge = side.edges[k];
		if (!edge || b.slot === PLAIN) return [];
		for (const word of new Set([b.name, b.short]))
			for (let px = Math.round(f.most * f.size); px >= SMALLEST * f.size; px--) {
				const w = word.length * px * LETTER + px;
				const spot = place(
					edge,
					Math.max(1, Math.ceil(w / 2 / wide)),
					(v) => yOf(side, v),
					side.runs
				);
				if (spot.room < px * 1.2) continue;
				const x = f.x(spot.i);
				const box = { x0: x - w / 2, x1: x + w / 2, y0: spot.y - px / 2, y1: spot.y + px / 2 };
				if (keep && meet(keep, box)) continue;
				return [{ key: b.key, word, slot: b.slot, x, y: spot.y, px }];
			}
		return [];
	});
}

export interface Peak {
	x: number;
	y: number;
	text: string;
	/** The words stand at the left of the dot. */
	left: boolean;
	box: Box;
}

/** The highest point of the period, as the API gives it. Without its words when they would leave the chart. */
export function peakSpot(series: Series, all: readonly Side[], f: Frame): Peak | null {
	const p = series.peak;
	const side = p && all.find((s) => s.dir === p.dir);
	if (!p || !side) return null;
	const i = Math.round((p.at - series.start) / series.step);
	// The drawn height, so that the dot sits on the edge also where the API read finer steps than it sent.
	const drawn = side.edges.at(-1)?.hi[i];
	if (
		i < 0 ||
		i >= series.n ||
		drawn === undefined ||
		!side.runs.some(([a, b]) => i >= a && i <= b)
	)
		return null;
	const long = series.n * series.step > 2 * DAY;
	const text = `${words(p.value, series.measure)} at ${long ? day(p.at) + ', ' : ''}${clock(p.at)}`;
	const wide = text.length * 12 * f.size * LETTER + 12;
	const x = f.x(i);
	const y = yOf(side, drawn);
	const left = x + wide > f.x1;
	const box = {
		x0: left ? x - wide : x,
		x1: left ? x : x + wide,
		y0: y - 18 * f.size,
		y1: y + 4 * f.size
	};
	return { x, y, text, left, box };
}

/** Beside the first gap, where there is room for the words. */
export function gapSpot(
	side: Side,
	text: string,
	f: Frame,
	keep: Box | null
): { x: number; y: number; anchor: 'start' | 'end' } | null {
	const gap = side.gaps[0];
	if (!gap || text === '') return null;
	const wide = text.length * 12 * f.size * LETTER;
	const y = side.up ? side.top + 12 * f.size : side.bottom - 8 * f.size;
	const head = f.x0 + 90 * f.size;
	for (const anchor of ['end', 'start'] as const) {
		const x = anchor === 'end' ? f.x(Math.max(0, gap[0] - 1)) - 6 : f.x(gap[1] + 1) + 6;
		const box = {
			x0: anchor === 'end' ? x - wide : x,
			x1: anchor === 'end' ? x : x + wide,
			y0: y - 12 * f.size,
			y1: y + 4 * f.size
		};
		if (box.x0 >= head && box.x1 <= f.x1 && !(keep && meet(keep, box))) return { x, y, anchor };
	}
	return null;
}

/** What a screen reader says at a point, or about the period that is being chosen. */
export function saying(
	series: Series,
	all: readonly Side[],
	at: number | null,
	from: number | null
): string {
	if (at === null) return 'Average of the period';
	const time = (i: number): number => series.start + i * series.step;
	if (from !== null && from !== at)
		return `${period(time(Math.min(from, at)), time(Math.max(from, at)), false)} chosen. Enter shows it.`;
	const values = all.map((s) => {
		const v = valuesOf(series.total, s.dir)[at];
		return words(v, series.measure) + (s.dir === 'sum' ? '' : ` ${s.dir}`);
	});
	return `${when(time(at))}: ${values.join(', ')}`;
}
