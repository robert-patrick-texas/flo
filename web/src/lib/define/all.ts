/** The whole of a list. The definitions are few, so a page has all of them at once: finding and sorting then ask nothing. */
import { api, type Schema } from '../api/client.ts';

export type Reply<T> = Promise<{ data?: T; error?: unknown; response: Response }>;
export interface Page<T> {
	items: T[];
	total: number;
	next?: string;
}
export interface All<T> extends Page<T> {
	/** The list is longer than a page of flo reads. */
	cut: boolean;
}
export const PAGE = 1000;
const MOST_PAGES = 10;

/** Asks page after page. A thing that moved to the next page meanwhile comes once. One page that fails fails all. */
export async function everyPage<T extends { id: number }>(
	get: (cursor: { cursor?: string }) => Reply<Page<T>>
): Reply<All<T>> {
	const found = new Map<number, T>();
	let cursor: { cursor?: string } = {};
	for (let i = 1; ; i++) {
		const { data, error, response } = await get(cursor);
		if (!data) return { error, response };
		for (const thing of data.items) found.set(thing.id, thing);
		const { next, total } = data;
		if (next === undefined || i === MOST_PAGES)
			return { data: { items: [...found.values()], total, cut: next !== undefined }, response };
		cursor = { cursor: next };
	}
}

export const allSites = (signal: AbortSignal): Reply<All<Schema['Site']>> =>
	everyPage((cursor) =>
		api.GET('/sites', { params: { query: { state: 'all', limit: PAGE, ...cursor } }, signal })
	);
export const allProviders = (signal: AbortSignal): Reply<Schema['ProviderList']> =>
	api.GET('/providers', { signal });
