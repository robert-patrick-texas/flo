/** Investigations. */
import type { Help } from '../texts.ts';

export default [
	{
		routes: ['/investigations'],
		title: 'Investigations',
		what: 'Charts that people kept for one case, with notes and a ticket number.',
		sections: [
			{ title: 'Each investigation', line: 'Its title, its ticket, and how many charts it has.' }
		],
		can: [
			'Find one by its title, its ticket or its notes.',
			{
				role: 'operator',
				line: 'Choose "Pin to an investigation" in the menu of a chart to keep it.'
			}
		],
		words: [],
		guide: 'insight'
	},
	{
		routes: ['/investigations/[id]', '/investigations/[id]/print'],
		title: 'One investigation',
		what: 'What people found in one case, in their order.',
		sections: [
			{ title: 'Notes', line: 'What people wrote about the case.' },
			{
				title: '<Each chart>',
				line: 'As it was when somebody pinned it. "Open this view" asks again.'
			}
		],
		can: [
			'Copy the link, or print it.',
			'Open a view soon. When its flow records are gone, only the kept numbers stay.',
			{ role: 'operator', line: 'Change the notes and the order, or close the case.' }
		],
		words: [],
		guide: 'insight'
	}
] satisfies readonly Help[];
