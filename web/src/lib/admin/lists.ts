/** Lists of the API: in pages, and as the choices of a form. */
import { createInfiniteQuery, useQueryClient, type InfiniteData } from '@tanstack/svelte-query';
import { answer, api } from '../api/client.ts';
import type { paths } from '../api/schema.d.ts';
import { useGet, type Asked } from '../ask/ask.ts';
import { net } from '../define/ranges.ts';
import { count } from '../format.ts';
import { focus } from '../state/focus.svelte.ts';
import { Order } from './order.svelte.ts';
import type { Choice } from './words.ts';

interface Page<T> {
	items: T[];
	total: number;
	next?: string;
}
export interface List<T> {
	items: T[];
	/** All that match, also those that are not loaded. */
	total: number;
	/** Some of them are not loaded. */
	more?: boolean;
}
export interface Listed<T, O extends string = never> extends Asked<List<T>> {
	/** Missing: the server does not sort this list. */
	readonly by?: Order<O>;
	readonly hasNextPage: boolean;
	readonly isFetchingNextPage: boolean;
	fetchNextPage(): unknown;
}
export interface PageQuery<O extends string = never> {
	limit: number;
	cursor?: string;
	order?: O;
}
/** The orders that a list of the contract takes: OrderOf<'/sites'>. A column has the same name as its ID. */
export type OrderOf<P extends keyof paths> = paths[P] extends {
	get: { parameters: { query?: { order?: infer O } } };
}
	? Extract<O, string>
	: never;
const AT_ONCE = 500;
/** The most that the API gives in one answer, and takes in one change. */
export const MOST = 1000;
/** The most sites that the API takes in these fields. */
export const MOST_SITES = { behind_ids: 8, only_sites: 50 };

/**
 * A list in pages. `first` is the order that it begins with, where the server sorts it: '' is the usual one of the list.
 *
 *     const sites = usePages<Row, OrderOf<'/sites'>>(
 *         () => ['sites', find],
 *         (page, signal) => api.GET('/sites', { params: { query: { ...page, find } }, signal }),
 *         'code'
 *     );
 */
export function usePages<T, O extends string = never>(
	key: () => readonly unknown[],
	get: (
		page: PageQuery<O>,
		signal: AbortSignal
	) => Promise<{ data?: Page<T>; error?: unknown; response: Response }>,
	first?: O | ''
): Listed<T, O> {
	const client = useQueryClient();
	const keyOf = (order: string): unknown[] => [...key(), order, 'pages'];
	const by = first === undefined ? undefined : new Order<O>(first, sortHere);
	const query = createInfiniteQuery(() => {
		const order = by?.now;
		return {
			queryKey: keyOf(order ?? ''),
			queryFn: ({
				pageParam,
				signal
			}: {
				pageParam: string | undefined;
				signal: AbortSignal;
			}): Promise<Page<T>> =>
				answer(
					get(
						{
							limit: AT_ONCE,
							...(pageParam ? { cursor: pageParam } : {}),
							...(order ? { order } : {})
						},
						signal
					)
				),
			initialPageParam: undefined as string | undefined,
			getNextPageParam: (last: Page<T>) => last.next,
			select: (all: { pages: Page<T>[] }): List<T> => ({
				items: all.pages.flatMap((p) => p.items),
				total: all.pages.at(-1)?.total ?? 0,
				more: all.pages.at(-1)?.next !== undefined
			})
		};
	});
	/** A list that is all here answers for the new order too, and the browser sorts it. Nothing is asked. */
	function sortHere(was: string, order: string): void {
		const all = client.getQueryData<InfiniteData<Page<T>>>(keyOf(was));
		if (!all || all.pages.at(-1)?.next !== undefined) return;
		// The answer that is on its way ends with the old order. So the new one asks for it.
		client.setQueryData(keyOf(order), all, query.isFetching ? { updatedAt: 0 } : {});
	}
	// The result changes in place, so a copy of it would stand still.
	return Object.create(query, { by: { value: by } }) as Listed<T, O>;
}

/** What the filter "Show" of a list says: KEEPERS has its words. */
export const shownState = (): 'on' | 'disabled' | 'all' =>
	(focus.option('state') ?? 'on') as 'on' | 'disabled' | 'all';

/** How many rows a person chose for one change, and why it has to wait. */
export const chosenWords = (n: number, one: string): string =>
	n === 0
		? `Choose ${one}s first.`
		: n > MOST
			? `${count(n)} chosen. One change takes ${count(MOST)} at most: choose fewer.`
			: `${count(n)} chosen`;

/** What a form offers for a site, a router or another thing. */
export const useSites = () =>
	useGet(
		() => ['sites', 'choices'],
		(signal) => api.GET('/sites', { params: { query: { limit: MOST } }, signal })
	);
export const useRouters = () =>
	useGet(
		() => ['routers', 'choices'],
		(signal) => api.GET('/routers', { params: { query: { limit: MOST } }, signal })
	);

/** The busiest interfaces that count nowhere. Data quality and Collector health both ask this. */
export const useNoRole = () =>
	useGet(
		() => ['quality', 'no-role'],
		(signal) =>
			api.GET('/interfaces', {
				params: { query: { role: 'not-set', order: 'traffic', limit: 50 } },
				signal
			})
	);

/**
 * The names of things as choices, with a first one for "none". `now` is what is stored. It stays a choice when it is not in
 * the list: it is disabled, or it stands after the first 1,000. Without it the form would show nothing, and lose it.
 */
export function choices<T extends { id: number }>(
	list: { items: readonly T[] } | undefined,
	name: (thing: T) => string,
	none?: string,
	now?: { id: number | null | undefined; name?: string | undefined } | undefined
): Choice[] {
	const all = (list?.items ?? []).map((t) => ({ value: String(t.id), name: name(t) }));
	const lost = now?.id != null && !all.some((c) => c.value === String(now.id));
	return [
		...(none === undefined ? [] : [{ value: '', name: none }]),
		...(lost ? [{ value: String(now.id), name: now.name ?? 'The one that it has now' }] : []),
		...all
	];
}
export const siteName = (s: { code: string; name: string }): string => `${s.code} ${s.name}`;
/** Rows of a list whose things have no ID. Two of them can be the same in every field, and each needs a key of its own. */
export const numbered = <T extends object>(rows: readonly T[]): (T & { n: number })[] =>
	rows.map((row, n) => ({ ...row, n }));
/** An address or a range as a value to sort by. The server sorts them so too. As text, 2001:db8:10:: stands before 2001:db8:a::. */
export function addressOrder(text: string): string {
	const at = net(text);
	return at ? `${at.kind} ${at.first} ${at.bits}` : text;
}
/** The ID that a choice stands for, or null for none. */
export const idOf = (value: string): number | null => (value === '' ? null : Number(value));
