/** The pages under Insight but Capacity. */
import {
	BUSIEST_HOSTS,
	CONVERSATIONS,
	HOSTS_AT,
	HOSTS_BEYOND,
	HOURS,
	SERVICES,
	TRAFFIC
} from '../shared.ts';
import type { Help, Section } from '../texts.ts';
import { HOST_PAIRS } from './host-pairs.ts';
import { WAYS_OF_MANY } from './ways.ts';

const ENDS = 'Click a pair in the list, or choose both ends at the top';
const PAIR = 'Click a cell or a pair';
/** A read-only account has this part alone, and so no button for it. */
const UNUSUAL = { role: 'operator', line: 'Click "Unusual traffic"' } as const;
/** The page opens without a server. */
const SERVER: readonly Section[] = [
	{ title: 'Who uses it, by site', line: 'How many different hosts of each site used it.' },
	{ title: 'What it offers', line: 'Each service that others began to use, with its clients.' },
	{
		title: 'What it needs to work',
		line: 'Servers that it began to use itself. Without them it may stop.'
	},
	{
		title: '<The server>',
		line: 'Its addresses and ports, where they are, and who named it.'
	},
	{ title: 'Busiest at the other end', line: 'The hosts with the most traffic with it.' },
	TRAFFIC,
	CONVERSATIONS
];

