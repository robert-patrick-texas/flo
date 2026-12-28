/** Listens to GET /live. An event only says that something is new: what is on the page is then asked again. */
import type { QueryClient } from '@tanstack/svelte-query';
import { rooted } from '../root.ts';
import { due } from './ask.ts';

const AGAIN = 30_000;
const ALL = '';

/** Gives the function that ends it. */
export function listen(client: QueryClient): () => void {
	let source: EventSource | undefined;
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
		void client.invalidateQueries({ predicate: (q) => due(q.queryKey, q.state.data, newest) });
	}
	const shown = (): void => (again(), fresh());
	function heard(e: MessageEvent<string>): void {
		const at = Date.parse((JSON.parse(e.data) as { newest?: string }).newest ?? '');
		if (Number.isNaN(at)) return;
		newest = at;
		fresh();
	}
	function open(): void {
		source = new EventSource(rooted('/api/v1/live'));
		source.addEventListener('newest', heard);
		source.addEventListener('alerts', () => again('status', 'alerts'));
		source.addEventListener('settings', () => again(ALL));
		source.addEventListener('job', () => again('jobs', 'exports'));
		source.onopen = () => {
			if (cut) again(ALL);
			cut = false;
		};
		// The browser tries again after a break by itself, but not after an answer such as 429 or 503.
		source.onerror = () => {
			cut = true;
			if (source?.readyState !== EventSource.CLOSED) return;
			// It does not say why. When the session has ended, the answer to this one does, and leads to signing in. A question
			// that is on its way was asked before that, so its answer would not say it.
			void client.cancelQueries({ queryKey: ['status'] }).then(() => again('status'));
			clearTimeout(timer);
			timer = setTimeout(open, AGAIN);
		};
	}
	document.addEventListener('visibilitychange', shown);
	open();
	return () => {
		clearTimeout(timer);
		source?.close();
		document.removeEventListener('visibilitychange', shown);
	};
}
