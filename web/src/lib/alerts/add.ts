/** "Make an alert", in the menu of every chart. Importing this file puts it there. */
import { goto } from '$app/navigation';
import { ACTIONS, type PanelFacts } from '../frame/actions.ts';
import { focus } from '../state/focus.svelte.ts';
import { sameTerm } from '../state/terms.ts';

const NAME = 'Make an alert';

/** The form opens with the traffic of the chart, and with what was chosen in it: a chart asks without its own choice. */
export function formFor({ question }: PanelFacts): string {
	const asked = question.selection ?? [];
	const selection = [...asked, ...focus.terms.filter((t) => !asked.some((a) => sameTerm(a, t)))];
	const { direction, time } = question;
	return focus.hrefOf(
		'/alerts',
		{ selection, time, ...(direction ? { direction } : {}) },
		{ options: { view: 'rules', new: 'traffic' } }
	);
}

// While someone works on this file, the page loads it again.
if (!ACTIONS.some((a) => a.name === NAME))
	ACTIONS.push({ name: NAME, role: 'operator', run: (panel) => goto(formFor(panel)) });
