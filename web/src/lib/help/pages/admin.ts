/** Admin: Collection. The other parts of its menu are in admin-addresses.ts and admin-server.ts. */
import { EVENTS, PROPOSALS } from '../shared.ts';
import type { Help } from '../texts.ts';

export default [
	{
		routes: ['/admin'],
		title: 'Collector health',
		what: 'Whether flows arrive, and whether the server has room and power for them.',
		sections: [
			{
				title: 'Collector <flo01>',
				line: 'What the server takes in, what it lost, how full its disk is, and its load.'
			},
			{ title: 'Routers', line: 'How each router sends. Silent ones stand first.' }
		],
		can: [
			'Look first at the lines with ▲ below the title. They say what is wrong.',
			'Choose 6 hours to 30 days under Graphs.',
			'Look at "Space for": how many days of flows still fit on the disk.'
		],
		words: ['Low', 'Peak', 'Lost', 'Spool'],
		guide: 'admin'
	},
	{
		routes: ['/admin/routers'],
		title: 'Routers',
		what: 'Which routers flo takes flows from.',
		sections: [
			{
				title: 'Senders that wait',
				line: 'Something sends flows, and flo does not know it. flo drops them until you accept it.'
			},
			{
				title: 'Ignored senders',
				first: 'Click "Show ignored"',
				line: 'Those that you ignored. flo drops what they send. "Show again" takes one back.'
			},
			{ title: 'Routers', line: 'Each router with its state, its site and its interfaces.' }
		],
		can: [
			'Accept a sender that is yours, or ignore it.',
			'Click a router, and give each of its interfaces a role.',
			'Choose "Those with a fault" under Only to see what needs work.',
			'Choose routers, and ask them for their interfaces now.'
		],
		words: ['Names from', 'Dropped'],
		guide: 'admin'
	},
	{
		routes: ['/admin/routers/[id]'],
		title: 'One router',
		what: 'What one router sends, and what each of its interfaces is for.',
		sections: [
			{
				title: 'What it sends',
				line: 'The format, the timeouts, and the fields that flo needs and does not get.'
			},
			EVENTS,
			PROPOSALS,
			{ title: 'Interfaces', line: 'The role of each one. The role says what counts.' }
		],
		can: [
			'Choose interfaces, and give them a role together.',
			'Open Change in a row to say where its traffic is measured.',
			'Ask it for its interfaces now, after you changed something on the router.'
		],
		words: ['Role of an interface', 'Counted'],
		guide: 'admin'
	},
	{
		routes: ['/admin/interfaces'],
		title: 'Interfaces',
		what: 'What stands on the far side of each interface. By that, traffic counts once.',
		sections: [
			PROPOSALS,
			{
				title: 'Interfaces',
				line: 'All of them, with the role, the traffic of the past day, and how much counted. Where traffic only passes, 0% is right.'
			}
		],
		can: [
			'Choose "Not set" under Role to find those that still need a role.',
			'Choose several, and give them a role together.',
			'Press Check first. It says what changes, and saves nothing.',
			'Import many roles from a CSV file.'
		],
		words: ['Role of an interface', 'Counted'],
		guide: 'admin'
	},
	{
		routes: ['/admin/circuits'],
		title: 'Circuits',
		what: 'The lines of each site, and how much each one can carry.',
		sections: [
			{
				title: 'Circuits',
				line: 'Each line with its site, its interface, and its rate in and out.'
			}
		],
		can: [
			'Give each circuit its rate. Capacity says how full it is by that rate.',
			'Name its interface, or flo cannot measure it.',
			'Mark a backup, and a line to the Internet.',
			'Import many circuits from a CSV file.'
		],
		words: ['Rate'],
		guide: 'admin'
	},
	{
		routes: ['/admin/snmp'],
		title: 'SNMP credentials',
		what: 'How flo signs in to a router to ask for its interfaces.',
		sections: [
			{ title: 'Credentials', line: 'Each one with how it signs in, and how many routers use it.' }
		],
		can: [
			'Add one. Until then flo asks no router for anything.',
			'Make one the default. It holds for each router without one of its own.'
		],
		words: [],
		guide: 'admin'
	}
] satisfies readonly Help[];
