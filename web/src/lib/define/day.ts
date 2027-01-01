/** Shares of the past day, for the figures beside a list of definitions. */
import type { Answer, Question } from '../ask/ask.ts';
import { ranked, restOf, type Ranked } from '../charts/series.ts';
import { percent, whole } from '../format.ts';

/** Why a figure in a list says "no data" (docs/design/data-model.md, "Range numbers"). */
export const UNKNOWN =
	'"no data": a range of it is less than a day old, or the flow database does not answer.';

export const shareWords = (share: number | null): string =>
	share === null ? 'no data' : percent(share);

/** All traffic of the past day. The selection that a person brings from another page is not a part of it. */
export const pastDay = (field: string, limit = 500): Question => ({
	kind: 'ranking',
	view: 'counted',
	measure: 'bytes',
	group_by: [field],
	limit,
	selection: [],
	direction: 'both',
	time: { last: '24h' }
});

/** The share of one row, 0 to 1. null: it is not known. A row that is not there is 0 only when no row was cut off. */
export function shareOf(answer: Answer | undefined, id: string): number | null {
	if (!answer || answer.info.coverage.status === 'none') return null;
	const total = whole(answer.total);
	if (total === null || total === 0) return null;
	const row = ranked(answer).find((r) => r.id === id);
	if (!row) return restOf(answer) === null ? 0 : null;
	const value = whole(row);
	return value === null ? null : value / total;
}

interface Owner {
	id: number;
	name: string;
	enabled: boolean;
	bytes_day: number | null;
	parent_id?: number | null;
}
/**
 * Who had traffic, and has no row of its own: a conversation stands at one of its two ends, such as yours and not the partner's. The traffic of one
 * with others below it can be all theirs, so nobody knows that of it. Nor of any while rows are cut off.
 */
export function elsewhere(answer: Answer, all: readonly Owner[]): string[] {
	if (answer.info.coverage.status === 'none' || restOf(answer) !== null) return [];
	const there = new Set(ranked(answer).map((r) => r.id));
	return all
		.filter((o) => o.enabled && o.bytes_day && !there.has(String(o.id)))
		.filter((o) => !all.some((below) => below.parent_id === o.id && below.bytes_day !== 0))
		.map((o) => o.name);
}

/** The largest rows, and one that must be there whatever its size. */
export function shownWith(answer: Answer, id: string, most = 12): Ranked[] {
	const all = ranked(answer);
	const head = all.slice(0, most);
	const own = all.find((r) => r.id === id);
	return own && !head.includes(own) ? [...head, own] : head;
}
