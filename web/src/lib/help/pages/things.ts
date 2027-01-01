/** The pages of one thing that open from a name: a site, an application and a host. */
import { ADDRESS, CHANGED, CONVERSATIONS, MAP, OTHER_END, SERVICES, TRAFFIC } from '../shared.ts';
import type { Help } from '../texts.ts';
import { WAYS } from './ways.ts';

export default [
	{
		routes: ['/hosts', '/hosts/[address]'],
		title: 'Host',
		what: 'What one host is, who it talks to, and what is new for it.',
		sections: [
			...WAYS.map((s) => ({ ...s, first: 'Open an address on the Internet' })),
			TRAFFIC,
			ADDRESS,
			OTHER_END,
			{
				title: 'What it serves',
				line: 'Services that others began to use on it, and how many clients each one has.'
			},
			{
				title: 'Networks it contacts for the first time',
				line: 'Networks new to this host, as far back as flow records go.'
			},
			{ title: 'Who it talks to', line: 'The hosts at the other end, the busiest first.' },
			SERVICES,
			CONVERSATIONS
		],
		can: [
			'Type an address in the search box to see another host.',
			'Open it as a server to see what an outage would stop.',
			{ role: 'operator', line: 'Give it a name under Definitions, Host names.' },
			{ role: 'admin', line: 'Correct its site under Admin, Address data.' }
		],
		words: ['Class', 'Scope', 'Clients', 'Started'],
		guide: 'explore'
	},
	{
		routes: ['/apps/[id]'],
		title: 'Application',
		what: 'Who uses an application, where, and how much.',
		sections: [
			{ title: 'Traffic by site', line: 'When each site used it. In stands above the line.' },
			OTHER_END,
			SERVICES,
			{ title: 'Its servers', line: 'Who answers, and how many clients and sites each one has.' },
			{ title: 'Sites that use it most', line: 'The sites with the most traffic of it.' },
			MAP,
			{ title: 'Hosts that use it most', line: 'The hosts with the most traffic of it.' },
			CONVERSATIONS
		],
		can: [
			'Open "What belongs to it" at the top to see its rules.',
			'Click a site to see only its part.'
		],
		words: ['Clients', 'Started'],
		guide: 'explore'
	},
	{
		routes: ['/sites/[id]'],
		title: 'Site',
		what: 'What one site uses, with whom it talks, and what changed.',
		sections: [
			TRAFFIC,
			CHANGED,
			{
				title: 'Its circuits against their rate',
				line: 'How full each circuit of the site is, in and out.'
			},
			{
				title: 'Servers at other sites that it uses most',
				line: 'What the site needs from elsewhere to work.'
			},
			{ title: 'Sites it talks to', line: 'The sites at the other end, the busiest first.' },
			{ title: 'Busiest hosts here', line: 'The hosts of the site with the most traffic.' },
			OTHER_END,
			{
				title: 'Its routers',
				line: 'Whether each one sends flows. When one is silent, the numbers above miss a part.'
			},
			CONVERSATIONS
		],
		can: [
			'Click an application to see only that at this site.',
			'Open Capacity for a circuit that is nearly full.'
		],
		words: ['Started'],
		guide: 'explore'
	}
] satisfies readonly Help[];
