/** Explore, the deeper views: two periods, one line against its rate, and the records behind a chart. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, open } from './open.ts';

type Schema = components['schemas'];
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
const selection = (page: Page): string => decodeURIComponent(new URL(page.url()).search);

test('two periods: another time is as long as this one, and both are read at one place', async ({
	page
}) => {
	const asked: Schema['Query'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/v1/query')) asked.push(r.postDataJSON() as Schema['Query']);
	});
	await open(page, '/explore/compare?t=1h');
	const two = panel(page, 'Two periods');
	await expect(two).toContainText('Dec 26, 08:58 to 09:58 EST');
	await expect(two).toContainText('Dec 25, 08:58 to 09:58 EST');
	await two.getByRole('slider').focus();
	await page.keyboard.press('ArrowLeft');
	await expect(two).toContainText(
		/Sat, Dec 26, 09:56 and Fri, Dec 25, 09:56: .* in against .*; .* out against /
	);
	await two.getByLabel('Against').selectOption('period');
	await two.getByLabel('Begins').fill('2026-12-20T06:00');
	await two.getByLabel('Begins').press('Enter');
	await expect
		.poll(() => asked.findLast((q) => q.order === 'change')?.compare?.period)
		.toEqual({ from: '2026-12-20T11:00:00.000Z', to: '2026-12-20T12:00:00.000Z' });
	await panel(page, 'Changed most, by amount').getByLabel('By').selectOption('near.site');
	await panel(page, 'Changed most, by percent').getByLabel('Leave out').selectOption('1000000000');
	await expect
		.poll(() => asked.findLast((q) => q.order === 'change_percent'))
		.toMatchObject({ group_by: ['near.site'], minimum: 1_000_000_000 });
	expect(selection(page)).toMatch(/\?t=1h&with=period&start=\d+&by=near\.site&least=1000000000$/);
	await accessible(page);
});

test('a change says that it is not sure when a period has a gap', async ({ page }) => {
	await open(page, '/explore/compare', { scene: 'state=partial' });
	await expect(panel(page, 'Two periods')).toContainText('Not sure: this period is 90.0% covered');
	await expect(panel(page, 'Changed most, by percent')).toContainText('Not sure');
	await expect(panel(page, 'Two periods').locator('rect[data-gap]')).toHaveCount(2);
	await accessible(page);
});

test('a line stands against the rate of its circuit, each way by itself', async ({ page }) => {
	const circuit = { rate_in: 2_000_000_000, rate_out: 500_000_000, name: 'S01 main', carrier: 'C' };
	await page.route('**/api/v1/interfaces/501', async (route) => {
		const response = await route.fetch();
		const json = {
			...(await response.json()),
			circuit: { kind: 'circuit', id: '801', name: 'S01' }
		};
		await route.fulfill({ response, json });
	});
	await page.route('**/api/v1/circuits/801', async (route) => {
		const response = await route.fetch();
		await route.fulfill({ response, json: { ...(await response.json()), ...circuit } });
	});
	await open(page, '/explore?is=interface:501');
	await page.getByRole('link', { name: 'This line' }).click();
	const rate = panel(page, 'Against its rate');
	await expect(rate).toContainText('2.00 Gbps, the whole line');
	await expect(rate).toContainText('500 Mbps, the whole line');
	const full = panel(page, 'How full it was');
	await expect(full).toContainText(
		/620 Mbps of 1.00 Gbps.*95th percentile of means over 15 minutes/
	);
	await expect(full).toContainText(/Over 80%: .*42 minutes out/);
	await rate.getByRole('slider').focus();
	await page.keyboard.press('Home');
	await expect(rate.getByRole('slider')).toHaveAttribute('aria-valuetext', /in \d+%, .* Mbps; out/);
	await accessible(page);
});

/** A port without a circuit, and its own page. */
const port = (page: Page) =>
	page.route('**/api/v1/interfaces/501/page', async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as Schema['InterfacePage'];
		delete json.circuit;
		await route.fulfill({ response, json });
	});

test('a port without a circuit has the 95th percentile of its own page', async ({ page }) => {
	await page.route('**/api/v1/interfaces/501', async (route) => {
		const response = await route.fetch();
		const json = { ...(await response.json()), circuit: undefined };
		await route.fulfill({ response, json });
	});
	await port(page);
	await open(page, '/explore/line?is=interface:501');
	const full = panel(page, 'How full it was');
	await expect(full).toContainText('620 Mbps of ');
	await expect(full).toContainText('95th percentile of means over 15 minutes');
	await open(page, '/interfaces/501');
	await expect(panel(page, 'Five figures')).toContainText('620 Mbps');
});

test('a line whose speed nobody knows has amounts, and no share of nothing', async ({ page }) => {
	await page.route('**/api/v1/interfaces/501', async (route) => {
		const response = await route.fetch();
		const json = { ...(await response.json()), speed: null, circuit: undefined };
		await route.fulfill({ response, json });
	});
	await port(page);
	await open(page, '/explore/line?is=interface:501');
	await expect(panel(page, 'How full it was')).toContainText('Mbps');
	await expect(panel(page, 'How full it was')).not.toContainText('%.');
	await expect(panel(page, 'Against its rate')).toHaveCount(0);
	await expect(panel(page, 'What it is')).toContainText(
		'None. Nobody has said how fast this line is, so there are no percentages.'
	);
	await expect(panel(page, 'Traffic by application')).toBeVisible();
	await accessible(page);
});

test('the records behind a chart: its menu, more of them, and why one counts', async ({ page }) => {
	const asked: Schema['FlowQuery'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/v1/flows')) asked.push(r.postDataJSON() as Schema['FlowQuery']);
	});
	await open(page, '/explore?is=site:114&is=app:102');
	await page.getByRole('button', { name: 'Menu: Traffic by application' }).click();
	await page.getByRole('button', { name: 'Show the flow records' }).click();
	await expect(page).toHaveURL(/\/explore\/records\?/);
	const list = panel(page, 'Flow records');
	await expect(list).toContainText('100 shown');
	expect(asked.at(-1)).toMatchObject({
		view: 'counted',
		selection: [
			{ field: 'site', values: ['114'] },
			{ field: 'app', values: ['102'] }
		]
	});
	await list.getByRole('button', { name: 'Show more' }).click();
	await expect(list).toContainText('200 shown');
	await list.getByLabel('Which').selectOption('all');
	await expect(list).toContainText('Never add these rows up.');
	await list
		.getByRole('button', { name: /^Dec 26/ })
		.first()
		.click();
	await expect(page.getByRole('dialog')).toContainText(
		'It arrived on an interface that faces hosts.'
	);
	await accessible(page);
	await page.keyboard.press('Escape');
	await expect(list.getByRole('button', { name: /^Dec 26/ }).first()).toBeFocused();
});

test('a finger finds every control of Explore: it is 40 high', async ({ browser }) => {
	const context = await browser.newContext({ hasTouch: true, isMobile: true });
	const page = await context.newPage();
	for (const view of ['', '/conversations', '/compare', '/line?is=interface:501', '/records']) {
		await open(page, `/explore${view}`, { width: 390 });
		await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
		const low = await page.evaluate(() =>
			[...document.querySelectorAll('main :is(button, select, nav a, summary)')]
				.filter((b) => b.getClientRects().length > 0 && b.getBoundingClientRect().height < 39.5)
				.map((b) => `${b.className} ${b.textContent}`)
		);
		expect(low, view).toEqual([]);
	}
	await context.close();
});
