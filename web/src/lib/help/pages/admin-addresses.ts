/** Admin: Addresses. */
import type { Help } from '../texts.ts';

export default [
	{
		routes: ['/admin/places'],
		title: 'Places',
		what: 'Your sites, the regions they are in, and the locations inside them.',
		sections: [
			{ title: 'Sites', line: 'Each site with its kind, its routers and its address ranges.' },
			{
				title: 'Regions',
				first: 'Click "Regions"',
				line: 'Groups of sites, for the totals of a part of your network.'
			},
			{
				title: 'Locations',
				first: 'Click "Locations"',
				line: 'Places inside a site, such as a building.'
			}
		],
		can: [
			'Give a site its latitude and longitude to see it on the map.',
			'Make a DMZ or a VPN a site of its own, and say whose firewall it lies behind. Else its traffic counts nowhere.',
			'Change a site from another system there, and not here.',
			'Import many places from a CSV file.'
		],
		words: ['DMZ or VPN at'],
		guide: 'admin'
	},
	{
		routes: ['/admin/addresses'],
		title: 'Address data',
		what: 'Which site and which organization each address range belongs to.',
		sections: [
			{ title: 'Ranges in force', line: 'What flo uses now, after it has asked every source.' },
			{
				title: 'Entries',
				first: 'Click "What each source says"',
				line: 'What each source says about a range, one row for each.'
			}
		],
		can: [
			'Find an address to see which range decides. The smallest one wins.',
			'Add a range, or import many from a CSV file.',
			'Look where sources disagree.'
		],
		words: ['Who says it'],
		guide: 'admin'
	},
	{
		routes: ['/admin/imports'],
		title: 'Imports',
		what: 'Files that bring in sites, routers, ranges, names and more.',
		sections: [
			{
				title: 'Import a file',
				line: 'Choose what is in the file, then the file. flo first says what it would change.'
			},
			{ title: 'Past imports', line: 'Each file with its state. One that waits needs your yes.' }
		],
		can: [
			'Save what flo has now, change it, and import it again.',
			'Correct every mistake in the file. One mistake stops all of it.',
			'Click an import to see what it changes, or to take it back.'
		],
		words: [],
		guide: 'admin'
	},
	{
		routes: ['/admin/imports/[id]'],
		title: 'One import',
		what: 'What one file changes, before you say yes.',
		sections: [
			{
				title: '<2 mistakes>',
				line: 'The lines that are wrong. Then flo took nothing of the file.'
			},
			{
				title: '<1 edit> made in flo that the file would replace',
				line: 'What people typed in flo, and what the file says instead.'
			},
			{ title: 'Changes', line: 'Each row that the file changes, with the value before and after.' }
		],
		can: [
			'Press "Apply this import". Until then nothing has changed.',
			'Say whether the file wins over what people typed in flo.',
			'Take it back when it was wrong. Some kinds cannot go back: then the page has no button.'
		],
		words: [],
		guide: 'admin'
	},
	{
		routes: ['/admin/sources'],
		title: 'Sources',
		what: 'Other systems from which flo reads sites, routers and addresses by itself.',
		sections: [
			{
				title: 'Sources',
				line: 'Each system, whether the last run was good, and what it supplies.'
			},
			{
				title: 'Which source wins',
				line: 'Who is right when two say something else about one range. The top one wins.'
			}
		],
		can: [
			'Add hirdir, vakr, Infoblox, or the address lists of cloud providers.',
			'Move a source up to trust it more. "See what it changes" comes first.',
			'Look under Imports when a change was large. It waits there for a yes.'
		],
		words: ['Supplies'],
		guide: 'admin'
	},
	{
		routes: ['/admin/conflicts'],
		title: 'Conflicts',
		what: 'Where two sources disagree, and which one flo believes.',
		sections: [
			{ title: 'To look at', line: 'The value in force, and what the other source said.' },
			{
				title: 'Looked at',
				first: 'Choose "Looked at" under Show',
				line: 'Those where somebody said that the value in force is right.'
			}
		],
		can: [
			'Press "It is right" to keep the value in force.',
			'Press "Use the other" to take the other value.',
			'Correct the wrong system too, or the next one like it comes here.'
		],
		words: ['In force'],
		guide: 'admin'
	}
] satisfies readonly Help[];
