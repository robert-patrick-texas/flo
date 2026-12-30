import { redirect } from '@sveltejs/kit';
import { rooted } from '#lib/root.ts';

/** The page stands under Definitions now. An old bookmark still finds it. */
export const load = ({ url }: { url: URL }): never =>
	redirect(307, rooted('/published-servers') + url.search);
