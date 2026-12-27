/** Investigations: pinning a chart, the words around it, opening its page again, paper, the states and the roles. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { everyLook, investigation, remember, type Store } from './investigations.ts';
import { accessible, noSidewaysScroll, open } from './open.ts';

type PinInput = components['schemas']['PinInput'];
type Input = components['schemas']['InvestigationInput'];

const card = (page: Page, title: string) =>
	page
		.getByRole('article')
		.filter({ has: page.getByRole('heading', { name: title, exact: true }) });
const pinned = (store: Store): PinInput[] =>
	store.sent.filter((s) => s.path.endsWith('/pins')).map((s) => s.body as PinInput);
const drawn = async (page: Page): Promise<void> => {
	await expect(page.getByRole('heading', { name: /Conversations$/ })).toBeVisible();
	await expect(page.getByText('Loading', { exact: true })).toHaveCount(0);
};
async function pinTraffic(page: Page): Promise<void> {
	await page.getByRole('button', { name: 'Menu: Traffic by application' }).click();
	await page.getByRole('button', { name: 'Pin to an investigation' }).click();
	await expect(page.getByRole('dialog', { name: 'Pin to an investigation' })).toBeVisible();
}

for (const [theme, width] of [
	['light', 1440],
	['dark', 1000],
	['lightcb', 390]
] as const)
	test(`the list, every look and the sheet, in ${theme} at ${width}`, async ({ page }) => {
		const pins = (await everyLook(page)).map((p, i) => ({ ...p, expired: i === 2 }));
		await remember(
			page,
			investigation({ pins, expired_pins: 1 }),
			investigation({ id: 199, title: 'Loss at S03', ticket: '', note: '', pins: pins.slice(0, 3) })
		);
		await open(page, '/investigations', { theme, width });
		await expect(page.getByText('10 charts, 1 without detail')).toBeVisible();
		await accessible(page);
		await noSidewaysScroll(page);
		await page.getByRole('link', { name: 'S14 slow on Friday' }).click();
		await drawn(page);
		await expect(page.getByText('The detail behind 1 chart has expired.')).toBeVisible();
		await expect(card(page, 'What changed')).toContainText('The detail behind it has expired.');
		await expect(card(page, 'Traffic of S14')).not.toContainText('expired');
		await accessible(page);
		await noSidewaysScroll(page);
		await page.screenshot({ path: `test-results/one-${theme}.png`, fullPage: true });
		await page.getByRole('link', { name: 'Print' }).click();
		await drawn(page);
		await expect(page.getByRole('banner').getByRole('navigation')).toHaveCount(0);
		await accessible(page);
		await noSidewaysScroll(page);
		// On paper there is nothing to click, and a table is as long as it is.
		await page.emulateMedia({ media: 'print' });
		await expect(page.getByRole('button', { name: 'Print, or save as PDF' })).toBeHidden();
		const table = page.getByRole('region', { name: 'As a table' }).last();
		expect(await table.evaluate((e) => e.scrollHeight - e.clientHeight)).toBeLessThanOrEqual(1);
	});

test('a chart is pinned with its selection and the times on show, and opens again as it was', async ({
	page
}) => {
	const store = await remember(page);
	await open(page, '/explore?is=site:114&t=6h&split=1');
	await expect(page.getByRole('slider', { name: /^Traffic by application/ })).toBeVisible();
	await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
	await pinTraffic(page);
	await accessible(page);
	// Nothing is under investigation yet, so the window offers a new one.
	await page.getByLabel('What is it about?').fill('S14 slow on Friday');
	await page.getByLabel('Ticket').fill('INC-1234');
	await page.getByLabel('Note').fill('Backup began at 10:00.');
	await page.keyboard.press('Tab');
	await page.keyboard.press('Enter');
	await expect(page.getByRole('dialog')).toHaveCount(0);
	expect(store.sent[0]?.body).toEqual({
		title: 'S14 slow on Friday',
		ticket: 'INC-1234',
		open: true
	});
	const [sent] = pinned(store);
	const ask = sent?.ask as components['schemas']['Query'];
	expect(sent).toMatchObject({
		source: 'query',
		visual: 'area',
		note: 'Backup began at 10:00.',
		page: '/explore?split=1'
	});
	expect(ask.time).toEqual({
		from: expect.stringContaining('2026-12-26T'),
		to: expect.stringContaining('2026-12-26T')
	});
	expect(Date.parse(ask.time.to ?? '') - Date.parse(ask.time.from ?? '')).toBe(6 * 3600_000);
	expect(sent?.focus?.selection).toEqual([{ field: 'site', op: 'is', values: ['114'] }]);

	await page.getByRole('link', { name: 'Open it' }).click();
	await expect(page.getByRole('heading', { name: 'S14 slow on Friday' })).toBeVisible();
	await expect(card(page, 'Traffic by application')).toContainText('Backup began at 10:00.');
	await expect(card(page, 'Traffic by application').getByRole('slider')).toHaveCount(1);
	await page.getByRole('button', { name: 'Open this view: Traffic by application' }).click();
	await expect(page).toHaveURL(/\/explore\?/);
	const url = new URL(page.url());
	expect(url.searchParams.get('is')).toBe('site:114');
	expect(url.searchParams.get('split')).toBe('1');
	expect(url.searchParams.get('t')).toMatch(/^20261226T\d{4}\/20261226T\d{4}$/);
});

test('a second chart goes to the investigation that changed last, also when someone was faster', async ({
	page
}) => {
	const store = await remember(page, investigation(), investigation({ id: 199, title: 'Older' }));
	await open(page, '/explore');
	await pinTraffic(page);
	await expect(page.getByLabel('Investigation', { exact: true })).toHaveValue('200');
	store.faster = 1;
	await page.getByRole('button', { name: 'Pin it' }).click();
	await expect(
		page.getByText('Traffic by application is pinned to S14 slow on Friday.')
	).toBeVisible();
	expect(store.all[0]?.pins).toHaveLength(1);
});

test('a pin that fails says why, and a second try makes no second investigation', async ({
	page
}) => {
	const store = await remember(page);
	let broken = true;
	await page.route('**/investigations/*/pins?*', (route) =>
		broken
			? route.fulfill({
					status: 422,
					contentType: 'application/problem+json',
					json: {
						code: 'not_possible',
						status: 422,
						title: 'This chart has 812 KB of numbers.',
						next: 'Choose fewer rows.'
					}
				})
			: route.fallback()
	);
	await open(page, '/explore');
	await pinTraffic(page);
	await page.getByLabel('What is it about?').fill('Case');
	await page.getByRole('button', { name: 'Pin it' }).click();
	await expect(page.getByRole('alert')).toContainText(
		'This chart has 812 KB of numbers. Choose fewer rows.'
	);
	broken = false;
	await page.getByRole('button', { name: 'Pin it' }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	expect(store.sent.filter((s) => s.path === '/investigations')).toHaveLength(1);
	expect(store.all[0]?.pins).toHaveLength(1);
});

test('the words, the order and the state change, and the numbers never do', async ({ page }) => {
	const pins = (await everyLook(page)).slice(0, 3);
	const store = await remember(page, investigation({ pins }));
	const last = (): Input => store.sent.at(-1)?.body as Input;
	const order = (): Promise<string[]> =>
		page.getByRole('article').getByRole('heading').allTextContents();
	await open(page, '/investigations/200');
	await expect(card(page, 'Traffic of S14')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Up: Traffic of S14' })).toHaveAttribute(
		'aria-disabled',
		'true'
	);
	await page.getByRole('button', { name: 'Down: Traffic of S14' }).click();
	await expect.poll(order).toEqual(['Busiest hosts', 'Traffic of S14', 'What changed']);
	expect(last().keep_pins?.map((k) => k.id)).toEqual(['n2', 'n1', 'n3']);
	expect(last().note).toContain('Users at S14');

	await page.getByRole('button', { name: 'Change: Busiest hosts' }).click();
	await page.getByRole('dialog').getByLabel('Title').fill('Hosts of S14');
	await page.getByRole('dialog').getByLabel('Note').fill('The first one is the file server.');
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(card(page, 'Hosts of S14')).toContainText('The first one is the file server.');

	await page.getByRole('button', { name: 'Take away: What changed' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Take away' }).click();
	await expect.poll(order).toEqual(['Hosts of S14', 'Traffic of S14']);
	expect(store.all[0]?.pins.map((p) => p.answer)).toEqual([pins[1]?.answer, pins[0]?.answer]);

	await page.getByRole('button', { name: 'Close it' }).click();
	await expect(page.getByRole('button', { name: 'Open it again' })).toBeVisible();
	expect(last()).toMatchObject({ open: false, title: 'S14 slow on Friday', ticket: 'INC-1234' });
	await page.getByRole('main').getByRole('link', { name: 'Investigations' }).click();
	await expect(page.getByText('Nothing is under investigation.')).toBeVisible();
	await page.getByRole('button', { name: 'Closed' }).click();
	await expect(page.getByRole('link', { name: 'S14 slow on Friday' })).toBeVisible();
	await page.getByLabel('Find an investigation').fill('inc-9');
	await expect(page.getByText('No investigation has "inc-9"')).toBeVisible();
});

test('a change that someone else was faster with says so, and shows theirs', async ({ page }) => {
	const store = await remember(page, investigation({ pins: (await everyLook(page)).slice(0, 2) }));
	await open(page, '/investigations/200');
	store.faster = 1;
	await page.getByRole('button', { name: 'Close it' }).click();
	await expect(page.getByText('Someone changed this investigation')).toBeVisible();
	await page.getByRole('button', { name: 'Close it' }).click();
	await expect(page.getByRole('button', { name: 'Open it again' })).toBeVisible();
});

test('a read-only account reads, prints and opens, and changes nothing', async ({ page }) => {
	const pins = (await everyLook(page)).slice(0, 1);
	await remember(page, investigation({ pins }));
	await open(page, '/investigations', { scene: 'role=read-only' });
	await expect(page.getByRole('link', { name: 'S14 slow on Friday' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'New investigation' })).toHaveCount(0);
	await page.getByRole('link', { name: 'S14 slow on Friday' }).click();
	await expect(page.getByRole('button', { name: 'Open this view: Traffic of S14' })).toBeVisible();
	for (const name of [
		'Change',
		'Close it',
		'Delete',
		'Take away: Traffic of S14',
		'Up: Traffic of S14'
	])
		await expect(page.getByRole('button', { name, exact: true })).toHaveCount(0);
	await expect(page.getByRole('link', { name: 'Print' })).toBeVisible();
	await page.goto('/explore');
	await page.getByRole('button', { name: 'Menu: Traffic by application' }).click();
	await expect(page.getByRole('button', { name: 'Copy as picture' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Pin to an investigation' })).toHaveCount(0);
});

test('an operator cannot delete, and an admin is asked first', async ({ page }) => {
	const store = await remember(page, investigation());
	await open(page, '/investigations/200', { scene: 'role=operator' });
	await expect(page.getByText('No chart is pinned here yet.')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Delete' })).toHaveCount(0);
	await open(page, '/investigations/200', { scene: 'role=admin' });
	await page.getByRole('button', { name: 'Delete' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
	await expect(page).toHaveURL(/\/investigations(\?|$)/);
	expect(store.all).toHaveLength(0);
});

test('nothing, a fault, and what nobody knows', async ({ page }) => {
	await open(page, '/investigations', { scene: 'state=empty,only=listInvestigations' });
	await expect(page.getByText('Nothing is under investigation.')).toBeVisible();
	await open(page, '/investigations', { scene: 'state=failed,only=listInvestigations' });
	await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible();
	await page.goto('/investigations/none');
	await expect(page.getByText('There is no such investigation.')).toBeVisible();
	const pins = (await everyLook(page)).slice(0, 1).map((p) => ({ ...p, expired: null }));
	await remember(page, investigation({ pins, expired_pins: null }));
	await page.goto('/investigations/200');
	await expect(page.getByText('The flow database does not answer.')).toBeVisible();
	await expect(card(page, 'Traffic of S14')).not.toContainText('has expired');
	await page.goto('/investigations/404');
	await expect(page.getByText('There is no such investigation.')).toBeVisible();
});
