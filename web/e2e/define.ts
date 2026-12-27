/** What the tests of the definition pages share: the open form, and answers that differ from those of the mock API. */
import type { Page, Route } from '@playwright/test';

export type Json = Record<string, unknown>;
export const form = (page: Page) => page.getByRole('complementary');
export const button = (page: Page, name: string) =>
	form(page).getByRole('button', { name, exact: true });

/** Changes one answer on its way to the page. */
export const alter = <T extends object>(
	page: Page,
	path: string | RegExp,
	change: (json: T, route: Route) => object,
	method = 'GET'
) =>
	page.route(path, async (route) => {
		if (route.request().method() !== method) return route.fallback();
		const response = await route.fetch();
		await route.fulfill({ response, json: change((await response.json()) as T, route) });
	});
/** Changes what is in a list, such as "labels". */
export const list = (page: Page, path: string, items: (all: Json[]) => Json[]) =>
	alter<{ items: Json[] }>(page, new RegExp(`/api/v1/${path}(\\?|$)`), (json) => {
		const changed = items(json.items);
		return { ...json, items: changed, total: changed.length };
	});
export const problem = (route: Route, status: number, json: object) =>
	route.fulfill({
		status,
		contentType: 'application/problem+json',
		body: JSON.stringify({ status, title: 'It did not work.', next: 'Look again.', ...json })
	});
