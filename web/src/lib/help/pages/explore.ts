/** Explore: what the traffic is, who has it, and what changed. views.ts has the charts at full size. */
import {
	ADDRESS,
	BUSIEST_HOSTS,
	BUSIEST_SITES,
	CHANGED,
	CONVERSATIONS,
	HOSTS_AT,
	HOSTS_BEYOND,
	MAP,
	NETWORKS,
	OTHER_END,
	SERVICES,
	TRAFFIC,
	WHO_TO_WHAT
} from '../shared.ts';
import type { Help } from '../texts.ts';
import { WAYS, WAYS_OF_MANY } from './ways.ts';

export default [
	{
		routes: ['/explore'],
		title: 'Explore',
		what: 'What uses the network now, and who.',
		sections: [
			{ title: 'Headline', line: 'The application with the most traffic, and its share.' },
			{ title: 'Started by', line: 'Who began the traffic: what you chose, or the other end.' },
			TRAFFIC,
			CHANGED,
			MAP,
			BUSIEST_SITES,
			WHO_TO_WHAT,
			OTHER_END,
			BUSIEST_HOSTS,
			{
				title: 'Hosts contacting the most hosts',
				line: 'Who began traffic with the most other hosts. A scan stands out here.'
			},
			NETWORKS,
			...WAYS_OF_MANY.map((s) => ({
				...s,
				first: 'Choose an address, a provider or an AS number on the Internet'
			}))
		],
		can: [
			'Click a name to see only that. Back takes one step back.',
			'Drag in the chart over time to choose a shorter time.',
			'Type an address, a site or `app:backup` in the search box. A minus before it leaves it out.',
			'Open the menu of a chart for its numbers, a file or a picture.'
		],
		words: ['Covered'],
		guide: 'explore'
	},
	{
		routes: ['/explore/talkers'],
		title: 'Top talkers',
		what: 'Who talks the most, in eight short lists.',
		sections: [
			{ title: 'Volume', line: 'The most traffic, in and out together.' },
			{ title: 'Received', line: 'The most traffic in.' },
			{ title: 'Sent', line: 'The most traffic out.' },
			{ title: 'Packets', line: 'The most packets. Many small ones can load a router.' },
			{
				title: 'Connections',
				line: 'The most pairs of addresses and ports. A long connection counts once.'
			},
			{
				title: 'Most clients',
				line: 'To whom the most hosts began a connection, such as a busy server.'
			},
			{ title: 'Most destinations', line: 'Who began a connection to the most hosts.' },
			{ title: 'Grew most', line: 'Who has more traffic than in the period before.' }
		],
		can: [
			'Choose hosts, sites or applications under Rows.',
			'With a host chosen, the lists still show others, to choose another one. Conversations shows whom it talked to.',
			'Click a row to see only that one. All shows up to 50 rows.',
			'Take the total from Overview. Two rows can hold the same traffic, so never add rows up.'
		],
		words: [],
		guide: 'explore'
	},
	{
		routes: ['/explore/conversations'],
		title: 'Conversations',
		what: 'Which two hosts talked, how much, and which routers saw it.',
		sections: [
			{
				...CONVERSATIONS,
				line: 'One row for both directions between two hosts and their ports.'
			}
		],
		can: [
			'Click the routers of a row to see what each of them saw.',
			'Sort by the largest, the longest or the newest.',
			'Type `>1GB` or `>1h` in the search box for the large or the long ones.',
			'Save all as CSV, and not only the rows on the page.'
		],
		words: ['Started'],
		guide: 'explore'
	},
	{
		routes: ['/explore/compare'],
		title: 'Compare',
		what: 'What changed between two periods.',
		sections: [
			{
				title: 'Two periods',
				line: 'Both totals, the change, and both periods on one time line.',
				shows: 'two periods over the same hours, with their totals and the change.',
				read: 'the area is this period, and the line is the other one. "Not sure" means that less than 99% of one of them is covered.',
				do: 'choose under Against what to compare with. Then look below for what changed most.'
			},
			{
				title: 'Changed most, by amount',
				line: 'What grew or fell by the most traffic.'
			},
			{
				title: 'Changed most, by percent',
				line: 'What grew or fell the most against its own size. Small ones are left out.'
			}
		],
		can: [
			'Compare with the day before, the week before, or a time of your own.',
			'Choose sites, hosts or anything else under By.'
		],
		words: ['Covered'],
		guide: 'explore'
	},
	{
		routes: ['/explore/address'],
		title: 'One address',
		what: 'What one address did in this time, or what two said to each other.',
		sections: [
			...WAYS.map((s) => ({ ...s, first: 'Open an address on the Internet' })),
			TRAFFIC,
			ADDRESS,
			OTHER_END,
			{ title: 'Who it talks to', line: 'The hosts at the other end, the busiest first.' },
			SERVICES,
			CONVERSATIONS
		],
		can: [
			'Type two addresses with `<->` between them to see only what they said to each other.',
			'Click a host to add it to the selection.'
		],
		words: ['Class', 'Scope'],
		guide: 'explore'
	},
	{
		routes: ['/explore/line'],
		title: 'This line',
		what: 'How full one circuit or interface was, and what filled it.',
		sections: [
			{
				title: 'Against its rate',
				line: 'Each application on the line. The upper line is what it can carry.'
			},
			{
				title: 'How full it was',
				line: 'The usual high load in each direction, and the highest 5 minutes.'
			},
			{ title: 'What it is', line: 'Its router, site, interface, speed and circuit.' },
			HOSTS_AT,
			HOSTS_BEYOND,
			{ title: 'Marking', line: 'Which priority the packets ask for, by their DSCP mark.' },
			CONVERSATIONS
		],
		can: [
			'Click an application to see it alone on the line.',
			'Ask an admin for the rate of the circuit when a line has no percentages.'
		],
		words: ['Rate', '95th percentile', 'DSCP'],
		guide: 'explore'
	}
] satisfies readonly Help[];
