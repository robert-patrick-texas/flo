/** What the tests of long lists share: an API with many circuits, and the table of them. */
import type { Page } from '@playwright/test';
import { panel, problem, untilTheEnd } from './open.ts';
import { sorted } from '../src/lib/table/sort.ts';
import type { components } from '../src/lib/api/schema.d.ts';

type Circuit = components['schemas']['Circuit'];
interface Asked {
	order: string | null;
	cursor: string | null;
	find: string | null;
}
interface Api {
	asked: Asked[];
	rows: Circuit[];
	/** Runs before each answer. */
	before: (asked: Asked) => Promise<unknown>;
}
const VALUE: Record<string, (c: Circuit) => string | number | undefined> = {
	name: (c) => c.name,
	site: (c) => c.site?.name,
	rate_in: (c) => c.rate_in
};

/** An API with so many circuits, that sorts and gives pages of 500 as flo-api does. */
export async function circuits(page: Page, count: number): Promise<Api> {
	const api: Api = { asked: [], rows: [], before: () => Promise.resolve() };
	await page.route(
		'**/api/v1/circuits?*',
		untilTheEnd(async (route) => {
			const url = new URL(route.request().url());
			const asked = {
				order: url.searchParams.get('order'),
				cursor: url.searchParams.get('cursor'),
				find: url.searchParams.get('find') || null
			};
			api.asked.push(asked);
			if (api.rows.length === 0) {
				const response = await route.fetch({ url: `${url.origin}${url.pathname}` });
				const [one] = ((await response.json()) as { items: Circuit[] }).items;
				if (!one) throw new Error('the mock API has no circuit');
				// Neither the names nor the rates come in their order. Each seventh has no site.
				api.rows = Array.from({ length: count }, (_, i) => {
					const n = ((i * 7919) % count) + 1;
					const { site, ...rest } = one;
					const at = site && n % 7 ? { site: { ...site, name: `S${n % 90}` } } : {};
					return {
						...rest,
						...at,
						id: i + 1,
						name: `line-${n}`,
						rate_in: ((n * 31) % count) * 1e6
					};
				});
			}
			await api.before(asked);
			const order = asked.order ?? 'name';
			const value = VALUE[order.replace(/^-/, '')];
			if (!value) throw new Error(`the page asked for the order ${order}`);
			const found = api.rows.filter((c) => c.name.includes(asked.find ?? ''));
			const all = sorted(found, value, order.startsWith('-'));
			const from = Number(asked.cursor?.split(' ')[1] ?? 0);
			if (asked.cursor && !asked.cursor.startsWith(`${order} `))
				return problem(route, 400, { title: 'This cursor is of another order.' });
			await route.fulfill({
				json: {
					items: all.slice(from, from + 500),
					total: all.length,
					...(from + 500 < all.length ? { next: `${order} ${from + 500}` } : {})
				}
			});
		})
	);
	return api;
}
export const table = (page: Page) => panel(page, 'Circuits').getByRole('table');
export const head = (page: Page, name: string) =>
	table(page).getByRole('columnheader', { name }).getByRole('button');
export const names = (page: Page) =>
	table(page)
		.locator('tbody tr td:first-child')
		.evaluateAll((cells) => cells.map((c) => /line-\d+/.exec(c.textContent)?.[0]));
export const right = (api: Api, column: string, down = false): string[] =>
	sorted(
		sorted(api.rows, (c) => c.name, false),
		VALUE[column] ?? (() => 0),
		down
	).map((c) => c.name);
