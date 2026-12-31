/** Where the page of a thing is. Every name on every page opens that thing. */
import type { Schema } from './api/client.ts';
import { rooted } from './root.ts';
import { plain } from './state/terms.ts';

const PAGES: Record<string, string> = {
	site: '/sites/',
	router: '/routers/',
	interface: '/interfaces/',
	host: '/hosts/',
	server: '/enterprise-servers/',
	category: '/apps/',
	app: '/apps/',
	dashboard: '/dashboards/',
	investigation: '/investigations/',
	label: '/labels#',
	group: '/groups#',
	tag: '/tags#',
	organization: '/organizations#'
};
/** Sites that are not places: outside, not known, none. Unclassified is no application, and 0 is nothing. */
const NOWHERE = new Set(['site:1', 'site:2', 'site:3', 'app:1', 'category:1']);

/** The path of its page inside flo. undefined: this kind of thing has none. */
export function pathTo(ref: Pick<Schema['Ref'], 'kind' | 'id'>): string | undefined {
	const page = PAGES[ref.kind];
	if (!page || ref.id === '0' || ref.id === '' || NOWHERE.has(`${ref.kind}:${ref.id}`))
		return undefined;
	return page + encodeURIComponent(ref.id);
}

/** The address of its page, for a link. */
export function linkTo(ref: Pick<Schema['Ref'], 'kind' | 'id'>): string | undefined {
	const path = pathTo(ref);
	return path && rooted(path);
}

/** The page of a value in a chart: near.site and 101 is /sites/101. */
export const linkOf = (field: string, id: string): string | undefined =>
	linkTo({ kind: plain(field), id });
