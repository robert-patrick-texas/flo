/** Explore never says more than it knows: missing data, old data, a part of a line, and lists that move while they are read. */
import { expect, test, type Page, type Route } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { answers, open } from './open.ts';

type Schema = components['schemas'];
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
const GONE = 'What this page needs is kept only since December 26, 01:00. It begins there.';

/** Every question of one kind, as the page sent it. */
function asked<T>(page: Page, path: string): T[] {
	const all: T[] = [];
	page.on('request', (r) => {
		if (r.url().endsWith(`/api/v1/${path}`)) all.push(r.postDataJSON() as T);
	});
	return all;
}
async function change<T>(route: Route, how: (json: T) => void): Promise<void> {
	const response = await route.fetch();
	const json = (await response.json()) as T;
	how(json);
	await route.fulfill({ response, json });
}
const later = (ms: number): Promise<void> => new Promise((done) => setTimeout(done, ms));

test('a conversation that comes again on the next page stands there once', async ({ page }) => {
	let last: Schema['Conversation'] | undefined;
	await page.route('**/api/v1/conversations', (route) =>
		change<Schema['ConversationPage']>(route, (json) => {
			const again = last;
			last = json.items.at(-1);
			if (again) json.items = [again, ...json.items.slice(0, -1)];
		})
	);
	await open(page, '/explore/conversations');
	const list = panel(page, 'Conversations');
	await expect(list).toContainText('50 shown');
	// No head sorts the rows that happen to be here.
	await expect(list.locator('th button')).toHaveCount(0);
	await list.getByRole('button', { name: 'Show more' }).click();
	await expect(list).toContainText('99 shown');
});

test('the records of a chart of networks are those of the chosen provider', async ({ page }) => {
	const flows = asked<Schema['FlowQuery']>(page, 'flows');
	for (const name of ['Networks by application', 'Where the other end is', 'Who talks to what']) {
		await open(page, '/explore?is=far.provider:1301');
		await page.getByRole('button', { name: `Menu: ${name}` }).click();
		await page.getByRole('button', { name: 'Show the flow records' }).click();
		await expect(panel(page, 'Flow records')).toContainText('shown');
		expect(flows.at(-1)?.selection, name).toMatchObject([
			{ field: 'far.provider', values: ['1301'] }
		]);
	}
});

test('two periods have points of one length, also when the minutes of one are gone', async ({
	page
}) => {
	const series = asked<Schema['Query']>(page, 'query');
	await page.route('**/api/v1/query', async (route) => {
		const q = route.request().postDataJSON() as Schema['Query'];
		const old = q.kind === 'series' && q.time.to && Date.parse(q.time.to) < Date.UTC(2026, 11, 26);
		await route.continue(old ? { postData: JSON.stringify({ ...q, step: 3600 }) } : {});
	});
	await open(page, '/explore/compare?t=24h');
	const two = panel(page, 'Two periods');
	await expect(two.getByText('The other one', { exact: true }).last()).toBeVisible();
	await expect.poll(() => series.filter((q) => q.step === 3600).length).toBeGreaterThan(0);
	await two.getByRole('slider').focus();
	await page.keyboard.press('Home');
	await page.keyboard.press('ArrowRight');
	await expect(two.locator('.said')).toHaveText(
		/^Fri, Dec 25, (\d\d:\d\d) and Thu, Dec 24, \1: .* against \d/
	);
	const [was, own] = [
		await two.locator('path.was').first().boundingBox(),
		await two.getByRole('slider').boundingBox()
	];
	expect(was?.width).toBeGreaterThan((own?.width ?? 0) * 0.9);
});

test('a period that did not load is not a period without data', async ({ page }) => {
	let broken = true;
	await page.route('**/api/v1/query', async (route) => {
		const q = route.request().postDataJSON() as Schema['Query'];
		if (broken && q.kind === 'series' && q.time.from) await route.fulfill({ status: 503 });
		else await route.continue();
	});
	await open(page, '/explore/compare?t=24h');
	const two = panel(page, 'Two periods');
	await expect(two.getByRole('alert')).toContainText('The line of the other period did not load.');
	await two.getByRole('slider').focus();
	await page.keyboard.press('Home');
	await expect(two.locator('.said')).toContainText(' in;');
	await expect(two).not.toContainText('no data');
	broken = false;
	await two.getByRole('button', { name: 'Try again' }).click();
	await expect(two.getByRole('alert')).toHaveCount(0);
	await page.keyboard.press('Tab');
	await two.getByRole('slider').focus();
	await page.keyboard.press('Home');
	await expect(two.locator('.said')).toContainText(/ in against \d/);
});

