/** Data quality, and one router. */
import { CONVERSATIONS, EVENTS, HOSTS_AT, HOSTS_BEYOND, TRAFFIC } from '../shared.ts';
import type { Help } from '../texts.ts';

export default [
	{
		routes: ['/quality'],
		title: 'Data quality',
		what: 'Whether you can trust the numbers, and what is missing.',
		sections: [
			{
				title: 'Headline',
				line: 'How much flo has of this period, and how many routers need help.'
			},
			{
				title: 'Figures',
				line: 'How new the data is, and how much of it has no range, application or organization.'
			},
			{
				title: 'Coverage',
				line: 'For each site, when flo had its flows and when not.',
				shows: 'one line for each site: what came in above, and what went out below.',
				read: 'green is complete. Amber is a part: the lower the bar, the more is missing. Red means that nothing came. Gray lines: nobody knows. None of them is zero traffic.',
				do: 'point at a gap for its time, then look at the router of that site.'
			},
			{
				title: 'Routers that need attention',
				line: 'What is wrong with each router, since when, and what to do. Was silent: it sends again.'
			},
			{
				title: 'Interfaces with no role',
				line: 'What arrives there is in no total. The busiest one stands first.'
			},
			{
				title: 'Records lost on the way',
				line: 'Records that a router sent, and that never came to flo.'
			},
			{
				title: 'Unknown traffic',
				line: 'Addresses that no range explains, or that came in at another place. Those below "No fault" need nothing, unless a DMZ or a VPN lies behind that firewall.'
			},
			{
				title: 'In against out',
				line: 'What entered your network, against what left it.',
				shows: 'all bytes that entered at a router, beside all that left at one.',
				read: 'both should be nearly the same. A large gap means that something counts twice, or not at all. The gap of one router is no fault.',
				do: 'look at the roles of the interfaces when the gap is large.'
			},
			{
				title: 'Counted once',
				line: 'Where a conversation of the last hour counted twice or nowhere, and what mends it.',
				shows:
					'interfaces where flo found a mistake in its sample: one of 64 conversations of the last whole hour.',
				read: 'twice makes a total too large, and nowhere too small. Whether a conversation counted twice shows only when it began and ended in the hour.',
				do: 'do what the row says. An admin can confirm it here. flo changes nothing by itself.'
			},
			{
				title: 'Four times of a flow',
				line: 'Why the newest minute is not here yet.',
				shows: 'what happens to a flow, from the packet to this page.',
				read: 'a router keeps a long flow for about a minute before it sends it. So no page is newer than that.',
				do: 'wait a minute, or look at the clock of the router when more is missing.'
			},
			{ title: 'Imports', line: 'Whether each source of addresses and names was read in time.' }
		],
		can: [
			'Open this page before you believe a number.',
			'Choose another period at the top right.',
			{
				role: 'admin',
				line: 'Give each interface a role. One without a role is the usual cause of a small total.'
			}
		],
		words: ['Covered', 'Spool'],
		guide: 'quality'
	},
	{
		routes: ['/routers/[id]'],
		title: 'Router',
		what: 'What one router carries, and whether its flows arrive.',
		sections: [
			{
				title: 'State',
				line: 'Whether it sends, how much, what was lost, and whether its clock is right.'
			},
			TRAFFIC,
			{
				title: 'Its interfaces',
				line: 'The role of each one, what came in, and how much of that counted.'
			},
			{
				title: 'What it sends to flo',
				line: 'The format, the timeouts, and fields that are missing.'
			},
			HOSTS_AT,
			HOSTS_BEYOND,
			EVENTS,
			CONVERSATIONS
		],
		can: [
			'Look for lost records: the router sent them, and they never came.',
			'Never add up two routers: both can see the same traffic.',
			{ role: 'admin', line: 'Open Change to set its interfaces.' }
		],
		words: ['Counted'],
		guide: 'quality'
	}
] satisfies readonly Help[];
