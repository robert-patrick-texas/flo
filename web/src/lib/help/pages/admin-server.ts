/** Admin: People, and flo itself. */
import type { Help } from '../texts.ts';

export default [
	{
		routes: ['/admin/users'],
		title: 'Users',
		what: 'Who can sign in, and what each person may do.',
		sections: [{ title: 'Users', line: 'Each person with the role and the last sign-in.' }],
		can: [
			'Choose Read-only to look, Operator to change definitions and dashboards, or Admin for all.',
			'Set a new password when somebody forgot it.',
			'Disable an account when somebody leaves.'
		],
		words: [],
		guide: 'admin'
	},
	{
		routes: ['/admin/tokens'],
		title: 'Tokens',
		what: 'Keys with which a program or a wall screen signs in.',
		sections: [
			{ title: 'Tokens', line: 'Each one with its role, its end, and when it was last used.' }
		],
		can: [
			'Make one, and copy it at once. flo shows it only that time.',
			'End a token that nobody uses any more.',
			'Look at Ends: a program stops working on that day.'
		],
		words: [],
		guide: 'admin'
	},
	{
		routes: ['/admin/audit'],
		title: 'Audit',
		what: 'Who changed what in flo, and when.',
		sections: [
			{
				title: 'What people did',
				line: 'Each change, sign-in, export, and look at a threat range. The newest stands first.'
			}
		],
		can: [
			'Choose Searched under Did to see who looked for which address.',
			'Choose a person under Who, or a time.',
			'Save what the filters show as a CSV file.'
		],
		words: [],
		guide: 'admin'
	},
	{
		routes: ['/admin/settings'],
		title: 'Settings',
		what: 'The versions of your settings, the options of the server, the limits of checks, and links to other tools.',
		sections: [
			{
				title: 'Published settings',
				line: 'Each change of sites, roles or rules makes a version. You can go back to one.'
			},
			{
				title: 'Options in force',
				first: 'Click "Options"',
				line: 'How the server is set, and where each value comes from. Only the server changes them.'
			},
			{
				title: 'Limits of checks',
				first: 'Click "Limits"',
				line: 'The numbers by which flo judges a new router and a tunnel. A change works at once, and counts nothing again.'
			},
			{
				title: 'Links to the other tools',
				first: 'Click "Links"',
				line: 'Where vakr, hirdir and sunstone are. Pages of routers and sites then link there.'
			}
		],
		can: [
			'Press "Go back" to use an older version again.',
			'Run `flo config edit` on the server to change an option.'
		],
		words: [],
		guide: 'admin'
	},
	{
		routes: ['/admin/jobs'],
		title: 'Jobs',
		what: 'What flo does in the background, and what failed.',
		sections: [
			{ title: 'Jobs', line: 'What waits, runs or failed, and what people asked for.' },
			{
				title: 'Runs of <one kind>',
				first: 'Click a kind under Routine work',
				line: 'Each run of that kind, also those that people asked for.'
			},
			{
				title: 'Routine work',
				line: 'What flo does by itself, what each kind is for, and how often it failed in 30 days.'
			}
		],
		can: ['Read below a failed job why it failed.', 'Stop a job that waits or runs.'],
		words: [],
		guide: 'admin'
	},
	{
		routes: ['/admin/disabled'],
		title: 'Disabled objects',
		what: 'What people turned off, and whether somebody still needs it.',
		sections: [
			{
				title: 'Disabled objects',
				line: 'Each thing, since when it is off, what it still does, and who still uses it.'
			}
		],
		can: [
			'Look at "Wanted in 30 days". 0 means that nobody missed it.',
			'Enable it again, or delete it for good.'
		],
		words: ['Wanted in 30 days'],
		guide: 'admin'
	},
	{
		routes: ['/admin/dashboards'],
		title: 'Dashboards of everyone',
		what: 'All dashboards, also the personal ones, and which pages people use.',
		sections: [
			{ title: 'Dashboards', line: 'Each one with its owner, and when somebody last opened it.' },
			{
				title: 'Pages that people open',
				line: 'How often each page was opened in the past 30 days.'
			}
		],
		can: [
			'Disable a dashboard that nobody opens.',
			'Open the personal one of somebody else. The audit keeps that.'
		],
		words: [],
		guide: 'admin'
	}
] satisfies readonly Help[];