export default [
	{
		routes: ['/insight/internet'],
		title: 'Internet and cloud',
		what: 'Which providers and networks outside you use, from which site, and over which circuit.',
		sections: [
			{
				title: 'Internet traffic by provider',
				line: 'Traffic with the Internet over time. In stands above the line, out below it.'
			},
			{ title: 'Providers', line: 'Known by the address lists that they publish.' },
			{
				title: 'Networks by AS number',
				line: 'Every network outside, by the number that it has on the Internet.'
			},
			{
				title: 'Each provider’s share by site',
				line: 'Which cloud each site depends on. A row is all Internet traffic of one site.'
			},
			{ title: 'Circuits to the Internet', line: 'How full each one is, with all of its traffic.' },
			...WAYS_OF_MANY,
			{
				title: 'Sites that would gain from their own Internet exit',
				line: 'How much of a circuit fills with Internet traffic that only passes a data center.'
			},
			{
				title: 'Both sides of the firewall',
				line: 'The same Internet traffic, inside and outside.',
				shows: 'traffic with the Internet as the routers inside saw it, and as those outside did.',
				read: 'never add the two up. They differ a little: outside, flo also sees what the firewall stops, and tunnels. A site with a line of its own is only inside.',
				do: 'compare one provider on both sides. Look at the firewall when they differ.'
			},
			{
				title: 'Published servers across the firewall',
				line: 'What came to each public address, and what reached the server behind it.'
			}
		],
		can: [
			'Click a provider to see only that one.',
			{
				role: 'operator',
				line: 'Add the public address of a server under Definitions, Servers.'
			},
			{
				role: 'admin',
				line: 'Mark the circuits that lead to the Internet under Admin, Circuits.'
			}
		],
		words: ['AS number', '95th percentile', 'Fills its circuit', 'Through'],
		guide: 'insight'
	},
	{
		routes: ['/insight/relationships'],
		title: 'Relationships',
		what: 'Which sites, regions, groups, organizations and hosts talk to each other.',
		sections: [
			{
				title: 'From <site> to <site>',
				line: 'Who sends how much to whom. The key below has the colors from low to high.',
				shows: 'what each one sends to each other one.',
				read: 'a row sends, and a column receives. A cell with gray lines is not zero: a router was silent, so nobody knows. An empty cell: flo saw no traffic.',
				do: 'click a cell to see what the two do with each other.'
			},
			{ title: 'The chosen pair', first: PAIR, line: 'What the two send to each other, each way.' },
			{ title: 'Busiest pairs', line: 'The two that share the most traffic, both ways together.' },
			{ ...TRAFFIC, first: PAIR },
			{
				title: 'Hosts: <each end>',
				first: PAIR,
				line: 'The busiest hosts at each end of the pair.'
			},
			{ ...BUSIEST_HOSTS, first: 'Click "Hosts"', line: 'Click one to begin the graph with it.' },
			{
				title: 'Sent to the most hosts',
				first: 'Click "Hosts"',
				line: 'Hosts that send to many others. Click one to begin the graph with it.'
			},
			{
				title: 'Who talks to whom',
				first: 'Click "Hosts", and then a host',
				line: 'The host that you chose, and the hosts that it talks to.',
				shows: 'the hosts that you opened, each with the other hosts that it talks to.',
				read: 'a wider line is more traffic. The arrow points to the host that answers. Two neighbors have a line only when one of them is open.',
				do: 'click a host to open it. The list beside the graph does the same.'
			},
			{
				title: 'The hosts in it',
				first: 'Click "Hosts", and then a host',
				line: 'The same hosts as a list. Open or close each one here.'
			},
			...HOST_PAIRS
		],
		can: [
			'Choose sites, regions, traffic groups, organizations or hosts at the top.',
			'Color each row by itself to see the pattern of small sites too.',
			'Open 20 hosts at most in the graph.'
		],
		words: ['Covered'],
		guide: 'insight'
	},
	{
		routes: ['/insight/security'],
		title: 'Security',
		what: 'Which hosts do something unusual. Operators and admins also see contact with threats.',
		sections: [
			{
				title: 'Figures',
				role: 'operator',
				line: 'What the firewall did with each contact. Click one to see only those.'
			},
			{
				title: 'Contacts',
				role: 'operator',
				line: 'Each host that had traffic with a range on your list. The firewall has to block a threat. A watched range is allowed.',
				shows: 'traffic with an address on your list, and whether the firewall stopped it.',
				read: 'flo sees both sides of the firewall. When only one side saw the traffic, it was stopped there. That is a sign, and no proof.',
				do: 'look first at "Got through", then at the host inside.'
			},
			{
				title: 'Watched and threat ranges',
				first: 'Click "Watched ranges"',
				role: 'operator',
				line: 'The addresses that flo looks for, with the reason and the owner.'
			},
			{
				title: 'Hosts that contact many others',
				first: UNUSUAL,
				line: 'How many hosts each one contacted in its busiest hour, against its usual number.',
				shows: 'a dot for each host: how many others it contacted in its busiest hour.',
				read: 'a dot on the line does what is usual. The higher above it, the more unusual. At "not known", flo has nothing to compare with.',
				do: 'click a dot far above the line, and look at its conversations before you act.'
			},
			{
				title: 'The busiest of them',
				first: UNUSUAL,
				line: 'The same hosts as a list, with how many of the others answered.'
			},
			{
				title: 'Hosts that send unusually much',
				first: UNUSUAL,
				line: 'Their most unusual hour, against the same hour of the 7 days before.'
			},
			{
				title: 'New destinations',
				first: UNUSUAL,
				line: 'Networks that a host contacted for the first time. The line below the title says since when flo compares.'
			},
			{
				title: 'Rare ports',
				first: UNUSUAL,
				line: 'Ports that 5 hosts or fewer use. Rare is no fault by itself.'
			},
			{ ...HOURS, first: UNUSUAL }
		],
		can: [
			'Look at the conversations before you act. Unusual is not wrong.',
			{ role: 'operator', line: 'Watch a range. flo then looks for earlier contact too.' }
		],
		words: ['Usual', 'Answered'],
		guide: 'insight'
	},
	{
		routes: ['/insight/path'],
		title: 'Path',
		what: 'Which routers carried the traffic between two ends, each way.',
		sections: [
			{
				title: 'Where the two directions differ',
				line: 'Pairs of sites where much of the traffic comes back by other routers than it went.'
			},
			{
				title: 'The way each direction took',
				first: ENDS,
				line: 'The routers in their order, out and in apart.',
				shows: 'each router that saw the traffic, and how much of it.',
				read: 'every router saw the same traffic again, so never add them up. "Its place is a guess" means that flo is not sure of the order.',
				do: 'look for "Only this way": the other direction does not pass that router. With "Mostly this way" it passes there with little traffic.'
			},
			{
				title: 'When a route changed',
				first: ENDS,
				line: 'When the traffic moved to other routers. "Closer" shows the time around it.'
			},
			{
				title: 'The way by each gateway',
				first: ENDS,
				line: 'Each gateway as a way of its own, where the traffic passed several. It comes a moment later.',
				shows: 'the traffic that passed the firewall of each site, and its routers.',
				read: '"Not seen at a firewall" is a part that other routers saw, and none at a firewall.',
				do: 'compare Out and In. One that is not divided is in "The way each direction took" alone. A firewall that watches connections can drop what comes back by another one.'
			}
		],
		can: ['Look at the last hour. Over a long period a change of route can hide a difference.'],
		words: [],
		guide: 'insight'
	},
	{
		routes: ['/servers', '/servers/[address]', '/enterprise-servers/[id]'],
		title: 'Server',
		what: 'Who uses a server, from which sites, what it needs, and what an outage would stop.',
		sections: SERVER.map((s) => ({ ...s, first: 'Choose a server' })),
		can: [
			'Type an address in the search box to see that server.',
			'Click a site to see only its hosts.',
			{
				role: 'operator',
				line: 'Name it under Definitions, Servers. This page is then about all of its addresses.'
			}
		],
		words: ['Clients', 'Started'],
		guide: 'insight'
	},
	{
		routes: ['/interfaces/[id]'],
		title: 'Interface',
		what: 'What goes over one interface, and whether flo has all of it.',
		sections: [
			{
				title: 'Five figures',
				line: 'How fast it is, what it carried, and how much of that flo can explain.'
			},
			{
				title: 'Counters and flows',
				line: 'What the interface counted, beside what the flows hold.',
				shows: 'the bytes that the router counted, and those that its flows hold.',
				read: 'the area is the counter, and the line is the flows. They should lie on each other. A line that is much lower means that flows are missing.',
				do: 'look at Data quality for the router.'
			},
			{
				title: 'What the flows say',
				line: 'In its place when nobody reads the counters. Then nobody knows what is missing.'
			},
			TRAFFIC,
			HOSTS_AT,
			HOSTS_BEYOND,
			SERVICES,
			CONVERSATIONS
		],
		can: [
			'Open "How full it was" to see the applications against the rate.',
			'Never add up two interfaces: the same traffic passes several.',
			{ role: 'admin', line: 'Give it a role under Admin, Interfaces. The role says what counts.' }
		],
		words: ['Rate', '95th percentile'],
		guide: 'insight'
	}
] satisfies readonly Help[];
