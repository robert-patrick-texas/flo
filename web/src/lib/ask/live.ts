/** Listens to GET /live. An event only says that something is new: what is on the page is then asked again. */
import type { QueryClient } from '@tanstack/svelte-query';
import { follow } from '../api/events.ts';
import { due } from './ask.ts';

/** After a break, and after a refusal such as 429 or 503. */
const SOON = 3000;
const AGAIN = 30_000;
const ALL = '';

/** Gives the function that ends it. */
export function listen(client: QueryClient): () => void {
	const end = new AbortController();
	let timer: ReturnType<typeof setTimeout> | undefined;
	/** The end of the newest data. */
	let newest = 0;
	/** The line broke. An event that came in the meantime is lost: the API does not send it again. */
	let cut = false;

	/** What became old while nobody looked: the first part of a key, or ALL. */
	const missed = new Set<string>();

	/** A page that nobody looks at asks nothing. It catches up when it is shown. */
	function again(...names: string[]): void {
		for (const name of names) missed.add(name);
		if (document.hidden) return;
		for (const name of missed)
			void client.invalidateQueries(name === ALL ? {} : { queryKey: [name] });
		missed.clear();
	}
	function fresh(): void {
		if (newest === 0 || document.hidden) return;
		// This comes every few seconds. A question that is on its way goes on: a slow one, stopped each time, would never have an answer.
		void client.invalidateQueries(
			{ predicate: (q) => due(q.queryKey, q.state.data, newest) },
			{ cancelRefetch: false }
		);
	}
	const shown = (): void => (again(), fresh());
	function heard(event: string, data: string): void {
		if (event === 'alerts') again('status', 'alerts');
		else if (event === 'settings') again(ALL);
		else if (event === 'job') again('jobs', 'exports');
		else if (event === 'newest') {
			const at = Date.parse((JSON.parse(data) as { newest?: string }).newest ?? '');
			if (Number.isNaN(at)) return;
			newest = at;
			fresh();
		}
	}
	function opened(): void {
		if (cut) again(ALL);
		cut = false;
	}
	async function open(): Promise<void> {
		const { refused } = await follow('/api/v1/live', end.signal, opened, heard).catch(() => ({
			refused: false // the line broke, or the server is away
		}));
		if (end.signal.aborted) return;
		cut = true;
		timer = setTimeout(() => void open(), refused ? AGAIN : SOON);
		if (!refused) return;
		// When the session has ended, the answer to this question says so, and leads to signing in. A question that is on its way was
		// asked before that, so its answer would not say it.
		await client.cancelQueries({ queryKey: ['status'] });
		again('status');
	}
	document.addEventListener('visibilitychange', shown);
	void open();
	return () => {
		clearTimeout(timer);
		end.abort();
		document.removeEventListener('visibilitychange', shown);
	};
}
