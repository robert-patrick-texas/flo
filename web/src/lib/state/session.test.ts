import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { api } from '../api/client.ts';
import { learn, nameOf } from './names.svelte.ts';
import * as own from './own.ts';
import { session } from './session.svelte.ts';

const me = (id: number) => ({ id, sign_in: `person-${id}`, role: 'operator' }) as never;
const host = [{ term: { field: 'host', values: ['192.0.2.77'] } }];
const says = (status: number) =>
	vi.spyOn(api, 'DELETE').mockResolvedValue({
		error: { status, title: 'No.', next: '' },
		response: new Response(null, { status })
	} as never);
const dropped = vi.fn();
beforeEach(() => void vi.stubGlobal('localStorage', { removeItem: dropped }));
afterEach(() => {
	vi.restoreAllMocks();
	vi.unstubAllGlobals();
	dropped.mockReset();
});

test('signing out works when the session has already ended, and nothing stays', async () => {
	session.enter(me(100));
	const key = own.keep(host);
	learn('host', '192.0.2.77', 's01-ws-149');
	says(401);
	await session.signOut();
	expect(session.me).toBeNull();
	expect(dropped).toHaveBeenCalledWith('flo.session');
	expect(own.find(key)).toBeNull();
	expect(nameOf('host', '192.0.2.77')).toBe('192.0.2.77');
});

test('a sign-out that failed says so, and the person is still here', async () => {
	session.enter(me(100));
	says(503);
	await expect(session.signOut()).rejects.toThrow('No.');
	expect(dropped).not.toHaveBeenCalled();
	expect(session.me).not.toBeNull();
});

test('after a session that ended, the same person finds the selection and another one does not', () => {
	session.enter(me(100));
	const key = own.keep(host);
	session.leave();
	session.enter(me(100));
	expect(own.find(key)).toEqual(host);
	session.leave();
	session.enter(me(101));
	expect(own.find(key)).toBeNull();
});
