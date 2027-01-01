/** The two panels about gateways. They stand on several pages, so each of those takes these sections into its own text. */
import type { Help, Section } from '../texts.ts';

export const WAYS: readonly Section[] = [
	{
		title: 'Ways',
		line: 'By which gateway traffic with outside leaves and comes back.',
		shows: 'what left by the firewall of each data center or site, and what came back there.',
		read: 'out is what you sent, also on the page of an outside address. "Its own line" is a site with its own Internet line.',
		do: 'compare "Seen outside as" with the address that the other side sees of you.'
	},
	{
		title: 'Site by gateway',
		line: 'Which site goes by which gateway, and where the two directions differ.',
		shows: 'the share of each gateway in what a site sends and gets.',
		read: 'a mark means that answers come in by a gateway that the site sent almost nothing by. It is no fault. "Mostly" has no mark: one large download can do that.',
		do: 'when a firewall drops such traffic, open Path for the site and outside.'
	}
];

/** Where a page can be about many addresses, a long period waits for a click (isLong in explore/ways.ts). */
export const WAYS_OF_MANY: readonly Section[] = WAYS.map((s) =>
	s.title === 'Ways'
		? s
		: { ...s, line: `${s.line} If Ways has the button "Show the ways", press it first.` }
);

/** No page of its own. */
export default [] satisfies readonly Help[];
