/** From a chart to the flow records behind it: the entry of every panel's menu, and what the page of records asks. */
import { goto } from '$app/navigation';
import type { Schema } from '../api/client.ts';
import { ACTIONS, type PanelFacts } from '../frame/actions.ts';
import { focus } from '../state/focus.svelte.ts';
import { isChosen, sameTerm } from '../state/terms.ts';

export type RecordView = Schema['FlowQuery']['view'];
export const VIEWS: readonly { id: RecordView; name: string }[] = [
	{ id: 'counted', name: 'Those that count' },
	{ id: 'interface', name: 'What the chosen routers saw' },
	{ id: 'outside', name: 'Outside the firewall' },
	{ id: 'all', name: 'Every record' }
];
export const ORDERS: readonly { id: NonNullable<Schema['FlowQuery']['order']>; name: string }[] = [
	{ id: 'newest', name: 'Newest first' },
	{ id: 'oldest', name: 'Oldest first' },
	{ id: 'largest', name: 'Largest first' },
	{ id: 'longest', name: 'Longest first' }
];

export const MARKS: Record<Schema['FlowRecord']['mark'], string> = {
	counted: 'Counted',
	kept: 'Kept, not counted',
	outside: 'Outside the firewall',
	extra: 'Extra, not counted'
};

/**
 * The records of a chart are those of its question, and of what was chosen in the chart itself: it draws all of its values
 * after a click, and only dims them.
 */
export function behind(question: Schema['Query']): Schema['Focus'] {
	const own = question.selection ?? [];
	const chosen = focus.terms.filter(
		(t) => (question.group_by ?? []).some((f) => isChosen(t, f)) && !own.some((o) => sameTerm(o, t))
	);
	return {
		selection: [...own, ...chosen],
		time: question.time,
		...(question.direction ? { direction: question.direction } : {})
	};
}

export const open = ({ question }: PanelFacts): Promise<void> =>
	goto(
		focus.hrefOf('/explore/records', behind(question), {
			options: question.view === 'counted' ? {} : { view: question.view }
		})
	);

/** Once, when a page of Explore loads. */
ACTIONS.push({ name: 'Show the flow records', role: 'read-only', run: open });

/** One address, or two, as the selection of Explore. No address stands in the address of the page (own.ts). */
export function toAddress(near: string, far?: string): void {
	const terms = far
		? [
				{ field: 'near.host', values: [near] },
				{ field: 'far.host', values: [far] }
			]
		: [{ field: 'host', values: [near] }];
	const to = focus.hrefOf(
		'/explore/address',
		{ selection: terms, time: focus.time },
		{ total: focus.view.direction === 'total' }
	);
	void goto(to);
}
