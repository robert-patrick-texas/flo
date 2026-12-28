import { redirect } from '@sveltejs/kit';
import { answer, api } from '#lib/api/client.ts';
import { rooted } from '#lib/root.ts';
import { session } from '#lib/state/session.svelte.ts';

/** flo begins with Explore. An admin of a flo that is not set up begins with Welcome. */
export const load = async ({ url }: { url: URL }): Promise<never> => {
	// The layout asks who is signed in too, but only after this.
	if (!session.ready) await session.start().catch(() => undefined);
	// Who is not signed in comes back here afterward. For everybody but admins there is nothing to set up.
	let start = session.me || session.trouble ? '/explore' : '/login';
	if (session.may('admin')) {
		const found = await answer(api.GET('/welcome')).catch(() => null);
		if (found && !found.demo && found.steps.some((s) => s.state === 'next')) start = '/welcome';
	}
	redirect(307, rooted(start) + url.search);
};
