/** A file from the API. A link in the page could not say who asks, so the page takes the file and then gives it to the person. */
import { save } from '../csv.ts';
import { notices } from '../state/notices.svelte.ts';
import { answer, api, ApiProblem } from './client.ts';
import type { paths } from './schema.d.ts';

export async function take(
	asked: Promise<{ data?: Blob; error?: unknown; response: Response }>,
	name: string
): Promise<void> {
	try {
		save(await answer(asked), name);
	} catch (e) {
		if (!(e instanceof ApiProblem)) throw e;
		notices.say(e.message, { bad: true });
	}
}

type Kind = paths['/csv/{kind}']['get']['parameters']['path']['kind'];
/** What flo has of a kind, in the form that an import takes. */
export const saveCsv = (kind: string): Promise<void> =>
	take(
		api.GET('/csv/{kind}', { params: { path: { kind: kind as Kind } }, parseAs: 'blob' }),
		`${kind}.csv`
	);
