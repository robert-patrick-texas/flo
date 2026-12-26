/** The words of the states of a page: what is wrong, and what to do next. */
import { ApiProblem, type Schema } from '../api/client.ts';
import { covered } from '../format.ts';
import { clock, day, DAY, period } from '../time.ts';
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
export function nothing(terms: readonly Term[]): string {
	const last = terms.at(-1);
	if (!last) return 'No traffic in this period. Choose a longer one, or look at Data quality.';
	const { kind, value } = chipText(last);
	return `No traffic matches. Remove ${kind} ${value}, or choose a longer period.`;
}

type Silence = Schema['Silence'];
const time = (at: number, long: boolean): string => (long ? `${day(at)}, ${clock(at)}` : clock(at));

/** "s14-wan-r01 at S14 was silent from 10:10 to 10:20." */
export function silence(s: Silence, long: boolean): string {
	const start = Date.parse(s.from);
	const from = time(start, long);
	const where = s.site.name ? ` at ${s.site.name}` : '';
	return s.to
		? `${s.router.name}${where} was silent from ${from} to ${time(Date.parse(s.to), day(start) !== day(Date.parse(s.to)))}.`
		: `${s.router.name}${where} has been silent since ${from}.`;
}

/** What is missing in an answer, a sentence each. Empty: nothing is known to be missing. */
export function missing(info: Schema['Info'] | undefined): string[] {
	if (!info || info.coverage.status === 'complete') return [];
	const c = info.coverage;
	const long = Date.parse(info.to) - Date.parse(info.from) > DAY;
	const out = c.silent.map((s) => silence(s, long));
	if (c.status === 'none') out.unshift('No router reported in this period.');
	if (c.lost > 0)
		out.push(
			`${c.lost < 0.001 ? 'Under 0.1%' : (c.lost * 100).toFixed(1) + '%'} of the records were lost on the way.`
		);
	return [...out, ...c.notes];
}

/** The words beside a gap in a chart. */
export function gapWords(info: Schema['Info'] | undefined): string {
	const s = info?.coverage.silent[0];
	if (!info || !s) return info?.coverage.status === 'incomplete' ? 'No data' : '';
	const more = info.coverage.silent.length - 1;
	return `No data from ${s.router.name}${more > 0 ? ` and ${more} more` : ''}`;
}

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
				: `${name as string} is ${covered(c.share)}`
		];
	});
	return parts.length > 0 ? parts.join(', and ') + '.' : undefined;
}

/** The selection of a chart in words: "Site S14 Montana; Application Backup". */
export const selected = (terms: readonly Term[] | undefined): string =>
	(terms ?? [])
		.map((t) => {
			const { kind, value } = chipText(t);
			return `${kind} ${value}`;
		})
		.join('; ') || 'Everything';

/** What a picture must say to be read later: which traffic, when, and how complete. */
export const captionOf = (question: Schema['Query'], info: Schema['Info']): string =>
	[
		selected(question.selection),
		period(Date.parse(info.from), Date.parse(info.to), { years: true }),
		info.coverage.status === 'none' ? 'No data' : covered(info.coverage.share)
	].join('  ·  ');
