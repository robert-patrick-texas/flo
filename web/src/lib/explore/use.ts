/** How full a line was, from the points of one direction. Each way has the whole rate for itself (components.md). */
import type { Series } from '../charts/series.ts';
import { load } from '../charts/circuit.ts';
import { length, points } from '../time.ts';

/** Milliseconds: the means that a percentile of a circuit is taken of (contract/openapi/capacity.yaml). */
export const MEAN = 900_000;

export interface Use {
	/** Of the means of 15 minutes, or of the points where those are longer. null: no point has data. */
	p95: number | null;
	/** The highest point. */
	peak: number | null;
	/** Seconds in which the line was nearly full: the page would write 80% or more. null: the rate is not known. */
	over: number | null;
	/** Some points have no data. */
	gaps: boolean;
}

/** "15-minute" */
export const meanWords = (ms: number): string => points(ms / 1000).replace(' points', '');

/** Points without data are left out: a gap is not an empty line. Each one weighs as much as is inside the period. */
export function useOf(s: Series, dir: 'in' | 'out', rate: number | null): Use {
	const known = s.total[dir].flatMap((v, i) => (v === null ? [] : [{ v, i, long: s.inside(i) }]));
	const gaps = known.length < s.n;
	if (known.length === 0) return { p95: null, peak: null, over: null, gaps };
	const means = new Map<number, { sum: number; long: number }>();
	for (const { v, i, long } of known) {
		const at = Math.floor(s.time(i) / MEAN);
		const m = means.get(at) ?? { sum: 0, long: 0 };
		means.set(at, { sum: m.sum + v * long, long: m.long + long });
	}
	const full = known.filter(({ v }) => rate && load(v / rate) !== 'fine');
	return {
		p95: p95Of([...means.values()].map((m) => ({ v: m.sum / m.long, long: m.long }))),
		peak: Math.max(...known.map((k) => k.v)),
		over: rate ? full.reduce((a, k) => a + k.long, 0) / 1000 : null,
		gaps
	};
}

/** The nearest rank: a value that was there, and not one between two. The line was above it for a twentieth of the time. */
function p95Of(means: { v: number; long: number }[]): number | null {
	let above = means.reduce((a, m) => a + m.long, 0) * 0.05;
	for (const m of means.sort((a, b) => b.v - a.v)) {
		above -= m.long;
		if (above < 0) return m.v;
	}
	return null;
}

/** "80% or more for 3 hours inbound". Where a point is not known, nobody can say "never". */
export function overWords(up: Use, down: Use): string {
	const ways = [
		['inbound', up.over],
		['outbound', down.over]
	] as const;
	if (ways.every(([, s]) => s === null)) return '';
	const known = up.gaps || down.gaps ? ', in what is known' : '';
	const some = ways.flatMap(([name, s]) => (s ? [`${length(s)} ${name}`] : []));
	return some.length > 0
		? `80% or more for ${some.join(', and ')}${known}`
		: known
			? `Under 80%${known}`
			: 'Never 80% or more';
}
