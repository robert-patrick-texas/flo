/**
 * The one way to the API. Paths, fields and answers have the types of the contract, so a page that asks for
 * something wrong does not build. An answer that is not a success becomes an ApiProblem.
 *
 *     const page = await answer(api.GET('/sites', { params: { query: { limit: 50 } } }));
 */
import createClient from 'openapi-fetch';
import { rooted } from '../root.ts';
import type { components, paths } from './schema.d.ts';

/** The types of the contract by name: Schema['Site'], Schema['Query']. */
export type Schema = components['schemas'];

/** What went wrong, in the words of the API. */
export class ApiProblem extends Error {
	readonly problem: Schema['Problem'];

	constructor(problem: Schema['Problem']) {
		super(`${problem.title} ${problem.next}`);
		this.problem = problem;
	}
}

let csrf = '';

/** The token comes with GET or POST /session. Each change sends it. */
export function setCsrfToken(token: string): void {
	csrf = token;
}

/**
 * A page that stands open asks for new data by itself, each minute or so. When nobody has touched it for longer, the API hears
 * that, so that the session of a desk that somebody left ends.
 */
const THERE = 120_000;
let touched = Date.now();
if (typeof document !== 'undefined')
	for (const kind of ['pointerdown', 'pointermove', 'keydown', 'wheel'])
		document.addEventListener(kind, () => (touched = Date.now()), { capture: true, passive: true });

export const api = createClient<paths>({ baseUrl: rooted('/api/v1'), credentials: 'same-origin' });
api.use({
	onRequest({ request }) {
		if (Date.now() - touched > THERE) request.headers.set('X-Flo-Unattended', '1');
		if (request.method !== 'GET' && csrf !== '') request.headers.set('X-CSRF-Token', csrf);
		return request;
	}
});

const AWAY: Schema['Problem'] = {
	code: 'away',
	status: 0,
	title: 'flo does not answer.',
	next: 'Look at your network, then try again.'
};

/** Waits for a request. Gives its answer, or throws an ApiProblem. */
export async function answer<T>(
	asked: Promise<{ data?: T; error?: unknown; response: Response }>
): Promise<T> {
	const result = await asked.catch(() => null);
	if (result === null) throw new ApiProblem(AWAY);
	if (result.response.ok) return result.data as T;
	const problem = result.error as Partial<Schema['Problem']> | undefined;
	throw new ApiProblem({
		...AWAY,
		code: 'failed',
		status: result.response.status,
		title: 'flo could not answer.',
		next: 'Try again.',
		...problem
	});
}
