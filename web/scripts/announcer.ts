/**
 * SvelteKit writes a style attribute on the hidden element that reads page titles aloud. The content
 * policy of flo refuses style attributes, so this takes it out, and look.css hides the element by its ID.
 * When SvelteKit changes that element, the build stops here and a person looks.
 */
import type { Plugin } from 'vite';

const ROOT = /@sveltejs[\\/]kit[\\/]src[\\/]runtime[\\/]components[\\/]root\.svelte$/;
const STYLE = /(id="svelte-announcer"[^>]*?)\s+style="[^"]*"/;

export function announcerWithoutStyle(): Plugin {
	return {
		name: 'flo-announcer',
		enforce: 'pre',
		transform(code: string, id: string) {
			if (!ROOT.test(id.split('?')[0] ?? id)) return null;
			if (!STYLE.test(code))
				throw new Error('SvelteKit changed its announcer: look at web/scripts/announcer.ts');
			return { code: code.replace(STYLE, '$1'), map: null };
		}
	};
}
