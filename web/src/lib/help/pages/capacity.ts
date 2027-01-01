/** Capacity: how full each circuit is. */
import { HOSTS_AT, HOSTS_BEYOND } from '../shared.ts';
import type { Help } from '../texts.ts';

const CIRCUIT = 'Click a circuit';

export default [
	{
		routes: ['/insight/capacity'],
		title: 'Capacity',
		what: 'How full each circuit is, and when it will be too small.',
		sections: [
			{ title: 'Headline', line: 'Which circuits are nearly full.' },
			{
				title: 'Figures',
				line: 'How many are nearly full, which one fills next, and which are not known.'
			},
			{
				title: 'Circuits against their rate',
				line: 'Each circuit, in and out, the fullest first.',
				shows: 'how full each circuit is, in and out. The end of a bar is the rate.',
				read: 'the bar is the usual high load. The mark is the highest 5 minutes. ● is 80% or more, and ▲ 95% or more.',
				do: 'click a circuit with a sign, and see what fills it.'
			},
			{
				title: '<A circuit> over time',
				first: CIRCUIT,
				line: 'The circuit that you chose, against its rate.'
			},
			{
				title: 'When it will be full',
				first: CIRCUIT,
				line: 'How the circuit grows, and the day it reaches its rate.',
				shows: 'the busy hour of each workday, and a line through them.',
				read: 'where the line meets the rate, the circuit is full. The dashed line ahead is a forecast.',
				do: 'read what the forecast assumes, below the chart. Order a larger circuit in time.'
			},
			{
				title: 'Applications on it',
				first: CIRCUIT,
				line: 'What fills the circuit, the largest first.'
			},
			{ ...HOSTS_AT, first: CIRCUIT },
			{ ...HOSTS_BEYOND, first: CIRCUIT },
			{
				title: 'Circuits of the same site',
				first: CIRCUIT,
				line: 'The other circuits there, main and backup.'
			},
			{
				title: 'Main and backup',
				line: 'How full the circuits of each site are, and how much of its traffic the backup carries.'
			},
			{
				title: 'Is this usual?',
				line: 'Each hour beside the same hour of the last 4 weeks.',
				shows: 'the traffic of each hour, and what was usual at that hour of the week.',
				read: 'the band goes from the lowest to the highest of the last 4 weeks. Outside it is unusual.',
				do: 'point at an hour outside the band, and look at that time in Explore.'
			}
		],
		can: [
			'Click the chosen circuit again to go back.',
			'Click the head of a column to sort by it.',
			'Choose a site above to see only its circuits.'
		],
		words: ['95th percentile', 'Busy hour', 'Rate'],
		guide: 'insight'
	}
] satisfies readonly Help[];
