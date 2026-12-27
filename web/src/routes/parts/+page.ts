import { error } from '@sveltejs/kit';

/** For the browser tests and for whoever builds a page. In the package it is no page: packaging/build-deb.sh sets this. */
export const load = (): App.PageData => {
	if (import.meta.env.VITE_PACKAGE) error(404);
	return { selection: true };
};
