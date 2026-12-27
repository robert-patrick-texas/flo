/** Insight: Security. What it is about, how many contacts there are, and what a person keeps of them. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { investigation, remember } from './investigations.ts';
import { accessible, answers, noSidewaysScroll, open } from './open.ts';

type Schema = components['schemas'];
const HERE = '/insight/security';
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });

/** Changes one answer on its way to the page. */
const change = <T>(page: Page, path: string, how: (json: T) => void) =>
	page.route(`**/api/v1/${path}`, async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as T;
		how(json);
		await route.fulfill({ response, json });
	});

test('the page shows its selection and its period, and both can be changed there', async ({
	page
}) => {
	await open(page, `${HERE}?is=site:101&t=24h`);
	await expect(page.getByRole('region', { name: 'Selection' })).toBeVisible();
	const title = page.getByRole('heading', { level: 1 });
	await expect(title).toContainText(/^S01.*: \d+ contact/);
	await expect(page.locator('.lead')).toContainText('Dec 26, 09:00 to 10:00 EST');
	await accessible(page);
	// The list of ranges is not about any traffic.
	await page.getByRole('button', { name: 'Watched ranges', exact: true }).click();
	await expect(title).toHaveText('Watched and threat ranges');
	await expect(page.locator('.lead')).toContainText('The selection does not narrow it.');
});

test('a list that is cut has no exact count of what came last', async ({ page }) => {
	await change<Schema['Contacts']>(page, 'security/contacts', (json) => {
		const [one] = json.items;
		if (!one) throw new Error('the mock API has no contact');
		const at = (n: number, kind: 'threat' | 'watched'): Schema['Contact'] => ({
			...one,
			host: { ...one.host, address: `198.18.${n >> 8}.${n & 255}` },
			watch: { ...one.watch, class: kind },
			verdict: 'through'
		});
		json.items = Array.from({ length: 1000 }, (_, n) => at(n, n === 0 ? 'threat' : 'watched'));
	});
	await open(page, HERE);
	const tiles = page.getByRole('group', { name: /What the firewall did/ });
	await expect(tiles.getByRole('button', { name: /With a watched range/ })).toContainText(
		/at least\s+999/
	);
	await expect(tiles.getByRole('button', { name: /Got through/ })).not.toContainText('at least');
	await expect(page.getByRole('heading', { level: 1 })).toHaveText(
		'1 contact with a threat got through the firewall'
	);
});

test('each list is kept in an investigation, or in a file', async ({ page }) => {
	await open(page, `${HERE}?t=24h`);
	const menu = async (name: string): Promise<void> => {
		await page.getByRole('button', { name: `Menu: ${name}`, exact: true }).click();
	};
	await menu('Contacts');
	await page.getByRole('button', { name: 'Pin to an investigation' }).click();
	await expect(page.getByRole('dialog', { name: 'Pin to an investigation' })).toBeVisible();
	await page.keyboard.press('Escape');
	await page.getByRole('button', { name: 'Unusual traffic' }).click();
	for (const name of [
		'Hosts that contact many others',
		'The busiest of them',
		'Hosts that send unusually much',
		'New destinations',
		'Rare ports'
	]) {
		await menu(name);
		await expect(page.getByRole('button', { name: 'Pin to an investigation' })).toBeVisible();
		const file = page.waitForEvent('download');
		await page.getByRole('button', { name: 'Save these numbers as CSV' }).click();
		expect((await file).suggestedFilename()).toMatch(/\.csv$/);
	}
});

