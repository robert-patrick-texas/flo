/** Explore: from the headline to one conversation, two periods, one line, and the records behind a chart. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, answers, noSidewaysScroll, open } from './open.ts';

type Schema = components['schemas'];
const VIEWS = [
	'',
	'/conversations',
	'/compare',
	'/address',
	'/line?is=interface:501',
	'/time',
	'/map',
	'/sankey',
	'/heatmap',
	'/shares',
	'/rankings',
	'/records'
];
const LOOKS = [
	{ theme: 'light', width: 1440 },
	{ theme: 'dark', width: 768 },
	{ theme: 'lightcb', width: 390 }
];
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
const chip = (page: Page, name: RegExp) => page.getByRole('button', { name });
const selection = (page: Page): string => decodeURIComponent(new URL(page.url()).search);
const settled = (page: Page) => expect(page.locator('[aria-busy="true"]')).toHaveCount(0);

async function type(page: Page, text: string): Promise<void> {
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.fill(text);
	await box.press('Enter');
	await expect(box).toHaveValue('');
}

for (const { theme, width } of LOOKS)
	for (const view of VIEWS)
		test(`/explore${view} in ${theme} at ${width}`, async ({ page }) => {
			await open(page, `/explore${view}`, { theme, width });
			await expect(page.getByRole('heading', { level: 1 })).toContainText('% of traffic is');
			await settled(page);
			await noSidewaysScroll(page);
			await accessible(page);
		});

for (const role of ['read-only', 'operator', 'admin'])
	test(`${role} sees every view of Explore`, async ({ page }) => {
		const refused: string[] = [];
		page.on(
			'response',
			(r) => void (r.status() >= 400 && refused.push(`${r.status()} ${r.url()}`))
		);
		for (const view of VIEWS) {
			await open(page, `/explore${view}`, { scene: `role=${role}` });
			await settled(page);
		}
		expect(refused).toEqual([]);
	});

test('from the headline to the conversation, and no address stands in the address of the page', async ({
	page
}) => {
	await open(page, '/explore');
	await settled(page); // the figures beside the headline move the panels down when they come
	const top = (await panel(page, 'Traffic by application').boundingBox())?.y;
	await panel(page, 'Traffic by application')
		.getByRole('group', { name: 'Values' })
		.getByRole('button', { name: /^Backup/ })
		.click();
	await expect(page.getByRole('heading', { level: 1 })).toHaveText(
		/All sites:\s+Backup is \d+% of traffic/
	);
	await expect(page).toHaveTitle('Overview · All sites · flo');
	expect((await panel(page, 'Traffic by application').boundingBox())?.y).toBe(top);

	await panel(page, 'Busiest hosts')
		.getByRole('button', { name: /^s01-ws-010/ })
		.click();
	await expect(chip(page, /198\.18\.0\.10|s01-ws-010/).first()).toBeVisible();
	// The clicked list keeps its rows.
	await expect(
		panel(page, 'Busiest hosts').getByRole('button', { name: /^s02-ws-011/ })
	).toBeVisible();
	await page.getByRole('link', { name: 'This address', exact: true }).click();
	await expect(panel(page, '198.18.0.10')).toContainText('S01');
	await panel(page, 'Conversations').getByRole('button', { name: '2 routers' }).first().click();
	const seen = page.getByRole('dialog');
	await expect(seen).toContainText('Kept, not counted');
	await accessible(page);
	await seen.getByRole('button', { name: 'Show only these two' }).click();
	await expect(page.getByRole('link', { name: 'These two' })).toHaveAttribute(
		'aria-current',
		'page'
	);
	await expect(panel(page, '203.0.113.1')).toBeVisible();
	await settled(page);
	expect(page.url()).toMatch(/\/explore\/address\?own=\w+$/);
	await expect(page).toHaveTitle('These two · flo');
	await page.goBack();
	await expect(page.getByRole('link', { name: 'This address', exact: true })).toBeVisible();
});

test('conversations say how many show one direction only, and another router can join', async ({
	page
}) => {
	const asked: Schema['ConversationQuery'][] = [];
	await page.route('**/api/v1/conversations', async (route) => {
		asked.push(route.request().postDataJSON() as Schema['ConversationQuery']);
		const response = await route.fetch();
		const json = (await response.json()) as Schema['ConversationPage'];
		json.add_router = [{ kind: 'router', id: '302', name: 's02-wan-r01' }];
		await route.fulfill({ response, json });
	});
	await open(page, '/explore/conversations?is=router:301');
	const list = panel(page, 'Conversations');
	await expect(list).toContainText('13 show one direction only, as multicast always does.');
	await expect(list).toContainText('These routers reported the other one of some: s02-wan-r01.');
	await expect(list).toContainText('not seen');
	expect(asked.at(-1)).toMatchObject({ view: 'interface', order: 'largest' });
	await list.getByRole('button', { name: 'Show only these' }).click();
	await expect.poll(() => asked.at(-1)?.one_way).toBe(true);
	await list.getByLabel('First').selectOption('longest');
	await expect.poll(() => asked.at(-1)?.order).toBe('longest');
	await expect(list).toContainText('50 shown,');
	await list.getByRole('button', { name: 'Show more' }).click();
	await expect(list).toContainText('100 shown,');
	await list.getByRole('button', { name: 'Show more' }).click();
	await expect(list).toContainText('120 shown,');
	await expect(list.getByRole('button', { name: 'Show more' })).toHaveCount(0);
	await list.getByRole('button', { name: 'Add s02-wan-r01' }).click();
	expect(selection(page)).toBe('?is=router:301,302');
});

