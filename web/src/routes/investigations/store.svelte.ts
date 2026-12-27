/** Reading and changing investigations. Every page that shows one asks again after a change. */
import { goto } from '$app/navigation';
import { answer, api, ApiProblem, type Schema } from '#lib/api/client.ts';
import { termsOf } from '#lib/api/parse.ts';
import { useGet } from '#lib/ask/ask.ts';
import { inside } from '#lib/inside.ts';
import { focus } from '#lib/state/focus.svelte.ts';
import { notices } from '#lib/state/notices.svelte.ts';
import { focusOf, partsOf, type Investigation, type Pin } from './pins.ts';

type Input = Schema['InvestigationInput'];

const turn = $state({ n: 0 });

export const useList = (query: () => { find?: string; open?: boolean; limit: number }) =>
	useGet(
		() => ['investigations', 'list', query(), turn.n],
		(signal) => api.GET('/investigations', { params: { query: query() }, signal })
	);
export const useOne = (id: () => number | null) =>
	useGet(
		() => ['investigations', id(), turn.n],
		(signal) => api.GET('/investigations/{id}', { params: { path: { id: id() ?? 0 } }, signal }),
		() => id() !== null
	);

export const inputOf = (x: Investigation, change: Partial<Input> = {}): Input => ({
	title: x.title,
	open: x.open,
	...(x.ticket ? { ticket: x.ticket } : {}),
	...(x.note ? { note: x.note } : {}),
	...change
});

export async function create(body: Input): Promise<Investigation> {
	const made = await answer(api.POST('/investigations', { body }));
	turn.n++;
	return made as Investigation;
}
/** When someone else was faster, the page needs their state for the next try. So it asks again after a change that failed too. */
export async function change(x: Investigation, body: Input): Promise<Investigation> {
	try {
		const saved = await answer(
			api.PUT('/investigations/{id}', {
				params: { path: { id: x.id }, query: { revision: x.revision } },
				body
			})
		);
		return saved as Investigation;
	} finally {
		turn.n++;
	}
}
export async function remove(x: Investigation): Promise<void> {
	try {
		await answer(
			api.DELETE('/investigations/{id}', {
				params: { path: { id: x.id }, query: { revision: x.revision } }
			})
		);
	} finally {
		turn.n++;
	}
}

/** A new pin takes nothing from what someone else changed in the meantime, so it goes to the newest state. */
export async function pin(
	to: Pick<Investigation, 'id' | 'revision'>,
	body: Schema['PinInput']
): Promise<Investigation> {
	const send = (revision: number): Promise<Investigation> =>
		answer(
			api.POST('/investigations/{id}/pins', {
				params: { path: { id: to.id }, query: { revision } },
				body
			})
		);
	try {
		return await send(to.revision);
	} catch (e) {
		if (!(e instanceof ApiProblem) || e.problem.code !== 'wrong_revision') throw e;
		const now = await answer(api.GET('/investigations/{id}', { params: { path: { id: to.id } } }));
		return await send(now.revision);
	} finally {
		turn.n++;
	}
}

/** Opens the page of a chart again: its selection, its choices of how to draw, and its exact time. */
export async function reopen(p: Pin): Promise<void> {
	try {
		const stored = focusOf(p);
		const { path, options, total } = partsOf(p.page);
		const extra = await termsOf(stored.search, 'Open the page and select it there.');
		await goto(focus.hrefOf(inside(path, '/explore'), stored, { extra, options, total }));
	} catch (e) {
		notices.say(e instanceof Error ? e.message : 'The page did not open. Try again.', {
			bad: true
		});
	}
}