test('a pin of one tile has the contacts of that tile', async ({ page }) => {
	const store = await remember(page, investigation());
	await open(page, `${HERE}?t=24h&verdict=blocked`);
	await page.getByRole('button', { name: 'Menu: Stopped on its way in', exact: true }).click();
	await page.getByRole('button', { name: 'Pin to an investigation' }).click();
	await page.getByRole('button', { name: 'Pin it' }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	expect(store.all[0]?.pins[0]).toMatchObject({ source: 'listContacts', visual: 'blocked' });
});

test('a silent router is no "nothing happened"', async ({ page }) => {
	const lost = (json: { items: unknown[]; info: Schema['Info'] }): void => {
		json.items = [];
		json.info.coverage = { ...json.info.coverage, status: 'incomplete', share: 0.5 };
	};
	await change(page, 'security/fan-out', lost);
	await change(page, 'security/new-destinations', lost);
	await open(page, `${HERE}?view=patterns&is=site:107`);
	const known = 'No traffic in the part of the period that is known.';
	for (const name of ['Hosts that contact many others', 'Hosts that send unusually much'])
		await expect(panel(page, name)).toContainText(known);
	await expect(panel(page, 'New destinations').first()).toContainText(
		'No new destination is known in the part of the period that has data.'
	);
});

test('a long list shows its first rows, so that the keyboard soon comes to the next one', async ({
	page
}) => {
	await change<Schema['FanOuts']>(page, 'security/fan-out', (json) => {
		const [one] = json.items;
		if (!one) throw new Error('the mock API has no host');
		json.items = Array.from({ length: 120 }, (_, n) => ({
			...one,
			host: { ...one.host, address: `198.18.1.${n}` }
		}));
	});
	await open(page, `${HERE}?view=patterns`);
	const list = panel(page, 'Hosts that send unusually much');
	const rows = list.locator('tbody tr');
	await expect(rows).toHaveCount(50);
	await expect(list).toContainText('50 of 120 shown.');
	const more = list.getByRole('button', { name: /^Show more/ });
	await more.press('Enter');
	await expect(rows).toHaveCount(100);
	await more.press('Enter');
	await expect(rows).toHaveCount(120);
	await expect(more).toBeFocused();
	await accessible(page);
});

test('a reader pins nothing', async ({ page }) => {
	await open(page, HERE, { scene: 'role=read-only' });
	await page.getByRole('button', { name: 'Menu: Rare ports' }).click();
	await expect(page.getByRole('button', { name: 'Save these numbers as CSV' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Pin to an investigation' })).toHaveCount(0);
});

test('a phone shows which host has a new destination', async ({ page }) => {
	await open(page, `${HERE}?view=patterns`, { width: 390 });
	const list = panel(page, 'New destinations').getByRole('table');
	const host = await list.getByRole('columnheader', { name: 'Host' }).boundingBox();
	expect(host?.width).toBeGreaterThan(100);
	const wide = await list.evaluate((t) => t.scrollWidth - (t.parentElement?.clientWidth ?? 0));
	expect(wide).toBeLessThanOrEqual(0);
	await noSidewaysScroll(page);
	await open(page, HERE, { width: 390 });
	const contact = panel(page, 'Contacts').getByRole('columnheader', { name: 'Host' });
	expect((await contact.boundingBox())?.width).toBeGreaterThan(90);
});

for (const width of [1440, 390])
	test(`the hours of the week do not cover each other at ${width} points`, async ({ page }) => {
		const days = ['Mon', 'Tues', 'Wednes', 'Thurs', 'Fri', 'Satur', 'Sun'];
		await answers(page, (a) => {
			if (!a.columns.includes('hour')) return;
			for (const { key } of a.rows)
				for (const [i, k] of key.entries())
					k.name =
						a.columns[i] === 'hour'
							? `${k.id.padStart(2, '0')}:00`
							: `${days[Number(k.id) - 1] ?? ''}day`;
		});
		await open(page, `${HERE}?view=patterns`, { width });
		const heads = panel(page, 'By hour and weekday').locator('thead th');
		await expect(heads).toHaveCount(25);
		const places = await heads.evaluateAll((all) =>
			all.slice(1).map((th) => {
				const range = document.createRange();
				range.selectNodeContents(th.querySelector('.short') ?? th);
				const { left, right } = range.getBoundingClientRect();
				return { left, right };
			})
		);
		for (const [i, p] of places.entries())
			expect(p.left, `hour ${i}`).toBeGreaterThanOrEqual(places[i - 1]?.right ?? 0);
		const day = panel(page, 'By hour and weekday').getByRole('rowheader').first();
		await expect(day.locator('.short')).toHaveText('Mon');
		expect(await day.evaluate((th) => th.scrollWidth - th.clientWidth)).toBeLessThanOrEqual(0);
	});
