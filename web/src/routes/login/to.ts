/** Where to go after signing in: a page of flo, and never another site. */
export function pageAfter(to: string | null): string {
	if (!to?.startsWith('/') || /^\/[/\\]/.test(to)) return '/';
	const url = new URL(to, 'http://flo.invalid');
	return url.host === 'flo.invalid' && url.pathname !== '/login' ? url.pathname + url.search : '/';
}
