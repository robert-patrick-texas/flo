import { redirect } from '@sveltejs/kit';
import { rooted } from '#lib/root.ts';

/** A public address belongs to a server now. An old bookmark still finds them. */
export const load = ({ url }: { url: URL }): never =>
	redirect(307, rooted('/enterprise-servers') + url.search);
