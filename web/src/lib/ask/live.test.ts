import { afterEach, expect, test, vi } from 'vitest';
import { QueryClient, QueryObserver } from '@tanstack/svelte-query';

vi.mock('$app/state', () => ({ page: { url: new URL('http://flo.example.com/'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const { listen } = await import('./live.ts');

afterEach(() => vi.unstubAllGlobals());

test('after a break in the line everything is asked again, and at the first opening nothing', () => {
	class Line {
		static CLOSED = 2;
		static last: Line;
		readyState = 1;
		onopen = (): void => undefined;
		onerror = (): void => undefined;
		addEventListener = vi.fn();
		close = vi.fn();
		constructor() {
			Line.last = this;
		}
	}
	vi.stubGlobal('EventSource', Line);
	vi.stubGlobal('document', {
		hidden: false,
		addEventListener: vi.fn(),
		removeEventListener: vi.fn()
	});
	const client = new QueryClient();
	const asked = vi.spyOn(client, 'invalidateQueries');
	const stop = listen(client);
	Line.last.onopen();
	expect(asked).not.toHaveBeenCalled();

	// A restart of flo-api: the browser opens the line again by itself.
	Line.last.readyState = 0;
	Line.last.onerror();
	expect(asked).not.toHaveBeenCalled();
	Line.last.onopen();
	expect(asked.mock.calls).toEqual([[{}]]);
	Line.last.onopen();
	expect(asked).toHaveBeenCalledTimes(1);
	stop();
});

test('when listening is refused, the status is asked anew, also while an older question is on its way', async () => {
	let refuse = (): void => undefined;
	class Refused {
		static CLOSED = 2;
		readyState = 2;
		addEventListener = vi.fn();
		close = vi.fn();
		set onerror(f: () => void) {
			refuse = f;
		}
	}
	vi.stubGlobal('EventSource', Refused);
	vi.stubGlobal('document', {
		...new EventTarget(),
		hidden: false,
		addEventListener: vi.fn(),
		removeEventListener: vi.fn()
	});

	const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
	const answers = [new Promise<string>(() => undefined), Promise.resolve('signed out')];
	const asked = vi.fn(() => answers.shift()!);
	const page = new QueryObserver(client, { queryKey: ['status'], queryFn: asked });
	const leave = page.subscribe(() => undefined);
	const stop = listen(client);
	expect(asked).toHaveBeenCalledTimes(1);

	refuse();
	await vi.waitFor(() => expect(client.getQueryData(['status'])).toBe('signed out'));
	expect(asked).toHaveBeenCalledTimes(2);
	stop();
	leave();
});
