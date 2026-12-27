import { redirect } from '@sveltejs/kit';
import { answer, api, ApiProblem } from '#lib/api/client.ts';

/** flo begins with Explore. An admin of a flo that is not set up begins with Welcome. */
export const load = async ({ url }: { url: URL }): Promise<never> => {
	let start = '/explore';
	try {
		const { steps, demo } = await answer(api.GET('/welcome'));
		if (!demo && steps.some((s) => s.state === 'next')) start = '/welcome';
	} catch (e) {
		// Who is not signed in comes back here afterward. For everybody but admins there is nothing to set up.
		if (e instanceof ApiProblem && e.problem.status === 401) start = '/login';
	}
	redirect(307, start + url.search);
};
