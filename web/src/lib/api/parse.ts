/** The terms of a search text that is stored: in a link, in a dashboard. `next` says what to do when it has a mistake. */
import type { Choice } from '../state/terms.ts';
import { answer, api, ApiProblem } from './client.ts';

export async function termsOf(text: string | undefined, next: string): Promise<Choice[]> {
	if (!text) return [];
	const parsed = await answer(api.POST('/search/parse', { body: { text } }));
	const wrong = parsed.mistakes[0];
	if (wrong)
		throw new ApiProblem({ code: 'unknown_name', status: 422, title: wrong.message, next });
	return parsed.terms.map((term) => ({ term }));
}
