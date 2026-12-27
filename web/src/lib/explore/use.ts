/** How full a line was, from the points of one direction. Each way has the whole rate for itself (components.md). */
import type { Values } from '../charts/series.ts';
import { load } from '../charts/circuit.ts';
import { length } from '../time.ts';

/** The means that a percentile of a circuit is usually taken of. */
export const MEAN = 900;
/** The API gives 600 points at most. For a longer period it chooses the step, and the page says which one it is. */
export const stepFor = (ms: number | null): number =>
	ms !== null && ms <= 600 * MEAN * 1000 ? MEAN : 0;

export interface Use {
	/** null: no point has data. */
	p95: number | null;
	peak: number | null;
	/** Seconds in which the line was nearly full: the page would write 80% or more. null: the rate is not known. */
	over: number | null;
	/** Some points have no data. */
	gaps: boolean;
}

/** Points without data are left out: a gap is not an empty line. */
export function useOf(points: Values, step: number, rate: number | null): Use {
	const known = points.filter((v) => v !== null).sort((a, b) => a - b);
	const gaps = known.length < points.length;
	if (known.length === 0) return { p95: null, peak: null, over: null, gaps };
	return {
		// The nearest rank: a value that was there, and not one between two.
		p95: known[Math.ceil(known.length * 0.95) - 1] ?? null,
		peak: known.at(-1) ?? null,
		over: rate ? known.filter((v) => load(v / rate) !== 'fine').length * step : null,
		gaps
	};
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