test('two periods that lie over each other are not compared without a word', async ({ page }) => {
	// The mock API has one other period for all. The real one has the chosen one.
	await answers(page, (a, q) => {
		if (a.before && q.compare?.period) Object.assign(a.before, q.compare.period);
	});
	await open(page, '/explore/compare?t=1h&with=period');
	const two = panel(page, 'Two periods');
	await expect(two).toContainText('Dec 26, 07:58 to 08:58 EST');
	await expect(two).not.toContainText('share hours');
	await two.getByLabel('Begins').fill('2026-12-26T08:30');
	await two.getByLabel('Begins').press('Enter');
	await expect(two).toContainText('The two periods share hours');
});

test('a silent site has no 0 on the map, and lines that are left out are said', async ({
	page
}) => {
	await answers(page, (a) => {
		const at = a.columns.indexOf('near.site');
		if (at >= 0) a.rows = a.rows.filter((r) => r.key[at]?.id !== '114');
		if (a.columns.includes('data_center')) a.rest.count = 250;
	});
	await open(page, '/explore/map', { scene: 'state=partial' });
	const map = panel(page, 'Sites and data centers');
	await expect(map.getByRole('button', { name: /^S14 / })).toHaveAccessibleName(/no data/);
	await expect(map).toContainText('250 lines with less traffic not drawn');
	await open(page, '/explore/map', { scene: 'state=ok' });
	await expect(map.getByRole('button', { name: /^S14 / })).toHaveAccessibleName(/, 0 bps/);
});

test('how full a line was is about all of it, and a click on a host keeps the page', async ({
	page
}) => {
	const all = asked<Schema['Query']>(page, 'query');
	await open(page, '/explore/line?is=interface:501&m=packets');
	const full = panel(page, 'How full it was');
	await expect(full).toContainText('95th percentile');
	const before = await full.innerText();
	await panel(page, 'Against its rate')
		.getByRole('group', { name: 'Values' })
		.getByRole('button', { name: /^Backup/ })
		.click();
	await expect(page.getByRole('button', { name: /Application Backup/ }).first()).toBeVisible();
	await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
	expect(await full.innerText()).toBe(before);
	// The page has no choice of a measure, so its rankings are rates as its charts are.
	await expect(panel(page, 'Hosts here')).toContainText('bps');
	await panel(page, 'Hosts here')
		.getByRole('button', { name: /^s01-ws-010/ })
		.click();
	await expect(page.getByRole('link', { name: 'This address', exact: true })).toBeVisible();
	await expect(page.getByRole('link', { name: 'This line' })).toHaveAttribute(
		'aria-current',
		'page'
	);
	await expect(panel(page, 'Against its rate')).toContainText('Only what is chosen');
	await expect(full).toContainText('This is all of the line');
	const means = all.filter((q) => q.step === 900);
	expect(means.length).toBeGreaterThan(0);
	for (const q of means) expect(q.selection).toMatchObject([{ field: 'interface' }]);
});

test('flow records that are gone are not traffic that does not match', async ({ page }) => {
	await page.route('**/api/v1/flows', (route) =>
		change<Schema['FlowPage']>(route, (json) => {
			json.items = [];
			delete json.next;
			json.info.coverage = { ...json.info.coverage, status: 'none', share: null, notes: [GONE] };
		})
	);
	await open(page, '/explore/records?is=site:114');
	const list = panel(page, 'Flow records');
	await expect(list).toContainText(GONE);
	await expect(list).toContainText('Nothing is known of this period.');
	await expect(list).not.toContainText('No traffic matches');
});

