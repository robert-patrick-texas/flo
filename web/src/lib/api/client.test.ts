import { afterEach, expect, test, vi } from 'vitest';

afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

test('the API hears when nobody has touched the page for a while', async () => {
	vi.useFakeTimers();
	const page = new EventTarget();
	vi.stubGlobal('document', page);
	vi.stubGlobal('localStorage', { getItem: () => null });
	const sent: (string | null)[] = [];
	vi.stubGlobal('fetch', (r: Request) => {
		sent.push(r.headers.get('X-Flo-Unattended'));
		return Promise.resolve(Response.json({}));
	});
	const { api, presence } = await import('./client.ts');
	const ask = () => api.GET('/status', { baseUrl: 'http://flo.example.com' });
	await ask();
	vi.advanceTimersByTime(61_000);
	await ask();
	vi.advanceTimersByTime(61_000);
	await ask();
	presence.stays = true; // a dashboard that stays open
	await ask();
	presence.stays = false;
	await ask();
	page.dispatchEvent(new Event('keydown'));
	await ask();
	expect(sent).toEqual([null, null, '1', null, '1', null]);
});
