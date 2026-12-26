/** Listens to GET /live. An event only says that something is new: what is on the page is then asked again. */
import type { QueryClient } from '@tanstack/svelte-query';
import { due } from './ask.ts';

const AGAIN = 30_000;

/** Gives the function that ends it. */
export function listen(client: QueryClient): () => void {
	let source: EventSource | undefined;
	let timer: ReturnType<typeof setTimeout> | undefined;
	/** The end of the newest data. */
	let newest = 0;

	/** A page that nobody looks at asks nothing. It catches up when it is shown. */
	function fresh(): void {
		if (newest === 0 || document.hidden) return;
		void client.invalidateQueries({ predicate: (q) => due(q.queryKey, q.state.data, newest) });
	}
	function heard(e: MessageEvent<string>): void {
		const at = Date.parse((JSON.parse(e.data) as { newest?: string }).newest ?? '');
		if (Number.isNaN(at)) return;
		newest = at;
		fresh();
	}
	function open(): void {
		source = new EventSource('/api/v1/live');
		source.addEventListener('newest', heard);
		source.addEventListener('alerts', () => {
			void client.invalidateQueries({ queryKey: ['status'] });
			void client.invalidateQueries({ queryKey: ['alerts'] });
		});
		source.addEventListener('settings', () => void client.invalidateQueries());
		source.addEventListener('job', () => {
			void client.invalidateQueries({ queryKey: ['jobs'] });
			void client.invalidateQueries({ queryKey: ['exports'] });
		});
		// The browser tries again after a break by itself, but not after an answer such as 429 or 503.
		source.onerror = () => {
			if (source?.readyState !== EventSource.CLOSED) return;
			clearTimeout(timer);
			timer = setTimeout(open, AGAIN);
		};
	}
	document.addEventListener('visibilitychange', fresh);
	open();
	return () => {
		clearTimeout(timer);
		source?.close();
		document.removeEventListener('visibilitychange', fresh);
	};
}
