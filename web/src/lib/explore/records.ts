/** From a chart to the flow records behind it: the entry of every panel's menu, and what the page of records asks. */
import { goto } from '$app/navigation';
import type { Schema } from '../api/client.ts';
import { viewFor } from '../api/view.ts';
import { ACTIONS, type PanelFacts } from '../frame/actions.ts';
import { focus } from '../state/focus.svelte.ts';
import { notices } from '../state/notices.svelte.ts';
import { isChosen, sameTerm } from '../state/terms.ts';
import { length } from '../time.ts';
import { rivals } from './pick.ts';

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

type Talk = Schema['Conversation'];
/** What a conversation is, in the wide table, on a phone and in its window. */
export const appOf = (c: Talk): string => `${c.category.name}, ${c.protocol_name}`;
export const lasted = (c: Talk): string => length((Date.parse(c.end) - Date.parse(c.start)) / 1000);
export const STARTED: Record<Talk['initiator'], string> = {
	near: 'here',
	far: 'other end',
	unknown: 'not known'
};

/**
 * The records of a chart are those of its question, and of what was chosen in the chart itself: it draws all of its values
 * after a click, and only dims them. A chart by site can have the providers in it too (networks.ts).
 */
export function behind(question: Schema['Query']): Schema['Focus'] {
	const own = question.selection ?? [];
	const about = (question.group_by ?? []).flatMap(rivals);
	const chosen = focus.terms.filter(
		(t) => about.some((f) => isChosen(t, f)) && !own.some((o) => sameTerm(o, t))
	);
	return {
		selection: [...own, ...chosen],
		time: question.time,
		...(question.direction ? { direction: question.direction } : {})
	};
}

export function open({ question }: PanelFacts): Promise<void> {
	const selection = behind(question);
	let view: RecordView = question.view;
	// No router is chosen there: the routers of the data centers saw it, and no view of the list has theirs alone.
	if (view === 'interface' && viewFor('counted', selection.selection ?? []) === 'counted') {
		view = 'all';
		notices.say('This chart has no list of its own. Here is every record of this traffic.');
	}
	return goto(
		focus.hrefOf('/explore/records', selection, { options: view === 'counted' ? {} : { view } })
	);
}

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
