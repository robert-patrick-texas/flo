/** A page of flo from an address that came from outside, such as the one to open after signing in. Never another site. */
export function inside(to: string | null, otherwise = '/'): string {
	const url = to?.startsWith('/') ? URL.parse(to, 'http://flo.invalid') : null;
	if (!url) return otherwise;
	const own = url.host === 'flo.invalid' && !url.pathname.startsWith('//');
	return own && url.pathname !== '/login' ? url.pathname + url.search : otherwise;
}
