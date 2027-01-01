/** The other period of a comparison: which one, how the address of the page says it, and its words. */
import type { Schema } from '../api/client.ts';
import { partOf, sameTime, USUAL, type Part, type TimeRange } from '../state/terms.ts';
import { DAY } from '../time.ts';

export type Compare = Schema['Compare'];
type With = Compare['with'];

export const WAYS: readonly { id: With; name: string }[] = [
	{ id: 'day-before', name: 'The same hours a day before' },
	{ id: 'week-before', name: 'The same hours a week before' },
	{ id: 'previous', name: 'The same length just before' },
	{ id: 'period', name: 'A time of your choice' }
];

const UNIT: Record<string, number> = { m: 60_000, h: 3_600_000, d: DAY };
/** How long a period is. Today can be shorter. */
export function lengthOf(t: TimeRange): number {
	const part = partOf(t);
	if (part) return part.to - part.from;
	if (t.last) return Number(t.last.slice(0, -1)) * (UNIT[t.last.slice(-1)] ?? 0);
	return t.preset === 'today-and-yesterday' ? 2 * DAY : DAY;
}

/**
 * What "What changed" compares: hours of a day with the same hours of another one, so that a night never stands against a
 * day. For today and yesterday that is today against yesterday: against two days more, it would hide what is new.
 */
export function usual(time: TimeRange): { time: TimeRange; with: Exclude<With, 'period'> } {
	const now: TimeRange = sameTime(time, USUAL) ? { preset: 'today' } : time;
	return { time: now, with: wayFor(now) };
}
/** Periods that lie over each other would count the same hours on both sides. */
export function wayFor(time: TimeRange): Exclude<With, 'period'> {
	const length = lengthOf(time);
	return length <= DAY ? 'day-before' : length <= 7 * DAY ? 'week-before' : 'previous';
}

/** After the times of the first period: "against the same hours the day before". */
export const AGAINST: Record<With, string> = {
	'day-before': 'against the same hours a day before',
	'week-before': 'against the same hours a week before',
	previous: 'against the same length just before',
	period: 'against another time'
};

/** The start of the other period stands in the address, in minutes: it is as long as the first one. */
export const writeStart = (at: number): string => String(Math.round(at / 60_000));
export function readStart(text: string | null): number | null {
	const minutes = /^\d{1,9}$/.test(text ?? '') ? Number(text) : NaN;
	return Number.isNaN(minutes) ? null : minutes * 60_000;
}

/**
 * What to ask. null: a time of one's own is chosen, but not which one yet, or how long the first period is is not known.
 */
export function compareOf(way: With, start: number | null, first: Part | null): Compare | null {
	if (way !== 'period') return { with: way };
	if (start === null || first === null) return null;
	const end = start + (first.to - first.from);
	return {
		with: 'period',
		period: { from: new Date(start).toISOString(), to: new Date(end).toISOString() }
	};
}

/** The other period of an answer. null: there is none, or no table keeps any of it, and then the API lets it end where it begins. */
export function otherOf(before: TimeRange | null | undefined): Part | null {
	const part = before ? partOf(before) : null;
	return part && part.from < part.to ? part : null;
}

/** Periods that lie over each other have the same hours on both sides, so less seems to have changed. */
export const overlap = (a: Part | null, b: Part | null): boolean =>
	a !== null && b !== null && a.from < b.to && b.from < a.to;

/** Amounts below this are left out of a ranking by percent, in bytes of the whole period (R-16). */
export const LEAST: readonly { id: string; name: string }[] = [
	{ id: '0', name: 'Nothing' },
	{ id: '1000000', name: 'Under 1 MB' },
	{ id: '100000000', name: 'Under 100 MB' },
	{ id: '1000000000', name: 'Under 1 GB' },
	{ id: '10000000000', name: 'Under 10 GB' }
];
