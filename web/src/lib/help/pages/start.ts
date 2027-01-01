/** The first page of an admin, and the help itself. */
import type { Help } from '../texts.ts';

export default [
	{
		routes: ['/welcome'],
		title: 'Welcome',
		what: 'What is set up in flo, and what comes next. Only admins can do these steps.',
		sections: [
			{
				title: 'What flo needs',
				role: 'admin',
				line: 'The steps to the first chart, in their order.'
			},
			{
				title: 'What makes it better',
				role: 'admin',
				line: 'Steps that make flo say more, in any order.'
			},
			{
				title: 'Demo network',
				role: 'admin',
				line: 'A made-up company on every page. Everybody sees it until you turn it off.'
			},
			{ title: 'Guide', role: 'admin', line: 'Longer texts about flo.' }
		],
		can: [
			{
				role: 'admin',
				line: 'Do the steps from the top. Each one opens the page where you do it.'
			},
			{ role: 'admin', line: 'Turn on the demo to see each page with data.' }
		],
		words: [],
		guide: 'start'
	},
	{
		routes: ['/help', '/help/[...page]'],
		title: 'Help',
		what: 'What each page of flo shows, and what you can do there.',
		sections: [{ title: '<Each part of the menu>', line: 'Its pages, each with what it answers.' }],
		can: [
			'Press the key ? on any page to read about it.',
			'Open the ? beside a title to learn how to read that chart.',
			'Rest the pointer on a button or on the head of a column for its tip.',
			'Search here for a word, such as `backup`.'
		],
		words: [],
		guide: 'help'
	}
] satisfies readonly Help[];
