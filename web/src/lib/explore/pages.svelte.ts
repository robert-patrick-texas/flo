/** More questions than one query: two answers that belong together, and lists that come in pages. */
import { createInfiniteQuery, createQuery } from '@tanstack/svelte-query';
import { answer, api } from '../api/client.ts';
import { onlyAsked, type Answered, type Asked, type Question } from '../ask/ask.ts';
import { byEnd, joined } from './hosts.ts';
import { outsideOf, split } from './networks.ts';

const ask = (body: Question, signal: AbortSignal): Promise<Answered> =>
	answer(api.POST('/query', { body, signal })).then((a) => ({
		...onlyAsked(a, body.direction),
		asked: body
	}));

/**
 * The other end by network. Both answers come together, so that no old one is mixed with a new one. Where `splits` is false
 * it is one plain question.
 */
export const useNetworks = (question: () => Question, splits: () => boolean = () => true) =>
	createQuery(() => {
		const q = question();
		const both = splits();
		return {
			queryKey: ['query', q, both ? 'networks' : 'plain'],
			queryFn: async ({ signal }: { signal: AbortSignal }): Promise<Answered> => {
				if (!both) return ask(q, signal);
				const [places, outside] = await Promise.all([ask(q, signal), ask(outsideOf(q), signal)]);
				return { ...split(places, outside), asked: q };
			}
		};
	});

/** A ranking. One of hosts by their contacts can need a question for each kind of site (hosts.ts). */
export const useEnds = (question: () => Question) =>
	createQuery(() => {
		const q = question();
		return {
			queryKey: ['query', q, 'ends'],
			queryFn: async ({ signal }: { signal: AbortSignal }): Promise<Answered> => {
				const answers = await Promise.all(byEnd(q).map((one) => ask(one, signal)));
				return { ...joined(answers, q.limit ?? 10), asked: q };
			}
		};
	});

/**
 * For a question whose answer is drawn only once another one is here. The library reports no change of what nobody has read
 * yet, so an answer that came first would never show. Call it while the component starts.
 */
export function watch(...questions: Asked<unknown>[]): void {
	for (const q of questions) void [q.data, q.error, q.isPlaceholderData];
}

/** One panel on two questions: it has an answer when both have one, and it fails when one of them does. */
export function together<A, B>(main: Asked<A>, other: Asked<B>): Asked<A> {
	watch(main, other);
	return {
		get data() {
			return other.data === undefined ? undefined : main.data;
		},
		get error() {
			return main.error ?? other.error;
		},
		get isFetching() {
			return main.isFetching || other.isFetching;
		},
		get isPlaceholderData() {
			return main.isPlaceholderData || other.isPlaceholderData;
		},
		refetch() {
			for (const q of [main, other]) if (q.error) q.refetch();
		}
	};
}

/** After this many pages a list ends, and says that a file holds all of it. */
export const MOST_PAGES = 10;

interface Page {
	next?: string;
}
/**
 * A list in pages. It does not follow the clock: rows that move away while someone reads them are worse than rows that are a
 * minute old. The key is one text, so that no part of it looks like a period (ask.ts).
 */
export const usePages = <P extends Page>(
	name: string,
	body: () => object,
	get: (
		cursor: string | undefined,
		signal: AbortSignal
	) => Promise<{ data?: P; error?: unknown; response: Response }>
) =>
	createInfiniteQuery(() => ({
		queryKey: [name, JSON.stringify(body())],
		initialPageParam: undefined as string | undefined,
		queryFn: ({ pageParam, signal }: { pageParam: string | undefined; signal: AbortSignal }) =>
			answer(get(pageParam, signal)),
		getNextPageParam: (last: P, all: P[]) => (all.length < MOST_PAGES ? last.next : undefined)
	}));
