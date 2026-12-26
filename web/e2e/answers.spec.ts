/** Answers that are old, late, or not whole: the page never says more than it knows. */
import { expect, test, type Page, type Route } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { open } from './open.ts';

type Schema = components['schemas'];
const chart = (page: Page) => page.getByRole('slider', { name: 'Traffic by application.' });
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true }).first();
const asked = (route: Route) => route.request().postDataJSON() as Schema['Query'];

/** Changes each answer about flows on its way to the page. */
const answers = (page: Page, change: (a: Schema['Answer'], q: Schema['Query']) => void) =>
	page.route('**/api/v1/query', async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as Schema['Answer'];
		change(json, asked(route));
		await route.fulfill({ response, json });
	});
/** Holds back all answers from now on. The function lets them go. */
async function hold(page: Page): Promise<() => void> {
	let go = (): void => undefined;
	const held = new Promise<void>((done) => (go = done));
	await page.route('**/api/v1/query', async (route) => {
		await held;
		await route.fallback();
	});
	return go;
}
/** GET /live says each 300 ms how new the data is. */
async function live(page: Page, event: () => string): Promise<void> {
	await page.route('**/api/v1/live', (route) =>
		route.fulfill({ contentType: 'text/event-stream', body: `retry: 300\n${event()}\n\n` })
	);
}
const explain = async (page: Page, title: string) => {
	await panel(page, title)
		.getByRole('button', { name: `Menu: ${title}` })
		.click();
	await page.getByRole('button', { name: 'Explain these numbers' }).click();
	return page.getByRole('dialog');
};

test('the day the clock goes forward is drawn', async ({ page }) => {
	const by = Date.parse('2027-03-14T11:00:00Z') - Date.parse('2026-12-26T14:58:00Z');
	const move = (text: string): string =>
		text.replace(/"(\d{4}-\d\d-\d\dT[\d:.]+Z)"/g, (_, t: string) =>
			JSON.stringify(new Date(Date.parse(t) + by).toISOString())
		);
	await answers(page, (a) => Object.assign(a, JSON.parse(move(JSON.stringify(a)))));
	await open(page, '/parts?t=6h');
	await expect(chart(page)).toBeVisible();
	await expect(
		panel(page, 'Traffic by application').locator('text.tick', { hasText: '03:00' })
	).toBeVisible();
});

test('what was excluded is out of every chart, also of the one about it', async ({ page }) => {
	const terms: unknown[] = [];
	await answers(page, (_, q) => terms.push(q.selection));
	await open(page, '/parts?not=app:106');
	await expect(chart(page)).toBeVisible();
	await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
	for (const t of terms) expect(t).toEqual([{ field: 'app', op: 'not', values: ['106'] }]);
});

test('the same term twice is one chip', async ({ page }) => {
	await open(page, '/parts?is=site:101&is=site:101');
	await expect(chart(page)).toBeVisible();
	await expect(page.getByRole('button', { name: /, remove/ })).toHaveCount(1);
});

test('a full selection takes no more, and says so', async ({ page }) => {
	const ports = Array.from({ length: 50 }, (_, i) => `not=port:${i + 1}`).join('&');
	await open(page, `/parts?${ports}`);
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.fill('S01');
	await box.press('Enter');
	await expect(page.getByText('A selection has 50 terms at most.')).toBeVisible();
	await expect(box).toHaveValue('S01');
	await open(page, `/parts?${ports}&is=site:101`);
	await expect(page.getByText('This address has more than 50 terms.')).toBeVisible();
});

test('nothing is said about a selection before its answer is here', async ({ page }) => {
	await answers(page, (a, q) => {
		if (q.selection?.length) a.rows = [];
	});
	await open(page, '/parts?is=site:114');
	const text = panel(page, 'Traffic by application').getByText('No traffic matches.');
	await expect(text).toContainText('Remove Site S14');
	const go = await hold(page);
	await page.getByRole('button', { name: /Site S14 .*, remove/ }).click();
	await expect(text).toHaveCount(0);
	await expect(page.getByText('No traffic in this period.')).toHaveCount(0);
	go();
	await expect(chart(page)).toBeVisible();
});

test('a cell without data is hatched, and never a measured 0', async ({ page }) => {
	await answers(page, (a, q) => {
		const row = q.kind === 'cross' && q.group_by?.[1] === 'far.site' ? a.rows[0] : undefined;
		if (row) row.in = row.out = null;
	});
	await open(page, '/parts');
	const table = panel(page, 'Networks by application');
	await expect(table.locator('.void.hatched')).toHaveCount(1);
	await expect(panel(page, 'By hour and weekday').locator('.void.hatched')).toHaveCount(0);
});