/** Adds what is outside to the answers of the mock API: it has sites only. */
const withOutside = (page: Page) =>
	answers(page, (a, q) => {
		const at = a.columns.indexOf('far.site');
		const only = q.selection?.some((t) => t.field === 'far.site' && t.values[0] === '1');
		if (at < 0 || only) return;
		for (const row of a.rows) {
			const key = row.key[at];
			if (key?.id === '101') row.key[at] = { id: '1', name: 'Outside' };
		}
	});

test('the Internet stands as its providers, and a click on one narrows to it', async ({ page }) => {
	await withOutside(page);
	await open(page, '/explore');
	const networks = panel(page, 'Networks by application');
	await expect(networks.getByRole('rowheader', { name: 'Microsoft 365' })).toBeVisible();
	await expect(networks.getByRole('rowheader', { name: 'Outside' })).toHaveCount(0);
	const more = page.getByRole('button', { name: 'More rows: Who talks to what' });
	for (let i = 0; i < 3; i++) await more.click();
	await expect(panel(page, 'Who talks to what')).toContainText('AWS');
	const where = panel(page, 'Where the other end is');
	await expect(where).not.toContainText('Cloud and SaaS 0%');
	await networks.getByTitle(/^Microsoft 365, Backup: /).click();
	await expect(chip(page, /Provider, other end/)).toBeVisible();
	expect(selection(page)).toBe('?is=far.provider:1301&is=app:104');
	await expect(networks.getByRole('rowheader', { name: 'AWS' })).toBeVisible();
	await page.getByRole('button', { name: 'Back one step' }).click();
	expect(selection(page)).toBe('');
});

test('the Sankey opens the level below, and its columns can be chosen', async ({ page }) => {
	const asked: string[] = [];
	page.on('request', (r) => {
		if (!r.url().endsWith('/api/v1/query')) return;
		const q = r.postDataJSON() as Schema['Query'];
		if (q.kind === 'cross') asked.push((q.group_by ?? []).join(' '));
	});
	await open(page, '/explore/sankey');
	const sankey = panel(page, 'Who talks to what');
	await expect(sankey.getByText('Region', { exact: true })).toBeVisible();
	await sankey.getByRole('button', { name: /^West/ }).focus();
	await page.keyboard.press('Enter');
	await expect(chip(page, /Region West/)).toBeVisible();
	await expect(sankey.getByText('Site', { exact: true })).toBeVisible();
	await page.getByLabel('Middle').selectOption('circuit');
	await page.getByRole('button', { name: 'Show all WAN interfaces' }).click();
	await page.getByLabel('Other end', { exact: true }).selectOption('far.as');
	await expect.poll(() => asked).toContain('circuit far.as');
	expect(asked).toContain('near.site circuit');
	expect(selection(page)).toContain('via=circuit&to=far.as');
	await expect(sankey.getByText('Circuit', { exact: true })).toBeVisible();

	await page.getByLabel('Middle').selectOption('data_center');
	const hubs = panel(page, 'The data center on the way');
	await expect(hubs.getByRole('button', { name: /^DC1/ })).toBeVisible();
	await expect(page.getByLabel('Other end', { exact: true })).toHaveCount(0);
	await accessible(page);
	await hubs.getByRole('button', { name: /^S01/ }).click();
	await expect(chip(page, /Site S01/)).toBeVisible();
	await expect(hubs.getByRole('button', { name: /^S02/ })).toBeVisible();
});

