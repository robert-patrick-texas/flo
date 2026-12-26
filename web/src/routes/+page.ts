import { redirect } from '@sveltejs/kit';

/** flo begins with Explore. */
export const load = ({ url }: { url: URL }): never => redirect(307, '/explore' + url.search);
