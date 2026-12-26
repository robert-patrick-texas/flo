/** A page of flo from an address that came from outside, such as the one to open after signing in. Never another site. */
export function inside(to: string | null, otherwise = '/'): string {
	if (!to?.startsWith('/')) return otherwise;
	const url = new URL(to, 'http://flo.invalid');
	const own = url.host === 'flo.invalid' && !url.pathname.startsWith('//');
	return own && url.pathname !== '/login' ? url.pathname + url.search : otherwise;
}
