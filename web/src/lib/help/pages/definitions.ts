/** The pages under Definitions. Everybody can look at them. */
import type { Can, Help } from '../texts.ts';

const CHECK: Can = { role: 'operator', line: 'Press Check to see the effect. It saves nothing.' };
const DISABLE: Can = {
	role: 'operator',
	line: 'Disable a thing before somebody deletes it. Only an admin deletes.'
};

export default [
	{
		routes: ['/labels'],
		title: 'Labels',
		what: 'Your names for address ranges, such as Contractors.',
		sections: [
			{ title: 'Labels', line: 'Each label with its ranges, and its traffic of the past day.' },
			{
				title: '<The label>',
				first: 'Click a label',
				line: 'Its ranges and its note, who changed it, and its earlier versions.'
			}
		],
		can: [
			'Type an address in the box to see which label it has, and why.',
			'Export all labels as a CSV file.',
			CHECK,
			DISABLE
		],
		words: [],
		guide: 'definitions'
	},
	{
		routes: ['/groups'],
		title: 'Groups',
		what: 'Who is at the other end, such as Enterprise or Internet.',
		sections: [
			{
				title: 'Groups',
				line: 'What each group includes and leaves out, and its share of the traffic.'
			},
			{
				title: '<The group>',
				first: 'Click a group',
				line: 'What it is made of, who changed it, and its earlier versions.'
			},
			{
				title: 'Each conversation in one group',
				line: 'The same traffic divided: each conversation is in the first group that fits.'
			}
		],
		can: [
			'Click "Show traffic" to see a group in Explore.',
			{
				role: 'operator',
				line: 'Build a group from sites, labels, provider lists, ranges and other groups.'
			},
			CHECK,
			DISABLE
		],
		words: [],
		guide: 'definitions'
	},
	{
		routes: ['/applications'],
		title: 'Applications',
		what: 'How flo tells which application a flow belongs to.',
		sections: [
			{
				title: 'Applications',
				line: 'Each one with its rules. flo tries them from the top, and the first match wins.'
			},
			{
				title: 'Provider lists',
				line: 'Addresses that Microsoft 365, AWS and others publish. Rules use them by name.'
			},
			{
				title: '<The application>',
				first: 'Click an application',
				line: 'Its rules, who changed it, and its earlier versions.'
			},
			{
				title: 'Traffic by application',
				line: 'The past day. Unclassified is what no rule matches.'
			}
		],
		can: [
			{ role: 'operator', line: 'Move a narrow rule above a wide one, such as voice above web.' },
			{ role: 'operator', line: 'Save a change. It counts for new flows only.' },
			{
				role: 'admin',
				line: 'Run `flo category rebuild` on the server to count stored flows again.'
			},
			DISABLE
		],
		words: ['Unclassified', 'DSCP'],
		guide: 'definitions'
	},
	{
		routes: ['/tags'],
		title: 'Tags',
		what: 'Marks that flo writes on flows, to follow a case.',
		sections: [
			{
				title: 'Tags',
				line: 'Each tag, which flows it marks, and how many it marked in the past day.'
			},
			{
				title: 'Correct past flows',
				role: 'admin',
				line: 'The commands that mark stored flows again. The first one only checks.'
			},
			{
				title: '<The tag>',
				first: 'Click a tag',
				line: 'Its rules, its period, who changed it, and its earlier versions.'
			}
		],
		can: [
			'Click "Show traffic" to see the marked flows in Explore.',
			{ role: 'operator', line: 'Save a tag. It marks flows as they arrive, from that moment.' },
			CHECK,
			DISABLE
		],
		words: ['DSCP'],
		guide: 'definitions'
	},
	{
		routes: ['/organizations'],
		title: 'Organizations',
		what: 'Which part of the company each address belongs to.',
		sections: [
			{
				title: 'Organizations',
				line: 'Each one with its ranges and its traffic. It includes those below it.'
			},
			{
				title: '<The organization>',
				first: 'Click an organization',
				line: 'Its name, its code, what it belongs to, and its earlier versions.'
			},
			{
				title: 'Its ranges',
				first: 'Click an organization',
				line: 'The address ranges that name it.'
			},
			{
				title: 'Who uses the network',
				line: 'The past day. Each conversation stands once, at one of its two ends. A partner at the other end is not here.'
			},
			{
				title: 'Ranges without an organization',
				line: 'Their traffic belongs to nobody yet.'
			}
		],
		can: [
			'Click "Show what has none" to see traffic that belongs to nobody.',
			'Export all of them as a CSV file.',
			{ role: 'admin', line: 'Assign many ranges at once with Assign ranges.' },
			{ role: 'admin', line: 'Press Check to see the effect of a change. It saves nothing.' }
		],
		words: [],
		guide: 'definitions'
	},
	{
		routes: ['/enterprise-servers'],
		title: 'Servers',
		what: 'Your names for servers, by address and port, and which of them the Internet reaches.',
		sections: [
			{
				title: 'Servers',
				line: 'Each server with its addresses inside, its public address, and its traffic.',
				shows: 'your servers in groups, and how the Internet reaches each one.',
				read: '"Reached, not marked" means: the Internet got through to a server that says No under Public.',
				do: 'open the server and look who came. Then correct the row, or the firewall.'
			}
		],
		can: [
			'Click a name to see who uses the server.',
			'Choose "Reached and not marked" under Show to find what is open by mistake.',
			{
				role: 'operator',
				line: 'Give a server a time in Until to end it. Older flows keep its name.'
			},
			{ role: 'admin', line: 'Import a file with one row for each address.' }
		],
		words: ['Public', 'Clients'],
		guide: 'definitions'
	},
	{
		routes: ['/host-names'],
		title: 'Host names',
		what: 'Which name stands beside an address, and who gave it.',
		sections: [
			{ title: 'Host names', line: 'Each address with its name, and where the name comes from.' }
		],
		can: [
			'Find a name, an address or a range in the box.',
			{ role: 'operator', line: 'Give an address a name. It wins over the one of a name server.' },
			{ role: 'admin', line: 'Delete a given name, and the looked-up one shows again.' },
			{ role: 'admin', line: 'Clear looked-up names when a name server had wrong ones.' }
		],
		words: [],
		guide: 'definitions'
	}
] satisfies readonly Help[];