test('one measure holds for every chart, and goes from view to view', async ({ page }) => {
	const asked: Schema['Query'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/v1/query')) asked.push(r.postDataJSON() as Schema['Query']);
	});
	await open(page, '/explore');
	await page.getByLabel('Show', { exact: true }).selectOption('bytes');
	await expect(page.locator('.lead')).toContainText(/TB in, .* TB out in all/);
	await expect(panel(page, 'Busiest sites')).toContainText('TB');
	await page.getByRole('link', { name: 'Rankings' }).click();
	await expect(panel(page, 'Site: in and out together')).toContainText('TB');
	await page.getByLabel('Rank').selectOption('near.host');
	await page.getByLabel('By', { exact: true }).selectOption('hosts');
	await expect
		.poll(() => asked.findLast((q) => q.measure === 'hosts'))
		.toMatchObject({ group_by: ['near.host'], direction: 'out', order: 'out' });
	await expect(panel(page, 'Host: sent to the most hosts')).not.toContainText('TB');
	await expect(page.getByLabel('Show', { exact: true })).toHaveCount(0);
});

test('a size leads to the conversations, because no chart can show it', async ({ page }) => {
	const asked: string[] = [];
	await open(page, '/explore');
	await settled(page);
	page.on('request', (r) => r.method() === 'POST' && asked.push(new URL(r.url()).pathname));
	await page.goto('/explore?over=bytes:1000000000');
	await expect(page.getByText('A size or a duration belongs to one conversation')).toBeVisible();
	await accessible(page);
	await page.getByRole('link', { name: 'Open Conversations' }).click();
	await expect(panel(page, 'Conversations')).toContainText('50 shown,');
	expect(asked).toContain('/api/v1/conversations');
});

test('the five states of the overview', async ({ page, context }) => {
	const title = page.getByRole('heading', { level: 1 });
	await open(page, '/explore', { scene: 'state=slow,only=query' });
	await expect(panel(page, 'Who talks to what').getByRole('status')).toContainText('Loading');
	await accessible(page);
	await open(page, '/explore?is=site:114', { scene: 'state=empty,only=query' });
	await expect(title).toContainText('no traffic');
	await expect(panel(page, 'Busiest hosts')).toContainText(/No traffic matches\. Remove Site S14/);
	await accessible(page);
	await open(page, '/explore', { scene: 'state=partial' });
	await expect(page.getByText(/s14-wan-r01 at S14 was silent from/)).toBeVisible();
	await expect(panel(page, 'What changed')).toContainText('Not sure');
	await accessible(page);
	await open(page, '/explore', { scene: 'state=failed,only=query' });
	await expect(title).toContainText('no answer');
	await expect(panel(page, 'Sites and data centers').getByRole('alert')).toBeVisible();
	await accessible(page);
	await context.clearCookies();
	await panel(page, 'Sites and data centers').getByRole('button', { name: 'Try again' }).click();
	await expect(panel(page, 'Sites and data centers').getByRole('alert')).toHaveCount(0);
	await open(page, '/explore', { scene: 'state=refused,only=query' });
	await expect(panel(page, 'Networks by application')).toContainText(
		'Only people who are signed in'
	);
	await accessible(page);
});

test('nothing traffic is not said as sure when a part of the period is missing', async ({
	page
}) => {
	await answers(page, (a) => {
		a.rows = [];
		a.total = { key: [], in: 0, out: 0 };
	});
	await open(page, '/explore', { scene: 'state=partial' });
	await expect(page.getByRole('heading', { level: 1 })).toContainText('no traffic seen');
	await expect(page.locator('.lead')).toContainText('there can be more');
});

test('an address typed on the overview says what it is, and the page of two names both', async ({
	page
}) => {
	await open(page, '/explore');
	await type(page, 'address:198.18.0.77');
	await expect(page.locator('.lead')).toContainText('S01, 198.18.0.0/24');
	await page.getByRole('link', { name: 'What is this address?' }).click();
	const card = panel(page, '198.18.0.77');
	await card.getByText('Who says so: 1').click();
	await expect(card).toContainText('The smallest range with a site');
	await accessible(page);
	await page.getByRole('button', { name: 'Clear all' }).click();
	await expect(page.getByText('Type an address in the search box')).toBeVisible();
	await type(page, 'near.host:192.0.2.77 far.host:198.51.100.14');
	await expect(page.getByRole('heading', { level: 1 })).toContainText(
		'192.0.2.77 and 198.51.100.14'
	);
});
