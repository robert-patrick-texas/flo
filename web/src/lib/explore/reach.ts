/** What an answer of a panel knows less than the headline of the page, in words. */
import type { Schema } from '../api/client.ts';
import { missing } from '../frame/states.ts';
import { clock, day, HOUR } from '../time.ts';

type Info = Schema['Info'];
export interface Reach {
	/** "Only from Dec 16, 01:00 on", or nothing. */
	since: string;
	/** What is missing here, and that the headline does not say. */
	lines: string[];
}

/**
 * The flow records are kept for fewer days than the summaries, and another question can depend on other routers. Whole steps
 * of a summary move a start by less than an hour: that is the same period. Without a headline all of it is said.
 */
export function reachOf(info: Info | undefined, headline: Info | undefined): Reach {
	const said = new Set(missing(headline));
	const from = info && Date.parse(info.from);
	const later = from && headline && from - Date.parse(headline.from) >= HOUR;
	return {
		since: later ? `Only from ${day(from)}, ${clock(from)} on` : '',
		lines: missing(info).filter((line) => !said.has(line))
	};
}
