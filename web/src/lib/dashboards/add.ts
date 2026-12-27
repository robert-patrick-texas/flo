/** "Add to dashboard", in the menu of every chart. Importing this file puts it there. */
import { mount, unmount } from 'svelte';
import { ACTIONS } from '../frame/actions.ts';
import { focus } from '../state/focus.svelte.ts';

const NAME = 'Add to dashboard';

// While someone works on this file, the page loads it again.
if (!ACTIONS.some((a) => a.name === NAME))
	ACTIONS.push({
		name: NAME,
		role: 'operator',
		// The window loads when someone opens it: each page has this file, and few people need the rest.
		run: async ({ title, question }) => {
			const { default: AddPanel } = await import('./AddPanel.svelte');
			const box = mount(AddPanel, {
				target: document.body,
				props: { title, question, page: focus.terms, onclose: () => void unmount(box) }
			});
		}
	});
