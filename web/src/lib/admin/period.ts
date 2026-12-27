/** The period of Data quality for its routes. They take a length or exact times, and no word such as "yesterday". */
import type { TimeRange } from '../state/terms.ts';
import { fromInput, HOUR, toInput } from '../time.ts';

export interface PeriodQuery {
	last?: string;
	from?: string;
	to?: string;
}

/** The midnight before a time, in the zone of flo. */
const midnight = (at: number): number => fromInput(`${toInput(at).slice(0, 10)}T00:00`) ?? at;
const iso = (at: number): string => new Date(at).toISOString();

export function periodQuery(t: TimeRange, now: number): PeriodQuery {
	if (t.last) return { last: t.last };
	if (!t.preset) return { ...(t.from ? { from: t.from } : {}), ...(t.to ? { to: t.to } : {}) };
	const today = midnight(now);
	// A day has 23 to 25 hours, so an hour before midnight is always yesterday.
	const yesterday = midnight(today - HOUR);
	if (t.preset === 'today') return { from: iso(today) };
	if (t.preset === 'yesterday') return { from: iso(yesterday), to: iso(today) };
	return { from: iso(yesterday) };
}
