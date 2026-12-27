/**
 * A dashboard has a selection and a period of its own, and it opens with them. A selection that the person brings from another
 * page is stronger. The option `open` in the address says that this is settled: a link that was shared, or a page that is
 * loaded again, then shows what it says.
 */
import { goto } from '$app/navigation';
import { page } from '$app/state';
import { answer, api, ApiProblem, type Schema } from '../api/client.ts';
import { useGet, type Asked } from '../ask/ask.ts';
import { selected } from '../frame/states.ts';
import { focus } from '../state/focus.svelte.ts';
import { sameTime, USUAL, type Choice, type Term } from '../state/terms.ts';

type Focus = Schema['Focus'];
const OPEN = 'open';
/** For a link to a page that shall show what is selected now, and not what the dashboard opens with. */
export const AS_NOW = { [OPEN]: '1' };

/** Nobody has chosen anything yet. */
const untouched = (): boolean =>
	focus.empty &&
	!focus.view.lost &&
	focus.view.part === null &&
	focus.view.direction === 'both' &&
	sameTime(focus.view.whole, USUAL);

/** A stored selection can have text, from a file or from the command line. */
async function typed(text: string | undefined): Promise<Choice[]> {
	if (!text) return [];
	const parsed = await answer(api.POST('/search/parse', { body: { text } }));
	const wrong = parsed.mistakes[0];
	if (wrong)
		throw new ApiProblem({
			code: 'unknown_name',
			status: 422,
			title: wrong.message,
			next: 'An operator can give the dashboard another selection.'
		});
	return parsed.terms.map((term) => ({ term }));
}

/** The address of a dashboard with its own selection. */
export const ownAddress = async (
	path: string,
	own: Focus,
	options: Record<string, string> = {}
): Promise<string> =>
	focus.hrefOf(path, own, { extra: await typed(own.search), options: { ...options, ...AS_NOW } });

/**
 * The first time, what a page opens with goes into the address. The page waits for `settled`, so that its panels ask once.
 * undefined: it is not known yet.
 */
export function useOpening(own: () => Focus | undefined) {
	let failed = $state.raw<Error | null>(null);
	const settled = $derived(focus.option(OPEN) !== null);
	$effect(() => {
		const stored = own();
		if (!stored || settled) return;
		const path = page.url.pathname;
		const options = focus.options();
		/** The person can go to another page while the text is read. */
		let here = true;
		failed = null;
		const to = untouched()
			? ownAddress(path, stored, options)
			: Promise.resolve(focus.href(path, { ...options, ...AS_NOW }));
		to.then(
			(address) => (here ? goto(address, { replace: true }) : undefined),
			(e: Error) => {
				if (here) failed = e;
			}
		);
		return () => {
			here = false;
		};
	});
	return {
		get settled(): boolean {
			return settled;
		},
		get failed(): Error | null {
			return failed;
		}
	};
}

/** The terms of a stored text. They can name a router, so nobody may ask as if there were none. */
export function useTyped(text: () => string) {
	const parsed = useGet(
		() => ['parse', text()],
		(signal) => api.POST('/search/parse', { body: { text: text() }, signal }),
		() => text() !== ''
	);
	const terms = $derived.by((): readonly Term[] | null => {
		if (text() === '') return [];
		return parsed.data && !parsed.isPlaceholderData ? parsed.data.terms : null;
	});
	return {
		/** null: not known, or not known yet. */
		get terms(): readonly Term[] | null {
			return terms;
		},
		get failed(): Asked<unknown> | null {
			return terms === null && parsed.error ? parsed : null;
		}
	};
}

/** What a dashboard opens with, in words. */
export const opensWith = (f: Focus): string =>
	f.search
		? [...(f.selection?.length ? [selected(f.selection)] : []), f.search].join('; ')
		: selected(f.selection);
