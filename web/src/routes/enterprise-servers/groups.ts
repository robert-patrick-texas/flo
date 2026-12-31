/** The list of servers by site or by organization, and its words. */
import type { Entry, Server } from '#lib/admin/enterprise.ts';
import type { Schema } from '#lib/api/client.ts';
import type { OrderOf } from '#lib/admin/lists.ts';
import { isPlace } from '#lib/charts/known.ts';
import { plural, words } from '#lib/format.ts';

/** A row, and the site under which it stands. Missing: it stands for the whole server. */
export type Row = Server & { at?: string };
export type By = OrderOf<'/enterprise-servers'>;
export interface Group {
	/** As the filters of the API take it. 0: none, or not known. */
	id: string;
	name: string;
	detail: string;
	rows: Row[];
}

export const GROUPS = [
	{ value: 'site', name: 'Site' },
	{ value: 'organization', name: 'Organization' },
	{ value: 'none', name: 'None' }
] as const;
export const SHOW = [
	{ value: 'all', name: 'In use' },
	{ value: 'public', name: 'Public' },
	{ value: 'not-public', name: 'Not public' },
	{ value: 'finding', name: 'Reached and not marked' },
	{ value: 'ended', name: 'Ended' }
] as const;
export type Show = (typeof SHOW)[number]['value'];

export interface Filter {
	find?: string;
	public?: 'no' | 'yes' | 'finding';
	ended?: boolean;
}
export const filterOf = (find: string, show: Show): Filter => ({
	...(find ? { find } : {}),
	...({
		all: {},
		public: { public: 'yes' },
		'not-public': { public: 'no' },
		finding: { public: 'finding' },
		ended: { ended: true }
	}[show] as Filter)
});

const placeOf = (e: Entry): string => (isPlace(e.site.id) ? e.site.id : '0');
/** The addresses that a row shows: those at its site. */
export const entriesOf = (r: Row): Entry[] =>
	r.at === undefined ? r.entries : r.entries.filter((e) => placeOf(e) === r.at);
/** "Also at DC2", for a row that stands under one of several sites. */
export function alsoAt(r: Row): string {
	if (r.at === undefined) return '';
	const others = new Map(
		r.entries.flatMap((e) =>
			placeOf(e) === r.at ? [] : [[placeOf(e), placeOf(e) === '0' ? 'no known site' : e.site.name]]
		)
	);
	const names = [...others.values()];
	return names.length === 0
		? ''
		: `Also at ${names.length > 3 ? plural(names.length, 'other site') : names.join(', ')}`;
}

/** A server with addresses at two sites stands under both. Without an address it stands under no site. */
export function bySite(servers: readonly Server[]): Group[] {
	const all = new Map<string, Group>();
	for (const s of servers)
		for (const id of new Set(s.entries.length > 0 ? s.entries.map(placeOf) : ['0'])) {
			const site = s.entries.find((e) => placeOf(e) === id)?.site;
			const group = all.get(id) ?? headOf(id, id === '0' ? undefined : site);
			group.rows.push({ ...s, at: id });
			all.set(id, group);
		}
	return inOrder([...all.values()]);
}
/** The head of a group. The one without a site stands last. */
export const headOf = (id: string, site: Schema['Ref'] | undefined, none = 'No site'): Group => ({
	id,
	name: site?.name ?? none,
	detail: site?.detail ?? '',
	rows: []
});
const inOrder = (groups: Group[]): Group[] =>
	groups.sort(
		(a, b) =>
			Number(a.id === '0') - Number(b.id === '0') ||
			a.name.localeCompare(b.name, 'en', { numeric: true })
	);
/** By the organization of the first address, as the API sorts them. */
export function byOrganization(servers: readonly Server[]): Group[] {
	const all = new Map<string, Group>();
	for (const s of servers) {
		const of = s.entries[0]?.organization;
		const id = of?.id ?? '0';
		const group = all.get(id) ?? headOf(id, id === '0' ? undefined : of, 'No organization');
		group.rows.push(s);
		all.set(id, group);
	}
	return inOrder([...all.values()]);
}
/** "84 servers, 9.41 TB in the past day". why: what missing() says where there is no amount. */
export function sizeOf(n: number, bytes: number | null | undefined, why: string): string {
	const traffic =
		bytes === undefined
			? ''
			: bytes === null
				? `traffic ${why.toLowerCase()}`
				: `${words(bytes, 'bytes')} in the past day`;
	return [plural(n, 'server'), traffic].filter(Boolean).join(', ');
}

/** Why the list is empty, and what this person can do about it. */
export function nothing(find: string, show: Show, role: Schema['AccountRole'] | undefined): string {
	if (find)
		return `No server fits "${find}".${show === 'ended' ? '' : ' One that has ended stands under Show, Ended.'}`;
	if (show === 'finding')
		return 'The Internet reached no server in the past day that is not marked as public.';
	if (show !== 'all')
		return {
			public: 'No server is public.',
			'not-public': 'Every server is public.',
			ended: 'No server has ended.'
		}[show];
	const add = {
		'read-only': 'Operators and admins can add one.',
		operator: 'Add one.',
		admin: 'Add one, or import a file.'
	};
	return `No server is in use. ${add[role ?? 'read-only']}`;
}
