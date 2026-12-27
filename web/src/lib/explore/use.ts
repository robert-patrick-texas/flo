/** How full a line was, from the points of one direction. Each way has the whole rate for itself (components.md). */
import type { Values } from '../charts/series.ts';
import { NEARLY } from '../charts/circuit.ts';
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
	/** Seconds above 80% of the rate. null: the rate is not known. */
	over: number | null;
}

/** Points without data are left out: a gap is not an empty line. */
export function useOf(points: Values, step: number, rate: number | null): Use {
	const known = points.filter((v) => v !== null).sort((a, b) => a - b);
	if (known.length === 0) return { p95: null, peak: null, over: null };
	return {
		// The nearest rank: a value that was there, and not one between two.
		p95: known[Math.ceil(known.length * 0.95) - 1] ?? null,
		peak: known.at(-1) ?? null,
		over: rate ? known.filter((v) => v > rate * NEARLY).length * step : null
	};
}

/** "Over 80% for 3 hours, inbound" */
export function overWords(up: Use, down: Use): string {
	const ways = [
		['inbound', up.over],
		['outbound', down.over]
	] as const;
	if (ways.every(([, s]) => s === null)) return '';
	const some = ways.flatMap(([name, s]) => (s ? [`${length(s)} ${name}`] : []));
	return some.length > 0 ? `Over 80% for ${some.join(', and ')}` : 'Never over 80%';
}
