/** Dashboards, and a dashboard on a wall. */
import type { Help } from '../texts.ts';

export default [
	{
		routes: ['/dashboards'],
		title: 'Dashboards',
		what: 'Charts side by side, for a question that comes again and again.',
		sections: [
			{
				title: 'Each dashboard',
				line: 'Its name, its charts in small, and whose it is. Click it to open it.'
			}
		],
		can: [
			'Choose Mine or Shared to see fewer.',
			{ role: 'operator', line: 'Copy a dashboard that came with flo to change it.' },
			{ role: 'operator', line: 'Open a file that somebody saved from another flo.' }
		],
		words: [],
		guide: 'dashboards'
	},
	{
		routes: ['/dashboards/[id]'],
		title: 'One dashboard',
		what: 'All charts of one dashboard, for the same period and the same selection.',
		sections: [
			{
				title: '<Each panel>',
				line: 'One chart. Its menu has the numbers, a file and a picture.'
			}
		],
		can: [
			'Search, or choose a period at the top. It holds for every chart.',
			'Choose "Fill the window" for a large screen.',
			'Turn on "Keep open" to stay signed in while it is open. Do that only where nobody else can reach it.',
			{ role: 'operator', line: 'Change it, or make a copy when it came with flo.' }
		],
		words: ['Covered'],
		guide: 'dashboards'
	},
	{
		routes: ['/dashboards/new'],
		title: 'New dashboard',
		what: 'Where a new dashboard begins. Only operators and admins can make one.',
		sections: [
			{
				title: 'Begin with a template',
				role: 'operator',
				line: 'Empty, or with charts for one question, such as one site.'
			},
			{
				title: 'Or with a copy of one that comes with flo',
				role: 'operator',
				line: 'The same charts, and you can change them.'
			}
		],
		can: [
			{ role: 'operator', line: 'Choose one. It opens, and nothing is stored until you save it.' }
		],
		words: [],
		guide: 'dashboards'
	},
	{
		routes: ['/dashboards/[id]/edit'],
		title: 'Change a dashboard',
		what: 'Which charts a dashboard has, and in which order. Only operators and admins can change it.',
		sections: [
			{
				title: '<Each panel>',
				role: 'operator',
				line: 'Drag it by its handle to move it, and by its corner to change its size.'
			}
		],
		can: [
			{ role: 'operator', line: 'Use the arrow keys on a handle or a corner. They do the same.' },
			{
				role: 'operator',
				line: 'Press Change on a panel for its title, its question and its look.'
			},
			{ role: 'operator', line: 'Share it, so that everyone can open it.' },
			{ role: 'operator', line: 'Save it. flo keeps the version before.' }
		],
		words: [],
		guide: 'dashboards'
	},
	{
		routes: ['/wall'],
		title: 'Show on this screen',
		what: 'Which dashboard a large screen shows.',
		sections: [{ title: 'Each dashboard', line: 'Click it, and it fills the window.' }],
		can: [
			{
				role: 'admin',
				line: 'Make a token under Admin, Tokens, for a screen where nobody signs in.'
			}
		],
		words: [],
		guide: 'dashboards'
	},
	{
		routes: ['/wall/[id]'],
		title: 'Wall display',
		what: 'A dashboard for a large screen. Its pages turn by themselves.',
		sections: [
			{
				title: '<What> of traffic is <an application>',
				line: 'The application with the most traffic now.'
			},
			{ title: 'Traffic by application', line: 'Traffic over time. In stands above the line.' },
			{
				title: 'What needs a look',
				line: 'Three open alerts at most: critical ones first, then the newest.'
			},
			{ title: 'What changed most', line: 'What grew or fell the most since the day before.' },
			{ title: '<Each panel>', line: 'A chart of the dashboard, as large as the screen allows.' }
		],
		can: [
			'Use the arrow keys to turn a page, and the space bar to stop them.',
			'Press Escape to go back to the dashboard.'
		],
		words: ['Covered'],
		guide: 'dashboards'
	}
] satisfies readonly Help[];