test('nobody can narrow to what was cut from a cross', async ({ page }) => {
	await answers(page, (a, q) => {
		if (q.kind !== 'cross' || q.group_by?.[0] !== 'app') return;
		const last = a.rows.at(-1)?.key[0]?.id;
		for (const row of a.rows)
			if (row.key[0]?.id === last) row.key[0] = { id: '', name: 'Cut off', rest: true };
	});
	await open(page, '/parts');
	const name = page.getByRole('button', { name: /^Cut off/ });
	await expect(name).toHaveAttribute('aria-disabled', 'true');
	await name.focus();
	await page.keyboard.press('Enter');
	const row = panel(page, 'Networks by application').locator('tbody tr').first();
	await expect(row.locator('td').last().locator('button')).toHaveCount(0);
	await expect(row.locator('td button').first()).toBeVisible();
	expect(new URL(page.url()).search).toBe('');
});

test('hours stand in the order of the day', async ({ page }) => {
	await answers(page, (a, q) => {
		if (q.group_by?.[1] !== 'hour') return;
		for (const row of a.rows) row.in = row.out = 1e9 / (1 + Math.abs(14 - Number(row.key[1]?.id)));
	});
	await open(page, '/parts');
	const heads = panel(page, 'By hour and weekday').locator('thead th .long');
	await expect(heads).toHaveCount(24);
	const names = (await heads.allTextContents()).map(Number);
	expect(names).toEqual([...names].sort((a, b) => a - b));
});

test('a rest and a site that nobody knows are no zeros', async ({ page }) => {
	await answers(page, (a, q) => {
		a.rest.row.in = a.rest.row.out = null;
		if (q.limit === 500) for (const row of a.rows.slice(0, 2)) row.in = row.out = null;
	});
	await open(page, '/parts');
	await expect(panel(page, 'Busiest sites').locator('.key b')).toHaveText(/more, no data$/);
	const map = panel(page, 'Sites and data centers');
	await expect(map.locator('.place.none')).toHaveCount(2);
	await expect(map.getByText('No data', { exact: true })).toBeVisible();
});

test('a direction that nobody asked for is not there, and is no gap', async ({ page }) => {
	await open(page, '/parts?dir=in');
	await expect(chart(page)).toBeVisible();
	const started = page.getByRole('table', { name: 'Who started what' });
	await expect(started).toContainText('Inbound');
	await expect(started).not.toContainText(/Outbound|no data/);
	await expect(started).toContainText('Started at the other end');
	const row = panel(page, 'Busiest sites').locator('li button').first();
	await expect(row).toHaveAttribute('title', /^[\d.]+ \wbps in$/);
	const go = await hold(page);
	await page.getByRole('button', { name: 'In and out', exact: true }).click();
	await expect(page.getByRole('group', { name: 'Values' })).not.toContainText('no data');
	await expect(page.locator('[data-gap]')).toHaveCount(0);
	go();
	await expect(page.getByRole('group', { name: 'Values' })).toContainText('↓ Out');
});

test('each change says what it was before, and whether it is sure', async ({ page }) => {
	await open(page, '/parts');
	const changed = panel(page, 'What changed');
	await expect(changed).toContainText('Both periods are complete.');
	await expect(changed.locator('.was').first()).toHaveText(/bps before, .*bps now$/);
	await page.goto('about:blank');
	await open(page, '/parts', { scene: 'state=partial' });
	await expect(changed.locator('.was').first()).toHaveText(/bps now, not sure$/);
});

test('old numbers keep the name of their own traffic and period', async ({ page }) => {
	await open(page, '/parts?t=1h');
	await expect(chart(page)).toBeVisible();
	await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
	const time = page.locator('.bar .time');
	await expect(time).toHaveText(/ to /);
	let shares = 0;
	page.on('request', (r) => void (shares += Number(r.url().endsWith('/shares'))));
	const go = await hold(page);
	await panel(page, 'Busiest sites').locator('li button').first().click();
	await expect(page.getByRole('button', { name: /Site .*, remove/ })).toBeVisible();
	const dialog = await explain(page, 'Traffic by application');
	await expect(dialog).toContainText('Everything');
	await page.keyboard.press('Escape');
	await page.getByRole('button', { name: 'Last hour' }).click();
	await page.getByRole('button', { name: 'Last 7 days' }).click();
	await expect(time).toHaveText('');
	await page.getByRole('button', { name: 'Share' }).click();
	const link = page.getByRole('textbox', { name: 'Link' });
	await expect(link).toHaveValue('');
	expect(shares).toBe(0);
	const body = page.waitForRequest('**/api/v1/shares');
	go();
	const { focus } = (await body).postDataJSON() as Schema['ShareInput'];
	const { from = '', to = '' } = focus.time;
	expect(Date.parse(to) - Date.parse(from)).toBeGreaterThan(6 * 86_400_000);
	await expect(link).toHaveValue(/\/s\/\w+$/);
});

