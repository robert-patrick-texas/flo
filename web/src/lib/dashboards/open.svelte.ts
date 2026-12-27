/**
 * A dashboard has a selection and a period of its own, and it opens with them. A selection that the person brings from another
 * page is stronger. The option `open` in the address says that this is settled: a link that was shared, or a page that is
 * loaded again, then shows what it says.
 */
import { answer, api, ApiProblem, type Schema } from '../api/client.ts';
import { focus } from '../state/focus.svelte.ts';
import { sameTime, USUAL, type Choice } from '../state/terms.ts';

export const OPEN = 'open';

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
	own: Schema['Focus'],
	options: Record<string, string> = {}
): Promise<string> =>
	focus.hrefOf(path, own, { extra: await typed(own.search), options: { ...options, [OPEN]: '1' } });

/** The address of an editor: it begins with the selection of what it changes, unless the person brings another one. */
export const editAddress = (
	path: string,
	own: Schema['Focus'],
	options: Record<string, string> = {}
): string =>
	untouched()
		? focus.hrefOf(path, own, { options: { ...options, [OPEN]: '1' } })
		: focus.href(path, options);

/** null: the address already says what to show. */
export async function firstAddress(path: string, own: Schema['Focus']): Promise<string | null> {
	if (focus.option(OPEN) !== null) return null;
	const options = focus.options();
	return untouched()
		? ownAddress(path, own, options)
		: focus.href(path, { ...options, [OPEN]: '1' });
}