test('a list by size says what is missing, because the page has no headline then', async ({
	page
}) => {
	await open(page, '/explore/conversations?over=bytes:1000000000', { scene: 'state=partial' });
	await expect(panel(page, 'Conversations')).toContainText(/s14-wan-r01 at S14 was silent/);
	// Where the headline says it, no panel says it again.
	await open(page, '/explore', { scene: 'state=partial' });
	await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
	await expect(page.getByText(/s14-wan-r01 at S14 was silent/)).toHaveCount(1);
});

test('a panel from the flow records says when it begins, where that is later than the page', async ({
	page
}) => {
	await answers(page, (a) => {
		if (a.columns[0] !== 'service') return;
		a.info.from = '2026-12-16T06:00:00Z';
		a.info.coverage = { ...a.info.coverage, status: 'incomplete', notes: [GONE] };
	});
	await open(page, '/explore?t=30d');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.fill('address:198.18.0.77');
	await box.press('Enter');
	await page.getByRole('link', { name: 'This address', exact: true }).click();
	await expect(panel(page, 'By service')).toContainText('Only from Dec 16, 01:00 on.');
	await expect(panel(page, 'By service')).toContainText(GONE);
	await expect(panel(page, 'Who it talks to')).not.toContainText('Only from');
});

test('"Most sent" is what was sent, also where the page shows inbound alone', async ({ page }) => {
	const all = asked<Schema['Query']>(page, 'query');
	await open(page, '/explore/rankings?by=near.site&order=out&dir=in');
	await expect(panel(page, 'Site: most sent')).toContainText('S01');
	expect(all.find((q) => q.order === 'out')?.direction).toBe('out');
});

test('both halves of the Sankey are about the same traffic, and come together', async ({
	page
}) => {
	const all = asked<Schema['Query']>(page, 'query');
	let slow = false;
	await page.route('**/api/v1/query', async (route) => {
		const q = route.request().postDataJSON() as Schema['Query'];
		if (slow && q.group_by?.join(' ') === 'near.site app') await later(3000);
		await route.continue();
	});
	await open(page, '/explore?is=far.site:201');
	const sankey = panel(page, 'Who talks to what');
	await expect(sankey.getByText('Region', { exact: true })).toBeVisible();
	const left = all.find((q) => q.group_by?.join(' ') === 'near.region app');
	const right = all.find((q) => q.group_by?.join(' ') === 'app far.site');
	expect(left?.selection).toEqual(right?.selection);
	slow = true;
	await sankey.getByRole('button', { name: /^West/ }).focus();
	await page.keyboard.press('Enter');
	await expect(page.getByRole('button', { name: /Region West/ }).first()).toBeVisible();
	// The regions are still there, with their own head, and dimmed.
	await expect(sankey).toHaveAttribute('aria-busy', 'true');
	await expect(sankey.getByText('Site', { exact: true })).toHaveCount(0);
	await expect(sankey.getByText('Site', { exact: true })).toBeVisible();
});

test('the headline of a host never has the place of the host before it', async ({ page }) => {
	let slow = false;
	await page.route('**/api/v1/explain/address/*', async (route) => {
		if (slow) await later(3000);
		await route.continue();
	});
	await open(page, '/explore');
	const hosts = panel(page, 'Busiest hosts');
	await hosts.getByRole('button', { name: /^s01-ws-010/ }).click();
	const lead = page.locator('.lead');
	await expect(lead).toContainText('198.18.0.0/24');
	slow = true;
	await hosts.getByRole('button', { name: /^s02-ws-011/ }).click();
	await expect(page.getByRole('heading', { level: 1 })).toContainText(/s02-ws-011|198\.18\.1\./);
	await expect(lead).not.toContainText('198.18.0.0/24', { timeout: 1000 });
	await expect(lead).toContainText('198.18.1.0/24');
});

test('"What changed" opens the comparison that it shows', async ({ page }) => {
	const all = asked<Schema['Query']>(page, 'query');
	await open(page, '/explore');
	await panel(page, 'What changed').getByRole('link', { name: 'Compare any two periods' }).click();
	await expect(panel(page, 'Two periods')).toContainText('This period');
	await expect
		.poll(() => all.findLast((q) => q.order === 'change' && q.limit === 12))
		.toMatchObject({ time: { preset: 'today' }, compare: { with: 'day-before' } });
});
