/**
 * Who this browser is signed in as. flo sets no cookie: the browser keeps the secret of the session, and a page of flo sends it with
 * each request. So no other site can make a browser act on flo. All tabs share it, and it outlasts a restart of the browser: a
 * wall screen needs that. The server ends the session.
 */
const PLACE = 'flo.session';

export const keepSecret = (secret: string): void => localStorage.setItem(PLACE, secret);
export const dropSecret = (): void => localStorage.removeItem(PLACE);

/** Says who asks, in the headers of a request. */
export function signed(headers = new Headers()): Headers {
	const secret = localStorage.getItem(PLACE);
	if (secret) headers.set('Authorization', `Bearer ${secret}`);
	return headers;
}

/** Whether another tab signed in or out. null: it took everything away. */
export const isSecret = (e: Pick<StorageEvent, 'key'>): boolean =>
	e.key === PLACE || e.key === null;
