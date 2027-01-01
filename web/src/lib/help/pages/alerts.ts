/** Alerts. */
import type { Help } from '../texts.ts';

export default [
	{
		routes: ['/alerts'],
		title: 'Alerts',
		what: 'What is wrong now, what was, and the rules that find it.',
		sections: [
			{
				title: 'Open alerts',
				line: 'What is wrong now, since when, and why. An alert closes when its cause ends.'
			},
			{
				title: 'Earlier',
				first: 'Click "Earlier"',
				line: 'Alerts of the past, and how long each one lasted.'
			},
			{
				title: 'Rules',
				first: 'Click "Rules"',
				line: 'What flo looks for each minute, and how often each rule found something.'
			},
			{
				title: 'Messages',
				first: 'Click "Messages"',
				role: 'admin',
				line: 'Where flo tells of an alert: a webhook, or syslog. Both are off as shipped.'
			}
		],
		can: [
			'Click "Open the chart" to see what happened at that time.',
			{ role: 'operator', line: 'Press "I look at it", so that others know.' },
			{ role: 'operator', line: 'Add a rule. Without one, no alert ever opens.' },
			{ role: 'admin', line: 'Send a test message after you change where messages go.' }
		],
		words: [],
		guide: 'alerts'
	}
] satisfies readonly Help[];
