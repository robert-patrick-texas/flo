/**
 * Questions to the API that a page keeps up to date. While a new answer is on its way the old one stays, dimmed. Nothing is
 * asked again by itself after a failure (contract/query.md): the panel offers "Try again".
 *
 *     const apps = useAnswer(() => chart({ group_by: ['app'], kind: 'series' }));
 */
import { createQuery, keepPreviousData, QueryCache, QueryClient } from '@tanstack/svelte-query';
import { answer, api, ApiProblem, type Schema } from '../api/client.ts';
import { viewFor } from '../api/view.ts';
import { focus } from '../state/focus.svelte.ts';

export type Question = Schema['Query'];
export type Answer = Schema['Answer'];
/** What a panel needs to know about a question. Every result of createQuery fits. */
export interface Asked<T> {
	readonly data: T | undefined;
	readonly error: Error | null;
	readonly isFetching: boolean;
	readonly isPlaceholderData: boolean;
	refetch(): unknown;
}

export function newClient(onSignedOut: () => void): QueryClient {
	return new QueryClient({
		queryCache: new QueryCache({
			onError: (e) => {
				if (e instanceof ApiProblem && e.problem.status === 401) onSignedOut();
			}
		}),
		defaultOptions: {
			queries: {
				retry: false,
				staleTime: 30_000,
				gcTime: 300_000,
				refetchOnWindowFocus: false,
				placeholderData: keepPreviousData
			},
			mutations: { retry: false }
		}
	});
}

type Part = Omit<Partial<Question>, 'selection' | 'search'> & Pick<Question, 'kind'>;

/**
 * A question about the current selection. `about` is the field that the chart itself shows and lets people choose: the
 * chart keeps all its values. The view follows the selection (view.ts).
 */
export function chart(part: Part, about?: string): Question {
	const base = focus.ask(about);
	return {
		measure: 'bits_per_second',
		...base,
		...part,
		view: viewFor(part.view ?? 'counted', base.selection ?? [])
	};
}

/** null: nothing to ask yet. */
export const useAnswer = (question: () => Question | null) =>
	createQuery(() => {
		const body = question();
		return {
			queryKey: ['query', body],
			enabled: body !== null,
			queryFn: ({ signal }: { signal: AbortSignal }): Promise<Answer> =>
				body
					? answer(api.POST('/query', { body, signal }))
					: Promise.reject(new Error('no question'))
		};
	});

/** Any other route: useGet(() => ['sites', find], (signal) => api.GET('/sites', { signal })). */
export const useGet = <T>(
	key: () => readonly unknown[],
	get: (signal: AbortSignal) => Promise<{ data?: T; error?: unknown; response: Response }>,
	when: () => boolean = () => true
) =>
	createQuery(() => ({
		queryKey: key(),
		enabled: when(),
		queryFn: ({ signal }: { signal: AbortSignal }): Promise<T> => answer(get(signal))
	}));

/** The short facts of the header: the number of open alerts, what is wrong now. */
export const useStatus = () =>
	useGet(
		() => ['status'],
		(signal) => api.GET('/status', { signal })
	);

/** Whether an answer changes as time passes. */
export function moves(key: readonly unknown[]): boolean {
	if (key[0] === 'status') return true;
	const time = (key[1] as { time?: Schema['TimeRange'] } | null | undefined)?.time;
	return time !== undefined && !(time.from && time.to) && time.preset !== 'yesterday';
}
