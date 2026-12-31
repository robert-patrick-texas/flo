/** From a name to the page of its thing, with the period of this page. The rest of the selection was about something else. */
import { goto } from '$app/navigation';
import type { Schema } from '../api/client.ts';
import { pathTo } from '../links.ts';
import { rooted } from '../root.ts';
import { plain } from '../state/terms.ts';
import { focus } from '../state/focus.svelte.ts';

const FIELDS: Record<string, string> = {
	site: 'site',
	router: 'router',
	interface: 'interface',
	category: 'app',
	app: 'app',
	server: 'server'
};
const only = (field: string, id: string): Schema['Focus'] => ({
	selection: [{ field, values: [id] }],
	time: focus.view.whole
});

/** undefined: it has no page. A host has one, and toHost opens it. */
export function pageOf(ref: Pick<Schema['Ref'], 'kind' | 'id'> | undefined): string | undefined {
	const to = ref && ref.kind !== 'host' ? pathTo(ref) : undefined;
	const field = ref && FIELDS[ref.kind];
	return to && ref && field ? focus.hrefOf(to, only(field, ref.id)) : to && rooted(to);
}

/** The page of a value in a chart: near.site and 101 is the site 101. */
export const pageAt = (field: string, id: string): string | undefined =>
	pageOf({ kind: plain(field), id });

/** A click and not a link: the address of the page has a key, and one for each row of a list would push out those in use. */
export const toHost = (address: string, page: '/hosts' | '/servers' = '/hosts'): void =>
	void goto(focus.hrefOf(page, only('host', address)));
