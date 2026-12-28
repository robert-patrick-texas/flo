/** A network for the wall: the mock API has one site and one circuit in these answers. */
import { expect, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { HOME, open, untilTheEnd } from './open.ts';

type Schema = components['schemas'];
/** The header is stronger than the cookie: a wall screen may not ask for what is here only made up. */
const ADMIN = { headers: { 'X-Flo-Mock': 'role=admin' } };

export interface Network {
	/** How full the main circuit of a site is, by its code. The others are between 20% and 75%. null: not measured. */
	full?: Record<string, number | null>;
	/** The number of sites. 105 in the mock. */
	sites?: number;
	/** Each site has a second circuit that nobody measured. */
	backup?: boolean;
	notes?: Schema['WallNote'][];
	open?: number;
}
export const note = (more: Partial<Schema['WallNote']> = {}): Schema['WallNote'] => ({
	severity: 'warning',
	title: 'S14 main is 96% full, inbound',
	why: '963 Mbps of 1 Gbps for 7 minutes. Backup is the largest part.',
	opened_at: '2026-12-26T14:20:00Z',
	...more
});

export async function network(page: Page, n: Network = {}): Promise<void> {
	const list = await page.request.get(`${HOME}/api/v1/sites?limit=1000`, ADMIN);
	const known = ((await list.json()) as Schema['SiteList']).items;
	const sites = Array.from({ length: n.sites ?? known.length }, (_, i): Schema['WallSite'] => {
		const s = known[i] ?? known[0];
		const id = known[i]?.id ?? 5000 + i;
		return {
			id,
			code: known[i]?.code ?? `S${i + 1}`,
			name: s?.name ?? '',
			kind: s?.kind ?? 'field',
			latitude: s?.latitude ?? null,
			longitude: s?.longitude ?? null,
			routers: 1
		};
	});
	await page.route('**/api/v1/wall/sites', (route) => route.fulfill({ json: { sites } }));
	const notes = n.notes ?? [note()];
	await page.route('**/api/v1/wall/today', (route) =>
		route.fulfill({ json: { needs_a_look: notes, open: n.open ?? notes.length } })
	);
	await page.route(
		'**/api/v1/capacity/circuits',
		untilTheEnd(async (route) => {
			const response = await route.fetch();
			const answer = (await response.json()) as Schema['CircuitUses'];
			const [one] = answer.items;
			if (!one) return route.fulfill({ response });
			answer.items = sites.map((s, i) => {
				const wish = n.full?.[s.code];
				const share = wish === undefined ? 0.2 + ((i * 37) % 56) / 100 : wish;
				const way = (part: number): Schema['UseOneWay'] => ({
					...one.in,
					rate: 1e9,
					p95: share === null ? null : share * part * 1e9,
					peak: share === null ? null : Math.min(1, share * part * 1.1) * 1e9,
					minutes_over_80: share === null ? null : share * part > 0.8 ? 42 : 0
				});
				return {
					...one,
					circuit: { ...one.circuit, id: 800 + i, name: `${s.code} main` },
					site: { kind: 'site', id: String(s.id), name: s.code },
					in: way(1),
					out: way(0.4),
					coverage: { status: 'complete' as const, share: 1, lost: 0, silent: [], notes: [] }
				};
			});
			if (n.backup)
				for (const u of [...answer.items]) {
					const none = { ...u.in, p95: null, peak: null };
					const circuit = { ...u.circuit, id: u.circuit.id + 5000, name: `${u.site.name} backup` };
					answer.items.push({ ...u, circuit, in: none, out: none });
				}
			answer.items.sort((a, b) => (b.in.p95 ?? 0) - (a.in.p95 ?? 0));
			await route.fulfill({ response, json: answer });
		})
	);
}

export const shown = (page: Page) => page.locator('.page:not(.ahead)');
export const pageNow = (page: Page) =>
	page.getByRole('list', { name: 'Pages of this screen' }).locator('.on');
/** The screen hears the keys as soon as its first page is there. */
export async function start(page: Page, path: string, scene?: string): Promise<void> {
	await open(page, path, scene ? { scene } : {});
	await expect(shown(page)).toBeVisible();
}
export const quiet = (page: Page) =>
	expect(shown(page).locator('[aria-busy="true"]')).toHaveCount(0);

/** What a panel has below its lower edge, words that are cut, and a name in a key with three lines. Nobody can scroll a wall or point at it. */
export const cut = (page: Page): Promise<string[]> =>
	shown(page).evaluate((all) =>
		[
			...all.querySelectorAll<HTMLElement>(
				'.place .body, .today > .side, .readout .t, .number p:not(.big), .change b'
			)
		]
			// The rows of a list are 6 wider at each side than their panel, for the color of a chosen one.
			.filter(
				(b) =>
					b.scrollHeight > b.clientHeight + 1 ||
					b.scrollWidth > b.clientWidth + 7 ||
					(b.matches('.t') && b.clientHeight > 40)
			)
			.map(
				(b) =>
					`${b.closest('[aria-label]')?.getAttribute('aria-label')}: ${b.scrollWidth}x${b.scrollHeight} in ${b.clientWidth}x${b.clientHeight}`
			)
	);
