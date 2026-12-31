/** What each picker of the selection offers. The API searches, so a list of 500 routers needs no more than its first rows. */
import { answer, api } from '../api/client.ts';

export interface Option {
	id: string;
	name: string;
	detail?: string;
}
export interface PickerOf {
	name: string;
	/** The field of the term that it makes. */
	field: string;
	/** The first rows that match, and how many there are. */
	load: (find: string, signal: AbortSignal) => Promise<{ options: Option[]; total: number }>;
}

const LIMIT = 50;
const query = (find: string) => ({ limit: LIMIT, ...(find === '' ? {} : { find }) });
type Named = { id: number; name: string };
const plain = (page: { items: Named[]; total: number }) => ({
	options: page.items.map((i) => ({ id: String(i.id), name: i.name })),
	total: page.total
});

/** Without a kind it gives them all. */
export async function sites(
	find: string,
	signal: AbortSignal,
	kinds: readonly ('field' | 'data-center' | 'gateway' | undefined)[] = [undefined]
) {
	const pages = await Promise.all(
		kinds.map((kind) =>
			answer(
				api.GET('/sites', { params: { query: { ...query(find), ...(kind && { kind }) } }, signal })
			)
		)
	);
	return {
		options: pages.flatMap((p) =>
			p.items.map((s) => ({ id: String(s.id), name: s.code, detail: s.name }))
		),
		total: pages.reduce((a, p) => a + p.total, 0)
	};
}

export const PICKERS: readonly PickerOf[] = [
	{
		name: 'Traffic',
		field: 'group',
		load: async (find, signal) =>
			plain(await answer(api.GET('/groups', { params: { query: query(find) }, signal })))
	},
	{ name: 'Site', field: 'site', load: (find, signal) => sites(find, signal, ['field']) },
	{
		// The other end stands in the data center. The one on the way is another question (contract/query.md).
		name: 'Data center',
		field: 'far.site',
		load: (find, signal) => sites(find, signal, ['data-center', 'gateway'])
	},
	{
		name: 'Server',
		field: 'server',
		load: async (find, signal) =>
			plain(
				await answer(api.GET('/enterprise-servers', { params: { query: query(find) }, signal }))
			)
	},
	{
		name: 'Router',
		field: 'router',
		load: async (find, signal) => {
			const page = await answer(api.GET('/routers', { params: { query: query(find) }, signal }));
			return plain(page);
		}
	},
	{
		name: 'Interface',
		field: 'interface',
		load: async (find, signal) => {
			const page = await answer(
				api.GET('/interfaces', { params: { query: { ...query(find), order: 'traffic' } }, signal })
			);
			return {
				options: page.items.map((i) => ({
					id: String(i.id),
					name: `${i.router.name} ${i.name}`,
					...(i.description ? { detail: i.description } : {})
				})),
				total: page.total
			};
		}
	},
	{
		name: 'Label',
		field: 'label',
		load: async (find, signal) =>
			plain(await answer(api.GET('/labels', { params: { query: query(find) }, signal })))
	},
	{
		name: 'Organization',
		field: 'organization',
		load: async (find, signal) =>
			plain(await answer(api.GET('/organizations', { params: { query: query(find) }, signal })))
	}
];
