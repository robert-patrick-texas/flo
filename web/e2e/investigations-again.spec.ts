/** Investigations: what came after the first two reviews. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import {
	everyLook,
	investigation,
	remember,
	type Investigation,
	type Pin,
	type Store
} from './investigations.ts';
import { noSidewaysScroll, open } from './open.ts';

type PinInput = components['schemas']['PinInput'];
const card = (page: Page, title: string) =>
	page
		.getByRole('article')
		.filter({ has: page.getByRole('heading', { name: title, exact: true }) });
const pinned = (store: Store): PinInput[] =>
	store.sent.filter((s) => s.path.endsWith('/pins')).map((s) => s.body as PinInput);

test('after someone else was faster, the form opens with their words and saves', async ({
	page
}) => {
	const pins = (await everyLook(page)).slice(0, 2);
	const store = await remember(page, investigation({ pins }));
	await open(page, '/investigations/200');
	await expect(card(page, 'Traffic of S14')).toBeVisible();
	const dialog = page.getByRole('dialog');
	for (const [name, label] of [
		['Change', 'Notes'],
		['Change: Busiest hosts', 'Note']
	] as const) {
		store.faster = 1;
		await page.getByRole('button', { name, exact: true }).click();
		await dialog.getByLabel(label).fill(`By ${name}`);
		await dialog.getByRole('button', { name: 'Save' }).click();
		await expect(dialog).toContainText('Open it again and repeat your change.');
		await dialog.getByRole('button', { name: 'Cancel' }).click();
		await page.getByRole('button', { name, exact: true }).click();
		await dialog.getByLabel(label).fill(`By ${name}`);
		await dialog.getByRole('button', { name: 'Save' }).click();
		await expect(dialog).toHaveCount(0);
	}
	expect(store.all[0]).toMatchObject({
		note: 'By Change',
		pins: [{}, { note: 'By Change: Busiest hosts' }]
	});
});

test('a chart that is pinned again opens the page that it came from', async ({ page }) => {
	const [first] = await everyLook(page);
	const time = (first?.ask as { time: object }).time;
	const focus = {
		selection: [{ field: 'site', values: ['114'] }],
		direction: 'both' as const,
		time
	};
	const pins = [{ ...first, page: '/explore?split=1', focus }] as Investigation['pins'];
	const store = await remember(
		page,
		investigation({ pins }),
		investigation({ id: 199, title: 'Older' })
	);
	await open(page, '/investigations/200');
	await page.getByRole('button', { name: 'Menu: Traffic of S14' }).click();
	await page.getByRole('button', { name: 'Pin to an investigation' }).click();
	await page.getByLabel('Investigation', { exact: true }).selectOption('199');
	await page.getByRole('button', { name: 'Pin it' }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	expect(pinned(store)[0]).toMatchObject({
		page: '/explore?split=1',
		focus,
		visual: 'area',
		ask: first?.ask
	});
});

test('what a picture cannot show is said, and never drawn as nothing', async ({ page }) => {
	const all = await everyLook(page);
	const of = (title: string) => all.find((p) => p.title === title) as (typeof all)[number];
	const [changed, map] = [of('What changed'), of('Map of the sites')];
	const none = { rows: [], rest: { count: 12, row: { key: [], in: 500, out: 1200 } } };
	const info = (map.answer as { info: object }).info;
	const complete = {
		...info,
		coverage: { status: 'complete', share: 1, lost: 0, silent: [], notes: [] }
	};
	await remember(
		page,
		investigation({
			pins: [
				{
					...changed,
					ask: { ...changed.ask, minimum: 1_000_000 },
					answer: { ...changed.answer, ...none }
				},
				// Every site is newer than this pin.
				{
					...map,
					at: '2001-01-01T00:00:00Z',
					answer: {
						...map.answer,
						rows: (map.answer as { rows: unknown[] }).rows.slice(0, 1),
						rest: { count: 0, row: { key: [], in: 0, out: 0 } },
						info: complete
					}
				}
			]
		})
	);
	await page.route(/\/api\/v1\/sites\?/, async (route) => {
		const answer = await route.fetch();
		const sites = (await answer.json()) as { items: { created_at: string }[] };
		await route.fulfill({
			json: {
				...sites,
				items: sites.items.map((s, i) => ({
					...s,
					created_at: i === 1 ? '2000-01-01T00:00:00Z' : '2026-12-01T00:00:00Z'
				}))
			}
		});
	});
	await open(page, '/investigations/200');
	await expect(card(page, 'What changed')).toContainText('Nothing larger than 1.00 MB');
	await expect(card(page, 'What changed')).toContainText('12 smaller rows left out');
	// One site was there already, and sent nothing.
	const sites = card(page, 'Map of the sites').locator('.place');
	await expect(sites.and(page.locator('[aria-label$=", 0 bps"]'))).toHaveCount(1);
	expect(await sites.and(page.locator('[aria-label$="no data"]')).count()).toBeGreaterThan(5);
});

test('the lists and the grids of other routes are pinned too', async ({ page }) => {
	const store = await remember(page, investigation());
	for (const [path, title, source] of [
		['/explore/conversations', 'Conversations', 'listConversations'],
		['/explore/records', 'Flow records', 'listFlows'],
		['/quality', 'Coverage', 'getCoverage'],
		['/quality', 'Records lost on the way', 'getLoss'],
		['/insight/capacity', 'Circuits against their rate', 'listCircuitUse'],
		['/insight/path', 'Where the two directions differ', 'listPathDifferences']
	] as const) {
		await open(page, `${path}?t=6h`);
		await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
		await page.getByRole('button', { name: `Menu: ${title}`, exact: true }).click();
		await page.getByRole('button', { name: 'Pin to an investigation' }).click();
		await page.getByRole('button', { name: 'Pin it' }).click();
		await expect(page.getByRole('dialog')).toHaveCount(0);
		expect(pinned(store).at(-1)).toMatchObject({ title, source, page: path });
	}
	const [talks, records] = pinned(store).map((p) => p.ask as { time: object });
	for (const ask of [talks, records]) expect(Object.keys(ask?.time ?? {})).toEqual(['from', 'to']);
});

test('a title without a space does not make the page wider than a phone', async ({ page }) => {
	const [pin] = await everyLook(page);
	const title = 'Backup_S14_weekly_full_2026_12_26_to_dc2_storage_array_0001';
	await remember(page, investigation({ pins: [{ ...(pin as Pin), title }] }));
	await open(page, '/investigations/200', { width: 390 });
	await expect(card(page, title)).toBeVisible();
	await noSidewaysScroll(page);
});
