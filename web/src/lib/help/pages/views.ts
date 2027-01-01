/** The views of Explore at full size: the same traffic, each time in another form. */
import { BUSIEST_SITES, HOURS, MAP, NETWORKS, OTHER_END, TRAFFIC, WHO_TO_WHAT } from '../shared.ts';
import type { Help } from '../texts.ts';

const KEEPS = 'Click a name to see only that. It stays chosen in every other view.';

export default [
	{
		routes: ['/explore/time'],
		title: 'Over time',
		what: 'When the traffic came, by application or by anything else.',
		sections: [TRAFFIC],
		can: [
			'Choose under By what the colors stand for.',
			'Drag across the chart to choose a shorter time.',
			KEEPS
		],
		words: ['Covered'],
		guide: 'explore'
	},
	{
		routes: ['/explore/map'],
		title: 'Map',
		what: 'Where the traffic is, and by which data center it goes.',
		sections: [
			{
				...MAP,
				line: `${MAP.line} A line leads to the data center on the way.`
			},
			BUSIEST_SITES
		],
		can: [
			'Use + and − to zoom.',
			KEEPS,
			'Ask an admin to give a site its place when it is not on the map.'
		],
		words: [],
		guide: 'explore'
	},
	{
		routes: ['/explore/sankey'],
		title: 'Sankey',
		what: 'Who talks to what, from one end to the other.',
		sections: [
			WHO_TO_WHAT,
			{
				title: 'The data center on the way',
				first: 'Choose "Data center on the way" under Middle',
				line: 'Which data center the traffic of each site goes through.',
				shows: 'the traffic of each site, and the data center that saw it pass.',
				read: 'a wider band is more traffic. What crosses two data centers is in both.',
				do: 'compare sites, and never add the bands up.'
			}
		],
		can: ['Choose what stands at the near end, in the middle and at the other end.', KEEPS],
		words: [],
		guide: 'explore'
	},
	{
		routes: ['/explore/heatmap'],
		title: 'Heatmap',
		what: 'Any two things against each other, and the busy hours of the week.',
		sections: [
			NETWORKS,
			{
				title: '<Site> by <hour of the day>',
				first: 'Click "Sites by hour of the day", or choose other rows',
				line: 'When each site is busy, or what you chose as rows and columns. The key below has the colors from low to high.'
			},
			HOURS
		],
		can: [
			'Choose the rows, and then the columns.',
			'Color each row by itself to see the pattern of small rows too.'
		],
		words: [],
		guide: 'explore'
	},
	{
		routes: ['/explore/shares'],
		title: 'Shares',
		what: 'How the traffic divides, with one square for each percent.',
		sections: [
			OTHER_END,
			{
				title: '<Each other field>',
				line: 'Its three largest values, and all others together.'
			}
		],
		can: [KEEPS, 'Click the last name, such as "6 more", to see them all as a ranking.'],
		words: [],
		guide: 'explore'
	},
	{
		routes: ['/explore/rankings'],
		title: 'Rankings',
		what: 'The largest of anything: sites, hosts, applications, circuits and more.',
		sections: [
			{
				title: '<Site>: <in and out together>',
				line: 'What you chose to rank, the largest first. The small line is its traffic over time.'
			}
		],
		can: [
			'Choose what to rank, and by what.',
			'Rank hosts by "Sent to the most hosts" to find a scan.',
			'Use + for up to 500 rows.'
		],
		words: [],
		guide: 'explore'
	},
	{
		routes: ['/explore/records'],
		title: 'Flow records',
		what: 'The records behind a chart, as the routers sent them.',
		sections: [
			{
				title: 'Flow records',
				line: 'One row for each record, in one direction, with the router that sent it.'
			}
		],
		can: [
			'Choose under Which: those that count, those outside the firewall, or every record.',
			'Click the start time of a record to see all of its fields.',
			'Compare the records of one transfer. Each router sends its own, and only one counts.'
		],
		words: ['Counts'],
		guide: 'explore'
	}
] satisfies readonly Help[];
