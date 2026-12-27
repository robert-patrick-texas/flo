/** Lists of the API: in pages, and as the choices of a form. */
import { createInfiniteQuery } from '@tanstack/svelte-query';
import { answer, api } from '../api/client.ts';
import { useGet, type Asked } from '../ask/ask.ts';
import { count } from '../format.ts';
import { focus } from '../state/focus.svelte.ts';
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
}
export interface Listed<T> extends Asked<List<T>> {
	readonly hasNextPage: boolean;
	readonly isFetchingNextPage: boolean;
	fetchNextPage(): unknown;
}
export interface PageQuery {
	limit: number;
	cursor?: string;
}
const AT_ONCE = 500;
/** The most that the API gives in one answer, and takes in one change. */
export const MOST = 1000;

/** usePages(() => ['routers', find], (page, signal) => api.GET('/routers', { params: { query: { ...page, find } }, signal })) */
export const usePages = <T>(
	key: () => readonly unknown[],
	get: (
		page: PageQuery,
		signal: AbortSignal
	) => Promise<{ data?: Page<T>; error?: unknown; response: Response }>
): Listed<T> =>
	createInfiniteQuery(() => ({
		queryKey: [...key(), 'pages'],
		queryFn: ({
			pageParam,
			signal
		}: {
			pageParam: string | undefined;
			signal: AbortSignal;
		}): Promise<Page<T>> =>
			answer(get({ limit: AT_ONCE, ...(pageParam ? { cursor: pageParam } : {}) }, signal)),
		initialPageParam: undefined as string | undefined,
		getNextPageParam: (last: Page<T>) => last.next,
		select: (all: { pages: Page<T>[] }): List<T> => ({
			items: all.pages.flatMap((p) => p.items),
			total: all.pages.at(-1)?.total ?? 0
		})
	}));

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
/** The ID that a choice stands for, or null for none. */
export const idOf = (value: string): number | null => (value === '' ? null : Number(value));
