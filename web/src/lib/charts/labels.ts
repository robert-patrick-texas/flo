/** The places of the words on the time chart: names in their bands, the peak, and what is missing. No two of them touch. */
import { isRate, words } from '../format.ts';
import type { Part } from '../state/terms.ts';
import { roomy } from '../state/window.ts';
import { clock, DAY, day, length, period, ticks, when, type Tick } from '../time.ts';
import { isCut, placeOf, PLAIN, type Band, type Series } from './series.ts';
import { meet, place, valuesOf, yOf, type Box, type Run, type Side } from './stack.ts';

interface Frame {
	x: (i: number) => number;
	x0: number;
	x1: number;
	size: number;
}
/** The times below the chart. None stands at its very end. */
export function timesOf(series: Series, f: Frame): (Tick & { x: number })[] {
	const most = Math.max(2, Math.floor((f.x1 - f.x0) / (96 * f.size)));
	return ticks(series.time(0), series.time(Math.max(1, series.n - 1)), most)
		.map((t) => ({ ...t, x: f.x(placeOf(series, t.at)) }))
		.filter((t) => t.x < f.x1 - 18 * f.size);
}
/** About the width of a letter of Overpass, as a share of its size. */
const LETTER = 0.54;
const SMALLEST = 12;
/** The wide and the narrow ones, and capitals with figures. A name must stay in its band, so each is rather too wide. */
const LETTERS: readonly (readonly [RegExp, number])[] = [
	[/[MWmw@%\u{2e80}-\u{10ffff}]/u, 1],
	[/[A-Z\d_]/, 0.68],
	[/[ijlft.,:;'|! ()-]/, 0.38]
];
const widthOf = (word: string, px: number): number =>
	Array.from(word).reduce((sum, c) => sum + (LETTERS.find(([r]) => r.test(c))?.[1] ?? 0.6), 0) * px;
/** About the same for text that is not bold. */
export const textWidth = (word: string, px: number): number => widthOf(word, px) * 0.87;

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
	/** The words that a name gives way to. */
	keep: readonly Box[]
): Name[] {
	const wide = (f.x1 - f.x0) / Math.max(1, f.n - 1);
	return bands.flatMap((b, k) => {
		const edge = side.edges[k];
		if (!edge || b.slot === PLAIN) return [];
		for (const word of new Set([b.name, b.short]))
			for (let px = Math.round(f.most * f.size); px >= SMALLEST * f.size; px--) {
				const w = widthOf(word, px) + px;
				const spot = place(
					edge,
					Math.max(1, Math.ceil(w / 2 / wide)),
					(v) => yOf(side, v),
					side.runs
				);
				if (spot.room < px * 1.2) continue;
				const x = f.x(spot.i);
				const box = { x0: x - w / 2, x1: x + w / 2, y0: spot.y - px / 2, y1: spot.y + px / 2 };
				if (keep.some((k) => meet(k, box))) continue;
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

/** Half the dot of the peak, with its edge. */
const DOT = 5;

/** The highest point of the period, as the API gives it. Without its words when they would leave the chart. */
export function peakSpot(series: Series, all: readonly Side[], f: Frame): Peak | null {
	const p = series.peak;
	const side = p && all.find((s) => s.dir === p.dir);
	if (!p || !side) return null;
	// The point that holds this moment. The API may read finer steps than it sent.
	const i = Math.floor(placeOf(series, p.at));
	// The drawn height, so that the dot sits on the edge.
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
		x0: left ? x - wide : x - DOT,
		x1: left ? x + DOT : x + wide,
		y0: y - 18 * f.size,
		y1: y + 4 * f.size
	};
	return { x, y, text, left, box };
}

export interface Words {
	x: number;
	y: number;
	anchor: 'start' | 'end';
	box: Box;
}
/** Words on the outer edge of a side, where its name stands. */
function wordsAt(side: Side, text: string, f: Frame, anchor: Words['anchor'], x: number): Words {
	const wide = text.length * 12 * f.size * LETTER;
	const y = side.up ? side.top + 12 * f.size : side.bottom - 8 * f.size;
	const x0 = anchor === 'end' ? x - wide : x;
	return { x, y, anchor, box: { x0, x1: x0 + wide, y0: y - 12 * f.size, y1: y + 4 * f.size } };
}

/** The name of a direction: at the left, or at the right when the peak stands there. */
export function headSpot(side: Side, text: string, f: Frame, keep: Box | null): Words {
	const left = wordsAt(side, text, f, 'start', f.x0 + 8);
	return keep && meet(keep, left.box) ? wordsAt(side, text, f, 'end', f.x1 - 8) : left;
}
/** How much of a box the bands of a side cover, as a number of points. */
function covered(side: Side, box: Box, x: (i: number) => number): number {
	const top = side.edges.at(-1)?.hi ?? [];
	let n = 0;
	for (const [a, b] of side.runs)
		for (let i = a; i <= b; i++) {
			const y = yOf(side, top[i] ?? 0);
			if (x(i) > box.x0 && x(i) < box.x1 && (side.up ? y < box.y1 : y > box.y0)) n++;
		}
	return n;
}

/** The least room between two words on one line. */
const ROOM = 8;

/** Beside the longest gap that has room for the words. */
export function gapSpot(
	side: Side,
	text: string,
	f: Frame,
	keep: readonly Box[],
	head?: Box
): Words | null {
	if (text === '') return null;
	const long = ([a, b]: Run): number => b - a;
	for (const gap of side.gaps.toSorted((a, b) => long(b) - long(a))) {
		const spot = besideGap(gap, side, text, f, keep, head);
		if (spot) return spot;
	}
	return null;
}

/**
 * Beside one gap, on the side where the words cover the least of the bands. Near the name of the direction they stand just past
 * it. They never go past the words in keep.
 */
function besideGap(
	gap: Run,
	side: Side,
	text: string,
	f: Frame,
	keep: readonly Box[],
	head?: Box
): Words | null {
	const room = ROOM * f.size;
	const near = (k: Box, b: Box) => meet(k, { ...b, x0: b.x0 - room, x1: b.x1 + room });
	let best: (Words & { cost: number }) | null = null;
	for (const anchor of ['end', 'start'] as const) {
		const at = (x: number) => wordsAt(side, text, f, anchor, x);
		let spot = at(anchor === 'end' ? f.x(Math.max(0, gap[0] - 1)) - 6 : f.x(gap[1] + 1) + 6);
		if (head && near(head, spot.box)) spot = at(anchor === 'end' ? head.x0 - room : head.x1 + room);
		const { box } = spot;
		if (box.x0 < f.x0 || box.x1 > f.x1 || keep.some((k) => near(k, box))) continue;
		const cost = covered(side, box, f.x);
		if (!best || cost < best.cost) best = { ...spot, cost };
	}
	return best;
}

/** "Last point: 2 minutes of 5 minutes", for a chart of amounts. Both points in fewer words where there is no room for more. */
export function cutWords(s: Series, room = Infinity): string {
	const cut = [...new Set([0, s.n - 1])]
		.filter((i) => s.n > 0 && isCut(s, i))
		.map((i) => {
			const [has, all] = [s.inside(i), s.step].map((ms) => length(ms / 1000));
			return `${i === 0 ? 'First' : 'Last'} point: ${has} of ${all}`;
		});
	const all = cut.join('. ');
	return cut.length < 2 || textWidth(all, 11.5) <= room ? all : 'First and last point: not full';
}

/** The period from one point to another, with both: long enough to draw, and inside the chart. */
export function chosen(series: Series, a: number, b: number): Part {
	const { time, n } = series;
	return roomy(
		{ from: time(Math.min(a, b)), to: time(Math.max(a, b) + 1) },
		{ from: time(0), to: time(n) }
	);
}

/** What a screen reader says at a point, or about the period that is being chosen. */
export function saying(
	series: Series,
	all: readonly Side[],
	at: number | null,
	from: number | null
): string {
	if (at === null) return isRate(series.measure) ? 'Average of the period' : 'The whole period';
	if (from !== null && from !== at) {
		const part = chosen(series, from, at);
		return `${period(part.from, part.to, { zone: false })} chosen. Enter shows it.`;
	}
	const values = all.map((s) => {
		const v = valuesOf(series.total, s.dir)[at];
		return words(v, series.measure) + (s.dir === 'sum' ? '' : ` ${s.dir}`);
	});
	return `${when(series.time(at))}: ${values.join(', ')}`;
}
