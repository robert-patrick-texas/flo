/** Moving in time: earlier, later, in and out. A window is the part of the whole period that the charts show. */
import { DAY, MINUTE } from '../time.ts';
import { exact, type Part, type TimeRange } from './terms.ts';

/** Less than this has too few points to draw. */
export const LEAST = 10 * MINUTE;

/** flo takes no longer period (maxLast in internal/model/query.go). */
export const MOST = 3660 * DAY;

export interface Windows {
	whole: Part;
	/** The end of the newest data. */
	newest: number;
}
export interface Moved {
	whole?: TimeRange;
	part: Part | null;
}

export const clamp = (v: number, lo: number, hi: number): number => Math.max(lo, Math.min(hi, v));

/** A part that is long enough to draw, inside these limits and as near to the chosen one as it can be. */
export function roomy(part: Part, all: Part): Part {
	const size = Math.min(all.to - all.from, Math.max(LEAST, part.to - part.from));
	const from = clamp((part.from + part.to - size) / 2, all.from, all.to - size);
	return { from, to: from + size };
}

const round = (at: number): number => Math.round(at / MINUTE) * MINUTE;

/** A window inside the whole period is a part of it. Any other one becomes the whole period. */
function fit(part: Part, w: Windows): Moved {
	const from = round(part.from);
	const to = round(part.to);
	if (from <= w.whole.from && to >= w.whole.to) {
		if (from === w.whole.from && to === w.whole.to) return { part: null };
		return { whole: exact({ from, to }), part: null };
	}
	if (from >= w.whole.from && to <= w.whole.to) return { part: { from, to } };
	return { whole: exact({ from, to }), part: null };
}

/** One window earlier or later, but never past the newest data, or before 1970. */
export function shift(now: Part, by: -1 | 1, w: Windows): Moved {
	const size = now.to - now.from;
	const to = clamp(now.to + by * size, size, Math.max(w.newest, now.to));
	return fit({ from: to - size, to }, w);
}

export const canIn = (now: Part): boolean => now.to - now.from > LEAST;

/** The middle half. What is already short stays as it is. */
export function zoomIn(now: Part, w: Windows): Moved {
	const size = Math.min(now.to - now.from, Math.max(LEAST, (now.to - now.from) / 2));
	const middle = (now.from + now.to) / 2;
	return fit({ from: middle - size / 2, to: middle + size / 2 }, w);
}

export const canOut = (now: Part): boolean => now.to - now.from < MOST;

/** Twice as much. From a part, never more than the whole period: the next step widens that. */
export function zoomOut(now: Part, w: Windows): Moved {
	const size = now.to - now.from;
	const isPart = now.from > w.whole.from || now.to < w.whole.to;
	let to = Math.min(now.to + size / 2, Math.max(w.newest, now.to));
	let from = to - Math.max(size, Math.min(2 * size, MOST));
	if (isPart) {
		from = Math.max(from, w.whole.from);
		to = Math.min(to, w.whole.to);
	}
	return fit({ from, to }, w);
}

export const canLater = (now: Part, w: Windows): boolean => now.to < w.newest - MINUTE;
