/** The words of the states of a page: what is wrong, and what to do next. */
import { ApiProblem, type Schema } from '../api/client.ts';
import { covered, percent } from '../format.ts';
import { clock, day, DAY, full, length, period } from '../time.ts';
import { chipText } from '../state/names.svelte.ts';
import type { Term } from '../state/terms.ts';
import { WHO } from '../state/session.svelte.ts';

export interface Trouble {
	refused: boolean;
	title: string;
	next: string;
}
export function troubleOf(error: Error): Trouble {
	if (!(error instanceof ApiProblem))
		return { refused: false, title: 'This part of the page failed.', next: 'Try again.' };
	const { status, title, next, role } = error.problem;
	if (status !== 403) return { refused: false, title, next };
	return {
		refused: true,
		title: role ? `Only ${WHO[role]} can see this.` : title,
		next: role ? 'An admin can give you this role, under Admin, Users.' : next
	};
}

/** "No traffic matches. Remove Site S14 or choose a longer period." */
export function nothing(terms: readonly Term[], info?: Schema['Info']): string {
	// What is missing is not nothing.
	if (info?.coverage.status === 'none') return 'Nothing is known of this period.';
	if (info?.coverage.status === 'incomplete')
		return 'No traffic in the part of the period that is known.';
	const last = terms.at(-1);
	if (!last) return 'No traffic in this period. Choose a longer one, or look at Data quality.';
	const { kind, value } = chipText(last);
	return `No traffic matches. Remove ${kind} ${value}, or choose a longer period.`;
}

/** Where traffic between two sites stands while no place is chosen (contract/query.md, "Near, far, in and out"). */
export const BETWEEN =
	'Traffic between two sites stands at the field site, or at its sender where both are of one kind.';

type Silence = Schema['Silence'];
const time = (at: number, long: boolean): string => (long ? `${day(at)}, ${clock(at)}` : clock(at));

/** "s14-wan-r01 at S14 was silent from 10:10 to 10:20." It can begin long before the period: then it has its day. */
function silence(s: Silence, span: { from: number; to: number }): string {
	const start = Date.parse(s.from);
	const from = time(start, span.to - span.from > DAY || day(start) !== day(span.to));
	const where = s.site.name ? ` at ${s.site.name}` : '';
	return s.to
		? `${s.router.name}${where} was silent from ${from} to ${time(Date.parse(s.to), day(start) !== day(Date.parse(s.to)))}.`
		: `${s.router.name}${where} has been silent since ${from}.`;
}

/** What is missing in an answer and what else flo says of it, a sentence each. A complete answer can have notes too. */
export function missing(info: Schema['Info'] | undefined): string[] {
	if (!info) return [];
	const c = info.coverage;
	const span = { from: Date.parse(info.from), to: Date.parse(info.to) };
	const out = c.silent.map((s) => silence(s, span));
	if (c.status === 'none') out.unshift('No router reported in this period.');
	if (c.lost > 0) out.push(`Lost on the way: ${percent(c.lost)} of the records.`);
	return [...out, ...c.notes];
}

/** The words beside a gap in a chart. */
export function gapWords(info: Schema['Info'] | undefined): string {
	const s = info?.coverage.silent[0];
	if (!info || !s) return info?.coverage.status === 'incomplete' ? 'No data' : '';
	const more = info.coverage.silent.length - 1;
	return `No data from ${s.router.name}${more > 0 ? ` and ${more} more` : ''}`;
}

/** "40 s old". A flo without any flow gives the year 1 and the age 0: that is no fresh data. */
export const hasFlows = (newest: string): boolean => Date.parse(newest) > 0;
export const ageOf = (info: Schema['Info'], seconds = info.age_seconds): string =>
	hasFlows(info.newest) ? `${length(seconds)} old` : 'No flow has come yet';
/** "2 min old", where a longer word would push others out of their row. */
export const briefAge = (info: Schema['Info'], seconds: number): string =>
	ageOf(info, seconds)
		.replace(/minutes?/, 'min')
		.replace(/hours?/, 'h');

/** Why a change is not sure, or nothing: both periods must be complete. */
export function unsure(
	now: Schema['Info'] | undefined,
	before: Schema['Info'] | undefined
): string | undefined {
	const parts = [
		['this period', now],
		['the period before', before]
	].flatMap(([name, info]) => {
		const c = (info as Schema['Info'] | undefined)?.coverage;
		if (c?.status === 'complete') return [];
		if (c?.status === 'none') return [`${name as string} has no data`];
		return [
			c?.share == null
				? `the coverage of ${name as string} is not known`
				: `${name as string} is ${covered(c).toLowerCase()}`
		];
	});
	return parts.length > 0 ? parts.join(', and ') + '.' : undefined;
}

/** From this share on, what is missing changes little. A network with many routers is seldom complete, and amber all day says nothing. */
const SLIGHT = 0.99;
/** Whether so little is missing that the words say it in quiet ink. A share of 1 with a gap: nobody knows how much is missing. */
export const slight = (...all: readonly (Schema['Info'] | undefined)[]): boolean =>
	all.every((info) => {
		const c = info?.coverage;
		if (c?.status !== 'incomplete') return c?.status === 'complete';
		return c.share != null && c.share >= SLIGHT && c.share < 1 && c.lost <= 1 - SLIGHT;
	});

/** The selection of a chart in words: "Site S14 Montana; Application Backup". */
export const selected = (terms: readonly Term[] | undefined): string =>
	(terms ?? [])
		.map((t) => {
			const { kind, value } = chipText(t);
			return `${kind} ${value}`;
		})
		.join('; ') || 'Everything';

/** What a picture must say to be read later: which traffic, when, and how complete. */
export const captionOf = (
	ask: Partial<Pick<Schema['Query'], 'selection' | 'direction'>> | undefined,
	info: Schema['Info'] | undefined
): string =>
	[
		...(ask ? [selected(ask.selection)] : []),
		...(ask?.direction === 'in' ? ['Inbound'] : ask?.direction === 'out' ? ['Outbound'] : []),
		...(info
			? [
					period(Date.parse(info.from), Date.parse(info.to), { years: true }),
					covered(info.coverage)
				]
			: [`Copied ${full(Date.now())}`])
	].join('  ·  ');
