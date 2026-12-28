/** Richer answers for the pages Data quality and Admin than the one example of the contract. */
import type { Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';

type Schema = components['schemas'];
const START = '2026-12-25T15:00:00Z';
const ref = (kind: string, id: number, name: string): Schema['Ref'] => ({
	kind,
	id: String(id),
	name
});

/** 40 sites by 24 hours: S14 was silent for two hours, S07 lost a part, no router counts S09, and flod stopped once. */
export function coverage(): Schema['CoverageGrid'] {
	const full = (): (number | null)[] => Array.from({ length: 24 }, () => 1);
	const sites = Array.from({ length: 40 }, (_, i) => {
		const n = i + 1;
		const row: Schema['CoverageRow'] = {
			site: ref('site', 100 + n, `S${String(n).padStart(2, '0')}`),
			in: full(),
			out: full(),
			no_router: n === 9
		};
		if (n === 14) row.out.splice(10, 2, 0, 0);
		if (n === 7) row.in.splice(5, 3, 0.6, 0.35, 0.9);
		if (n === 9) row.out.fill(null);
		return row;
	});
	return { start: START, step: 3600, sites };
}

/** Gives a route of the API another answer. */
export const says = (page: Page, path: string, json: unknown, status = 200) =>
	page.route(`**/api/v1${path}`, (route) =>
		route.fulfill({
			status,
			contentType: status < 400 ? 'application/json' : 'application/problem+json',
			json
		})
	);
/** Changes the answer of a route on its way to the page. */
export const changes = <T>(page: Page, path: string, change: (answer: T, asked: URL) => void) =>
	page.route(`**/api/v1${path}`, async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as T;
		change(json, new URL(route.request().url()));
		await route.fulfill({ response, json });
	});

/** The bodies that the page sends to a route. The mock API answers them. */
export function sent(page: Page, method: string, path: string): { body: unknown; dry: boolean }[] {
	const all: { body: unknown; dry: boolean }[] = [];
	page.on('request', (r) => {
		const url = new URL(r.url());
		if (r.method() !== method || url.pathname !== `/api/v1${path}`) return;
		all.push({ body: r.postDataJSON(), dry: url.searchParams.get('dry_run') === 'true' });
	});
	return all;
}
