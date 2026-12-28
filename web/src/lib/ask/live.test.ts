import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { QueryClient, QueryObserver } from '@tanstack/svelte-query';

vi.mock('$app/state', () => ({ page: { url: new URL('http://flo.example.com/'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const { listen } = await import('./live.ts');

beforeEach(() => {
	vi.useFakeTimers();
	vi.stubGlobal('localStorage', { getItem: () => 'made-up' });
	vi.stubGlobal('document', {
		hidden: false,
		addEventListener: vi.fn(),
		removeEventListener: vi.fn()
	});
});
afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

test('after a break in the line everything is asked again, and at the first opening nothing', async () => {
	const lines: ReadableStreamDefaultController[] = [];
	const asked = vi.fn(() =>
		Promise.resolve(new Response(new ReadableStream({ start: (line) => void lines.push(line) })))
	);
	vi.stubGlobal('fetch', asked);
	const client = new QueryClient();
	const again = vi.spyOn(client, 'invalidateQueries');
	const stop = listen(client);
	await vi.advanceTimersByTimeAsync(10_000);
	expect(asked).toHaveBeenCalledTimes(1);
	expect(again).not.toHaveBeenCalled();

	lines[0]!.close(); // a restart of flo-api
	await vi.advanceTimersByTimeAsync(2000);
	expect(again).not.toHaveBeenCalled();
	await vi.advanceTimersByTimeAsync(2000);
	expect(asked).toHaveBeenCalledTimes(2);
	expect(again.mock.calls).toEqual([[{}]]);

	asked.mockRejectedValueOnce(new TypeError('network')); // and the next time it is away for longer
	lines[1]!.error(new TypeError('network'));
	await vi.advanceTimersByTimeAsync(7000);
	expect(asked).toHaveBeenCalledTimes(4);
	expect(again).toHaveBeenCalledTimes(2);

	stop();
	await vi.advanceTimersByTimeAsync(60_000);
	expect(asked).toHaveBeenCalledTimes(4);
});

test('when listening is refused, the status is asked anew, also while an older question is on its way', async () => {
	const refused = vi.fn(() => Promise.resolve(new Response('{}', { status: 401 })));
	vi.stubGlobal('fetch', refused);
	const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
	const answers = [new Promise<string>(() => undefined), Promise.resolve('signed out')];
	const asked = vi.fn(() => answers.shift()!);
	const page = new QueryObserver(client, { queryKey: ['status'], queryFn: asked });
	const leave = page.subscribe(() => undefined);
	const stop = listen(client);
	expect(asked).toHaveBeenCalledTimes(1);

	await vi.advanceTimersByTimeAsync(100);
	expect(client.getQueryData(['status'])).toBe('signed out');
	expect(asked).toHaveBeenCalledTimes(2);
	await vi.advanceTimersByTimeAsync(20_000);
	expect(refused).toHaveBeenCalledTimes(1); // not again and again
	stop();
	leave();
});
