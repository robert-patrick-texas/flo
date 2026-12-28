/**
 * A dashboard has a selection and a period of its own, and it opens with them. A selection that the person brings from another
 * page is stronger. The option `open` in the address says that this is settled: a link that was shared, or a page that is
 * loaded again, then shows what it says.
 */
import { goto } from '$app/navigation';
import { page } from '$app/state';
import { api, type Schema } from '../api/client.ts';
import { termsOf } from '../api/parse.ts';
import { useGet, type Asked } from '../ask/ask.ts';
import { selected } from '../frame/states.ts';
import { pathIn } from '../root.ts';
import { focus } from '../state/focus.svelte.ts';
import { sameTime, USUAL, type Term } from '../state/terms.ts';

type Focus = Schema['Focus'];
const OPEN = 'open';
/** For a link to a page that shall show what is selected now, and not what the dashboard opens with. */
export const AS_NOW = { [OPEN]: '1' } as const;

/** Nobody has chosen anything yet. */
const untouched = (): boolean =>
	focus.empty &&
	!focus.view.lost &&
	focus.view.part === null &&
	focus.view.direction === 'both' &&
	sameTime(focus.view.whole, USUAL);

/** The address of a dashboard with its own selection. */
export const ownAddress = async (
	path: string,
	own: Focus,
	options: Record<string, string> = {}
): Promise<string> =>
	focus.hrefOf(path, own, {
		extra: await termsOf(own.search, 'An operator can give the dashboard another selection.'),
		options: { ...AS_NOW, ...options }
	});

/**
 * The first time, what a page opens with goes into the address. The page waits for `settled`, so that its panels ask once.
 * undefined: it is not known yet.
 *
 * A page that stays open for months gives the `revision` too. `open` then holds the one that the address is from, and the page
 * opens again with a newer one. What a person chose has `open=1`, and stays.
 */
export function useOpening(own: () => Focus | undefined, revision?: () => number | undefined) {
	let failed = $state.raw<Error | null>(null);
	let tries = $state(0);
	const mark = $derived(focus.option(OPEN));
	const fresh = $derived(revision ? `r${revision() ?? ''}` : AS_NOW[OPEN]);
	const settled = $derived(
		mark === fresh || (mark !== null && !(revision && mark.startsWith('r')))
	);
	$effect(() => {
		const stored = own();
		if (!stored || settled) return;
		void tries;
		const path = pathIn(page.url.pathname);
		const options = focus.options();
		/** The person can go to another page while the text is read. */
		let here = true;
		failed = null;
		const to =
			mark !== null || untouched()
				? ownAddress(path, stored, { ...options, [OPEN]: fresh })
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
		},
		again: (): void => void tries++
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
