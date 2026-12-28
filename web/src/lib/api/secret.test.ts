import { beforeEach, expect, test, vi } from 'vitest';
import { follow } from './events.ts';
import { dropSecret, isSecret, keepSecret, signed } from './secret.ts';

beforeEach(() => {
	const kept = new Map<string, string>();
	vi.stubGlobal('localStorage', {
		getItem: (k: string) => kept.get(k) ?? null,
		setItem: (k: string, v: string) => void kept.set(k, v),
		removeItem: (k: string) => void kept.delete(k)
	});
	return () => vi.unstubAllGlobals();
});

test('a request says who asks as long as somebody is signed in', () => {
	expect(signed().has('Authorization')).toBe(false);
	keepSecret('made-up');
	expect(signed(new Headers({ Accept: 'x' })).get('Authorization')).toBe('Bearer made-up');
	dropSecret();
	expect(signed().has('Authorization')).toBe(false);
	expect([{ key: 'flo.session' }, { key: null }, { key: 'flo.theme' }].map(isSecret)).toEqual([
		true,
		true,
		false
	]);
});

const line = (...parts: string[]): Response =>
	new Response(
		new ReadableStream({
			start(to) {
				for (const part of parts) to.enqueue(new TextEncoder().encode(part));
				to.close();
			}
		})
	);

test('events arrive whole, wherever the network cuts them', async () => {
	keepSecret('made-up');
	const text =
		': flo\n\nevent: newest\ndata: {"newest":"é"}\n\n: \n\nevent: alerts\ndata: {"open":2}\n\nevent: job\ndata: {"id"';
	const asked = vi.fn((_: string, init: RequestInit) => {
		expect(new Headers(init.headers).get('Authorization')).toBe('Bearer made-up');
		return Promise.resolve(line(...text));
	});
	vi.stubGlobal('fetch', asked);
	const heard: string[][] = [];
	const opened = vi.fn();
	const end = await follow('/api/v1/live', new AbortController().signal, opened, (...e) =>
		heard.push(e)
	);
	expect(end).toEqual({ refused: false });
	expect(opened).toHaveBeenCalledTimes(1);
	expect(heard).toEqual([
		['newest', '{"newest":"é"}'],
		['alerts', '{"open":2}']
	]);
});

test('a refusal opens nothing', async () => {
	vi.stubGlobal('fetch', () => Promise.resolve(new Response('{}', { status: 401 })));
	const never = vi.fn();
	expect(await follow('/api/v1/live', new AbortController().signal, never, never)).toEqual({
		refused: true
	});
	expect(never).not.toHaveBeenCalled();
});
