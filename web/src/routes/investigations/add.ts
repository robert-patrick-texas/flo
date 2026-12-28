/** "Pin to an investigation", in the menu of every chart. Importing this file puts it there. */
import { page } from '$app/state';
import { mount, unmount } from 'svelte';
import type { Schema } from '#lib/api/client.ts';
import { ACTIONS, OTHER, PIN } from '#lib/frame/actions.ts';
import { pathIn } from '#lib/root.ts';
import { focus } from '#lib/state/focus.svelte.ts';
import { exact, looksOf, pageOf, pinOf } from './pins.ts';

export type Draft = Omit<Schema['PinInput'], 'note' | 'page' | 'focus'>;

/**
 * Opens the window that pins a chart. A page with a chart that another route answers calls it itself:
 *
 *     pinChart({ title: 'Fullest circuits', visual: 'table', source: 'listCircuitUse', ask: focus.ask() })
 *
 * `looks` are the ways to draw it, for a choice.
 */
export const pinChart = (
	chart: Draft,
	looks: readonly { id: string; name: string }[] = []
): Promise<void> =>
	ask(
		{
			...chart,
			page: pageOf(pathIn(page.url.pathname), focus.options(), focus.view.direction === 'total'),
			focus: focus.ask()
		},
		looks
	);

async function ask(
	draft: Omit<Schema['PinInput'], 'note'>,
	looks: readonly { id: string; name: string }[]
): Promise<void> {
	// The window loads when someone opens it: each page has this file, and few people need the rest.
	const { default: AddPin } = await import('./AddPin.svelte');
	const box = mount(AddPin, {
		target: document.body,
		props: { draft, looks, onclose: () => void unmount(box) }
	});
}

OTHER.pin = pinChart;
// While someone works on this file, the page loads it again.
if (!ACTIONS.some((a) => a.name === PIN))
	ACTIONS.push({
		name: PIN,
		role: 'operator',
		run: ({ title, question, info }) => {
			const looks = looksOf(question);
			const first = pinOf.get(question);
			if (first) {
				const { visual, page, source, ask: asked, focus: had } = first;
				const again = { title, visual, page, source, ask: asked, ...(had ? { focus: had } : {}) };
				// A list of pairs has no other look.
				return ask(again, looks.some((l) => l.id === visual) ? looks : []);
			}
			return pinChart(
				{
					title,
					visual: looks[0]?.id ?? 'table',
					source: 'query',
					ask: { ...exact(question, info) }
				},
				looks
			);
		}
	});