test('a link that follows the clock has the whole period, and one view has one link', async ({
	page
}) => {
	const made: Schema['ShareInput'][] = [];
	let go = (): void => undefined;
	const held = new Promise<void>((done) => (go = done));
	await page.route('**/api/v1/shares', async (route) => {
		const body = route.request().postDataJSON() as Schema['ShareInput'];
		made.push(body);
		// The first answer comes last.
		if (body.exact) await held;
		await route.fulfill({
			status: 201,
			json: { ...body, code: 'x', url: body.exact ? '/s/exact' : '/s/follows', changed: [] }
		});
	});
	await open(page, '/parts?t=24h');
	await expect(chart(page)).toBeVisible();
	await page.getByRole('button', { name: 'Zoom in', exact: true }).click();
	await expect(page).toHaveURL(/&z=/);
	const share = page.getByRole('button', { name: 'Share' });
	const link = page.getByRole('textbox', { name: 'Link' });
	await share.click();
	await expect.poll(() => made.length).toBe(1);
	await page.getByRole('button', { name: 'Follow the clock' }).click();
	await expect(link).toHaveValue(/\/s\/follows$/);
	expect(made[1]).toMatchObject({ exact: false, focus: { time: { last: '24h' } } });
	const late = page.waitForResponse('**/api/v1/shares');
	go();
	await late;
	await expect(link).toHaveValue(/\/s\/follows$/);
	await page.getByRole('button', { name: 'These exact times' }).click();
	await expect(link).toHaveValue(/\/s\/exact$/);
	await page.keyboard.press('Escape');
	await share.click();
	await expect(link).toHaveValue(/\/s\/exact$/);
	expect(made).toHaveLength(2);
});

test('new data does not take away what a person types into the period', async ({ page }) => {
	let newest = '2026-12-26T15:00:20Z';
	await live(page, () => `event: newest\ndata: {"newest":"${newest}"}`);
	await answers(page, (a) => {
		if (newest.includes('15:05')) a.info.to = '2026-12-26T15:03:00Z';
	});
	await open(page, '/parts?t=1h');
	await expect(chart(page)).toBeVisible();
	await page.getByRole('button', { name: 'Last hour' }).click();
	const from = page.getByLabel('From', { exact: true });
	await expect(from).toHaveValue('2026-12-26T08:58');
	await from.fill('2026-12-20T08:00');
	newest = '2026-12-26T15:05:20Z';
	await expect(page.locator('.bar .time')).toHaveText(/ to 10:03 EST$/);
	await expect(from).toHaveValue('2026-12-20T08:00');
});

test('a tab that nobody looks at asks nothing, and catches up when it is shown', async ({
	page
}) => {
	let count = 0;
	let event = ': nothing yet';
	page.on('request', (r) => void (count += Number(r.url().endsWith('/api/v1/query'))));
	await page.addInitScript(() =>
		Object.defineProperty(document, 'hidden', {
			get: () => 'hide' in document.documentElement.dataset
		})
	);
	await live(page, () => event);
	await open(page, '/parts');
	await expect(chart(page)).toBeVisible();
	await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
	const show = (hidden: boolean) =>
		page.evaluate((hide) => {
			if (hide) document.documentElement.dataset['hide'] = '';
			else delete document.documentElement.dataset['hide'];
			document.dispatchEvent(new Event('visibilitychange'));
		}, hidden);
	await show(true);
	const before = count;
	event = 'event: settings\ndata: {}';
	await page.waitForResponse('**/api/v1/live');
	await page.waitForResponse('**/api/v1/live');
	await page.waitForResponse('**/api/v1/live');
	expect(count).toBe(before);
	event = ': nothing more';
	await page.waitForResponse('**/api/v1/live');
	await page.waitForResponse('**/api/v1/live');
	await show(false);
	await expect.poll(() => count).toBeGreaterThan(before);
});
