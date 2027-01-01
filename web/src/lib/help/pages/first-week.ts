/** First week: the checks of each new router. */
import type { Help } from '../texts.ts';

export default [
	{
		routes: ['/admin/first-week'],
		title: 'First week',
		what: 'Whether each new router is measured right, and what to change.',
		sections: [
			{
				title: 'New routers',
				line: 'One row for each router of the past days, with eight checks. Bytes: what the flows hold of the bytes that its interfaces counted.',
				shows: 'eight checks of each new router. The ones with a Fix stand first.',
				read: 'Good is right, and Fix makes totals wrong. Not known means that flo cannot judge it. It does not mean Good.',
				do: 'click a router with a Fix. Below the table stands what to type on it.'
			},
			{
				title: '<A router>: <some> to fix',
				line: 'What is wrong with the router, and what to type on it or change in flo.'
			}
		],
		can: [
			'Copy the lines, and put your own names and interfaces in them.',
			'Confirm where an interface is measured. flo proposes it, and changes nothing by itself.',
			'Show all routers, and not only the new ones.',
			'Type `flo routers check` on the server for the same. Its exit status is 1 while something is to fix.'
		],
		words: [],
		guide: 'admin'
	}
] satisfies readonly Help[];
