/** What the +page.ts of a thing does: it puts the thing into the selection of its page. */
import { error, redirect } from '@sveltejs/kit';
import * as own from '../state/own.ts';
import { held } from './thing.ts';

/** /sites/101 becomes /sites/101?is=site:101. */
export const about =
	(field: string) =>
	({ url, params }: { url: URL; params: { id: string } }): App.PageData => {
		if (!/^[1-9]\d{0,15}$/.test(params.id)) error(404, 'There is no such page.');
		const to = held(url, url.pathname, field, params.id, own.keep, own.find);
		if (to) redirect(307, to);
		return { selection: true, flows: true };
	};
