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
import { day } from '../time.ts';

export type Question = Schema['Query'];
export type Answer = Schema['Answer'];
/**
 * An answer with its question. While the next answer is on its way the old one stays on the page, so only this says which
 * traffic and which period the numbers are about.
 */
export type Answered = Answer & { asked: Question };
/** When an answer came, by the clock of the browser: its age grows from there. */
export type Dated = Answered & { came: number };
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
				placeholderData: keepPreviousData,
				// Else the library is silent about a property that nobody has read yet. A page that reads one answer only after
				// another one is there would then never show it.
				notifyOnChangeProps: 'all'
			},
			mutations: { retry: false }
		}
	});
}

/**
 * A question about one direction has an answer about one. The other is then undefined: it was not asked for, and that is
 * something else than null, no data.
 */
export function onlyAsked(a: Answer, direction: Question['direction']): Answer {
	if (!direction || direction === 'both') return a;
	const gone =
		direction === 'in'
			? { out: undefined, points_out: undefined, before_out: undefined }
			: { in: undefined, points_in: undefined, before_in: undefined };
	const cut = (row: Schema['Row']): Schema['Row'] =>
		({ ...row, ...gone }) as unknown as Schema['Row'];
	return {
		...a,
		total: cut(a.total),
		rows: a.rows.map(cut),
		rest: { ...a.rest, row: cut(a.rest.row) }
	};
}

type Part = Omit<Partial<Question>, 'selection' | 'search'> & Pick<Question, 'kind'>;

/**
 * A question about the current selection. `about` is the field that the chart itself shows and lets people choose: the
 * chart keeps all its values but those that were excluded. The view follows the selection (view.ts).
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
			queryFn: ({ signal }: { signal: AbortSignal }): Promise<Dated> =>
				body
					? answer(api.POST('/query', { body, signal })).then((a) => ({
							...onlyAsked(a, body.direction),
							asked: body,
							came: Date.now()
						}))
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

const timeOf = (key: readonly unknown[]): Schema['TimeRange'] | undefined =>
	key.map((k) => (k as { time?: Schema['TimeRange'] } | null | undefined)?.time).find(Boolean);

/** Whether an answer ends with the newest data: some part of its key has a period that follows the clock. */
export function moves(key: readonly unknown[]): boolean {
	if (key[0] === 'status') return true;
	const time = timeOf(key);
	return time !== undefined && !(time.from && time.to) && time.preset !== 'yesterday';
}

/** The newest two minutes are never full, so an answer ends before them (contract/query.md). */
export const SETTLED = 120_000;
/** An answer by the hour is asked again more often than that, so that its age stays small. */
const OFTEN = 300;

/**
 * Whether new data gives an answer a new point. Data arrives every few seconds, and a page with twelve charts for 25 people
 * would ask the database without a pause.
 */
export function due(key: readonly unknown[], data: unknown, newest: number): boolean {
	const info = (data as { info?: Schema['Info'] } | undefined)?.info;
	// Yesterday ends at midnight, and it is another day only after the next one.
	if (timeOf(key)?.preset === 'yesterday')
		return info !== undefined && day(newest - SETTLED) !== day(Date.parse(info.to));
	if (!moves(key)) return false;
	if (!info) return true;
	const step = Math.min(info.step ?? 60, OFTEN) * 1000;
	return newest - SETTLED - Date.parse(info.to) >= step;
}
