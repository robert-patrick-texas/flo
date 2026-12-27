/** Whose numbers a page shows, over which time, and what it does not know: found on a whole flo with a truth file. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { changes } from './admin.ts';
import { capacity } from './capacity.ts';
import { answers, noSidewaysScroll, open } from './open.ts';

type Schema = components['schemas'];
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
const head = (page: Page) => page.getByRole('heading', { level: 1 });

test('in and out of the sites never stand under the name of the other end', async ({ page }) => {
	await open(page, '/explore?is=far.site:201');
	await expect(head(page)).toContainText(/^All sites with DC1/);
	await expect(page).toHaveTitle(/All sites with DC1/);
	await open(page, '/explore?is=role:wan');
	await expect(head(page)).toContainText('WAN interfaces:');
	await expect(page.locator('.lead')).toContainText('It is no total of the enterprise.');
	await open(page, '/explore/rankings');
	await expect(panel(page, 'Site: in and out together')).toContainText('stands at the field site');
});

test('a complete answer keeps its notes', async ({ page }) => {
	const NOTE = 'So the total is the sum of the rows.';
	await answers(page, (a, q) => {
		if (q.group_by?.[0] === 'circuit') a.info.coverage.notes = [NOTE];
	});
	await open(page, '/explore/rankings?is=role:wan&by=circuit');
	const list = panel(page, 'Circuit: in and out together');
	await expect(list).toContainText(NOTE);
	await list.getByRole('button', { name: /^Menu/ }).click();
	await page.getByRole('button', { name: 'Explain these numbers' }).click();
	await expect(page.getByRole('dialog')).toContainText(`nothing is known to be missing. ${NOTE}`);
});

test('hosts by their contacts are one question, sent and received, without a place', async ({
	page
}) => {
	const asked: Schema['Query'][] = [];
	await answers(page, (a, q) => {
		if (q.measure !== 'hosts') return;
		asked.push(q);
		a.rest.count = 34313;
	});
	await open(page, '/explore');
	const list = panel(page, 'Hosts contacting the most hosts');
	await expect(list).toContainText('34,313 more');
	// Who only answers contacts nobody.
	const began = { field: 'initiator', op: 'is', values: ['near'] };
	expect(asked.map((q) => q.selection ?? [])).toEqual([[began]]);
	await page.getByRole('button', { name: 'Menu: Hosts contacting the most hosts' }).click();
	await page.getByRole('link', { name: 'Open at full size' }).click();
	await expect(panel(page, 'Host: sent to the most hosts')).toBeVisible();
	await expect.poll(() => asked.at(-1)?.selection).toEqual([began]);
	for (const [order, title, direction] of [
		['by-hosts', 'Host: received from the most hosts', 'in'],
		['hosts', 'Host: sent to the most hosts', 'out']
	] as const) {
		await open(page, `/explore/rankings?by=near.host&order=${order}`);
		await expect(panel(page, title).getByRole('listitem').first()).toBeVisible();
		expect(asked.at(-1)).toMatchObject({ direction, order: direction });
		expect(asked.at(-1)?.selection ?? []).toEqual([]);
	}
});

for (const path of [
	'/explore/line?is=interface:501',
	'/interfaces/501',
	'/routers/301',
	'/insight/capacity?is=circuit:1'
])
	test(`${path} says which hosts are here, and where a row goes`, async ({ page }) => {
		const asked: Schema['ConversationQuery'][] = [];
		const ranked: Schema['Query'][] = [];
		page.on('request', (r) => {
			if (r.url().endsWith('/conversations'))
				asked.push(r.postDataJSON() as Schema['ConversationQuery']);
			if (r.url().endsWith('/query')) ranked.push(r.postDataJSON() as Schema['Query']);
		});
		if (path.startsWith('/insight')) await capacity(page);
		await open(page, path);
		const hosts = page.getByRole('region', { name: /^Hosts at / });
		await expect(hosts).toContainText(/Traffic with an end at S\d+/);
		await expect(page.getByRole('region', { name: /^Hosts that S\d+ talks to$/ })).toBeVisible();
		await expect(page.getByRole('region', { name: 'Hosts here' })).toHaveCount(0);
		const near = expect.objectContaining({ field: 'near.site', op: 'is' }) as Schema['Term'];
		for (const by of ['near.host', 'far.host'])
			expect(ranked.findLast((q) => q.group_by?.[0] === by)?.selection).toContainEqual(near);
		if (path.startsWith('/insight')) return;
		const talks = panel(page, 'Conversations');
		await expect(talks.getByRole('columnheader', { name: '↑ To here' })).toBeVisible();
		expect(asked.at(-1)?.selection).toContainEqual(near);
	});

test('a direction that a router did report is not called unreported', async ({ page }) => {
	const routers = [{ kind: 'router', id: '322', name: 's22-wan-r01' }];
	await changes<Schema['ConversationPage']>(page, '/conversations', (p) => {
		p.one_way = 9638;
		p.add_router = routers as Schema['Ref'][];
	});
	await open(page, '/explore/conversations');
	const list = panel(page, 'Conversations');
	await expect(list).toContainText('9,638 show one direction only, as multicast always does.');
	await expect(list).toContainText('These routers reported the other one of some: s22-wan-r01.');
	await list.getByRole('button', { name: 'Show what s22-wan-r01 saw' }).click();
	await expect(page).toHaveURL(/is=router(:|%3A)322/);
});

test('a step that the period cuts is no fall of the traffic', async ({ page }) => {
	await answers(page, (a) => {
		if (!a.start || a.info.step !== 300) return;
		a.info.to = new Date(Date.parse(a.info.to) - 180_000).toISOString();
	});
	await open(page, '/explore/time?m=bytes&t=24h');
	await expect(page.getByText('Last point: 2 minutes of 5 minutes').first()).toBeVisible();
	await open(page, '/explore/time?t=24h');
	await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
	await expect(page.getByText('Last point')).toHaveCount(0);
});

test('a period without a point has no green strip', async ({ page }) => {
	await answers(page, (a) => {
		if (!a.start) return;
		Object.assign(a, { points: 0, covered: [] });
		a.info.from = a.info.to;
	});
	await open(page, '/explore?t=20280101T0000/20280102T0000');
	await expect(page.locator('.slider rect.unknown')).toHaveCount(1);
	await expect(page.locator('.slider rect.ok')).toHaveCount(0);
	await expect(page.locator('.bar .time')).toHaveText(
		'Dec 31, 2027, 19:00 to Jan 1, 2028, 19:00 EST'
	);
});

test('a search that finds nothing is not good news', async ({ page }) => {
	for (const list of ['interfaces', 'ranges'])
		await changes<{ items: unknown[]; total: number }>(page, `/${list}?*`, (l) =>
			Object.assign(l, { items: [], total: 0 })
		);
	await open(page, '/admin/interfaces?role=not-set');
	await expect(page.getByText('Every interface has a role.')).toBeVisible();
	await page.getByLabel('Find an interface').fill('s01-wan');
	await expect(page.getByText('No interface has "s01-wan" in it.')).toBeVisible();
	await expect(page.getByText('Every interface has a role.')).toHaveCount(0);
	await open(page, '/admin/addresses?quiet=1');
	await expect(page.getByText('Every range had traffic')).toBeVisible();
	await page.getByLabel('Find a range or an address').fill('192.0.2.1');
	await expect(page.getByText('No range matches.')).toBeVisible();
});

test('nothing is wider than a small phone, or than its panel', async ({ page }) => {
	const long = { code: 'C'.repeat(32), name: 'N'.repeat(120) };
	await open(page, '/explore/compare', { width: 320 });
	await expect(panel(page, 'Two periods')).toContainText('This period');
	await noSidewaysScroll(page);
	await changes<Schema['SiteList']>(page, '/sites?*', (l) => {
		for (const s of l.items.slice(0, 1))
			Object.assign(s, long, { latitude: null, longitude: null });
	});
	for (const width of [1400, 390]) {
		await open(page, '/explore', { width });
		await expect(page.getByText('Not on the map')).toBeVisible();
		await noSidewaysScroll(page);
	}
});

test('the squares of the built-in dashboard are all in view', async ({ page }) => {
	await answers(page, (a) => {
		const [row] = a.rows;
		if (a.columns[0] !== 'far.site_kind' || !row) return;
		a.rows = a.rows.slice(0, 3);
		a.rest = { count: 3, row: { ...row, key: [] } };
	});
	await open(page, '/dashboards/100', { width: 1440 });
	const box = panel(page, 'Kind of site at the other end').locator('.waffle');
	await expect(box).toContainText('3 more');
	const over = await box.evaluate((e) => {
		let up = e.parentElement;
		while (up && getComputedStyle(up).overflowY !== 'auto') up = up.parentElement;
		return up ? up.scrollHeight - up.clientHeight : 0;
	});
	expect(over).toBeLessThanOrEqual(0);
});
