/**
 * Reads server-sent events. EventSource of the browser cannot: it sends no header, so it could not say who asks. Ends when the line
 * ends, and throws when it breaks. An answer that is no line is given back: the caller knows what to do with a refusal.
 */
import { rooted } from '../root.ts';
import { signed } from './secret.ts';

export async function follow(
	path: string,
	signal: AbortSignal,
	opened: () => void,
	heard: (event: string, data: string) => void
): Promise<{ refused: boolean }> {
	const headers = signed(new Headers({ Accept: 'text/event-stream' }));
	const { ok, body } = await fetch(rooted(path), { headers, signal, cache: 'no-store' });
	if (!ok || !body) return { refused: true };
	opened();
	let rest = '';
	const reader = body.pipeThrough(new TextDecoderStream()).getReader();
	for (;;) {
		const { done, value } = await reader.read();
		if (done) return { refused: false };
		const blocks = (rest + value).split('\n\n');
		rest = blocks.pop() ?? '';
		for (const block of blocks) {
			const of = (name: string): string | undefined =>
				block
					.split('\n')
					.find((line) => line.startsWith(`${name}: `))
					?.slice(name.length + 2);
			const event = of('event');
			if (event) heard(event, of('data') ?? '');
		}
	}
}
