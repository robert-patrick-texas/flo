/** Insight, Path: the routers of both ways in their order, what is a guess, and what is not known. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, changes, headline, noSidewaysScroll, open } from './open.ts';

type Schema = components['schemas'];
type Path = Schema['PathAnswer'];
const BOTH = '/insight/path?is=site:101&is=far.site:201';
const ref = (kind: string, id: string, name: string): Schema['Ref'] => ({ kind, id, name });
const hop = (id: string, router: string, site: string, more: Partial<Schema['Hop']> = {}) => ({
	router: ref('router', id, router),
	site: ref('site', '101', site),
	in_interface: ref('interface', '501', 'Te0/0/1'),
	out_interface: ref('interface', '502', 'Te0/0/0'),
	bytes: 6_000_000,
	share: 1,
	sure: true,
	beside: false,
	only: false,
	little: false,
	...more
});
const r1 = hop('1', 's01-wan-r01', 'S01');
const r2 = hop('2', 's02-wan-r01', 'S02', {
	bytes: 3_000_000,
	share: 0.5,
	sure: false,
	only: true
});
const hub = hop('3', 'dc1-hub-r01', 'DC1');
const twoWays = (p: Path): void => {
	p.out = { hops: [r1, r2, hub], inferred: 'From next hops and the addresses of interfaces.' };
	p.in = { hops: [hub, r1], inferred: 'From next hops and the addresses of interfaces.' };
	p.differ = true;
	p.settles_seconds = 900;
	p.changes = [
		{
			at: '2026-12-26T14:20:00Z',
			direction: 'out',
			from: [r1.router, hub.router],
			to: [r1.router, r2.router, hub.router]
		}
	];
};
/** Changes the answers about a path on their way, and gives the questions. */
async function paths(page: Page, change: (p: Path) => void): Promise<Schema['PathQuery'][]> {
	const asked: Schema['PathQuery'][] = [];
	await changes<Path>(page, '/path', (json, r) => {
		asked.push(r.postDataJSON() as Schema['PathQuery']);
		change(json);
	});
	return asked;
}
const hops = (page: Page, way: string) =>
	page.getByRole('region', { name: new RegExp(`^${way}: `) }).locator('.hop > a');

test('both ways in their order, with what only one of them has', async ({ page }) => {
	const asked = await paths(page, twoWays);
	await open(page, BOTH + '&is=app:106&dir=in');
	await expect(headline(page)).toContainText(
		'much of the traffic takes other routers on the way back'
	);
	await expect(hops(page, 'Out')).toHaveText(['s01-wan-r01', 's02-wan-r01', 'dc1-hub-r01']);
	await expect(hops(page, 'In')).toHaveText(['dc1-hub-r01', 's01-wan-r01']);
	const odd = page.locator('.hop', { hasText: 's02-wan-r01' });
	await expect(odd).toContainText('Only this way');
	await expect(odd).toContainText('Its place is a guess');
	await expect(odd).toContainText('50%');
	await expect(page.getByText('Only this way')).toHaveCount(1);
	await expect(hops(page, 'Out').first()).toHaveAttribute('href', /^\/routers\/1\b/);
	// The near end stands at the left of both ways.
	const at = async (way: string, i: number) => (await hops(page, way).nth(i).boundingBox())?.x ?? 0;
	expect(await at('Out', 0)).toBeLessThan(await at('Out', 2));
	expect(await at('In', 1)).toBeLessThan(await at('In', 0));
	// The direction of the other pages is not sent: a path has both.
	expect(asked[0]).toMatchObject({
		near: 'site/101',
		far: 'site/201',
		selection: [{ field: 'app', values: ['106'] }]
	});
	expect(asked[0]).not.toHaveProperty('direction');

	const changed = page.getByRole('region', { name: 'When a route changed', exact: true });
	await expect(changed).toContainText('s01-wan-r01, s02-wan-r01, dc1-hub-r01');
	await changed.getByRole('button', { name: /^Closer/ }).click();
	await expect(page).toHaveURL(/z=20261226T1405(\/|%2F)20261226T1435/);

	await page.getByRole('button', { name: 'Table: The way each direction took' }).click();
	await expect(page.getByRole('table').first()).toContainText('2, a guess');
});

test('routers that share the traffic stand in one place, with one arrow', async ({ page }) => {
	const second = hop('4', 's01-wan-r02', 'S01', { bytes: 5_000_000, share: 0.8, beside: true });
	await paths(page, (p) => {
		twoWays(p);
		p.out.hops = [r1, second, hub];
	});
	await open(page, BOTH);
	const out = page.getByRole('region', { name: /^Out: / });
	await expect(out.locator('.place')).toHaveCount(2);
	await expect(out.locator('.place').first()).toContainText('Side by side');
	await expect(out.locator('.place').first().locator('.hop > a')).toHaveText([
		's01-wan-r01',
		's01-wan-r02'
	]);
	// The server says which router only one way has. The page has no rule of its own.
	await expect(page.getByText('Only this way')).toHaveCount(0);
	await accessible(page);
	await page.screenshot({ path: 'test-results/path-side-by-side.png', fullPage: true });
});

test('each gateway is a way of its own, with its share', async ({ page }) => {
	const far = hop('5', 'dc2-inside-r01', 'DC2');
	const mute = hop('6', 'dc1-hub-r02', 'DC1');
	await paths(page, (p) => {
		twoWays(p);
		p.out.hops = [r1, hub, far, mute];
		p.out.gateways = [
			{ gateway: ref('site', '201', 'DC1'), bytes: 3_000_000, share: 0.5, hops: [r1, hub] },
			{ gateway: ref('site', '202', 'DC2'), bytes: 2_400_000, share: 0.4, hops: [r1, far] },
			{ gateway: ref('site', '0', 'Not seen'), bytes: 600_000, share: 0.1, hops: [r1, mute] }
		];
	});
	await open(page, '/insight/path?is=site:101&is=far.site:1');
	const out = page.getByRole('region', { name: /^Out: / });
	await expect(out.getByRole('heading', { level: 4 })).toHaveText([
		/By DC1\s*50%, 3.00 MB/,
		/By DC2\s*40%, 2.40 MB/,
		/Not seen at a firewall\s*10%, 600 kB/
	]);
	await expect(hops(page, 'Out')).toHaveText([
		's01-wan-r01',
		'dc1-hub-r01',
		's01-wan-r01',
		'dc2-inside-r01',
		's01-wan-r01',
		'dc1-hub-r02'
	]);
	await expect(
		page.getByRole('region', { name: /^In: / }).getByRole('heading', { level: 4 })
	).toHaveCount(0);
	await accessible(page);
	await page.screenshot({ path: 'test-results/path-by-gateway.png', fullPage: true });
});

test('a router that the other way passes with little traffic is not called one of this way alone', async ({
	page
}) => {
	await paths(page, (p) => {
		twoWays(p);
		p.out.hops = [r1, { ...r2, little: true }, hub];
		p.in.hops = [hub, { ...r2, only: false, bytes: 90_000, share: 0.03 }, r1];
	});
	await open(page, BOTH);
	await expect(page.getByText('Only this way')).toHaveCount(0);
	await expect(page.locator('.hop', { hasText: 'Mostly this way' })).toContainText('s02-wan-r01');
	await expect(page.getByText('Mostly this way')).toHaveCount(1);
	await accessible(page);
});

test('what is not known is not called the same', async ({ page }) => {
	await paths(page, (p) => {
		twoWays(p);
		p.differ = null;
		p.out.hops = [r1, { ...r2, only: false }, hub];
		p.changes = [];
	});
	await open(page, BOTH);
	await expect(headline(page)).toContainText('flo cannot tell whether both ways are the same');
	await expect(page.getByText('Only this way')).toHaveCount(0);
	await expect(
		page.getByText(
			'No change was seen in this period. A new route counts once it has lasted 15 minutes.'
		)
	).toBeVisible();
});

test('without two ends it lists the sites whose ways differ, and one click shows a path', async ({
	page
}) => {
	const asked = await paths(page, twoWays);
	await open(page, '/insight/path');
	await expect(headline(page)).toHaveText('1 pair of sites uses other routers for the way back');
	await page.getByRole('button', { name: /show the path$/ }).click();
	await expect(headline(page)).toContainText(
		'much of the traffic takes other routers on the way back'
	);
	expect(asked.at(-1)?.near).toMatch(/^site\/\d+$/);
	await page.goBack();
	await expect(headline(page)).toContainText('1 pair of sites');
});

test('two ends are chosen by name, and one of them again', async ({ page }) => {
	const asked = await paths(page, twoWays);
	await open(page, '/insight/path');
	await page.getByRole('button', { name: 'From: choose' }).click();
	await page.getByRole('combobox', { name: 'From: find a site' }).fill('S01');
	await page.getByRole('option', { name: 'S01' }).first().click();
	await page.getByRole('button', { name: 'To: choose' }).click();
	await page.getByRole('option', { name: 'Outside' }).click();
	await expect(headline(page)).toContainText('outside:');
	// The names of the ends stand there before the question goes.
	await expect.poll(() => asked.at(-1)).toMatchObject({ near: 'site/101', far: 'site/1' });
	await page.getByRole('button', { name: /^To: / }).click();
	await page.getByRole('combobox', { name: 'To: find a site' }).fill('S02');
	await page.getByRole('option', { name: 'S02' }).first().click();
	await expect.poll(() => asked.at(-1)?.far).toBe('site/102');
	expect(asked.at(-1)?.near).toBe('site/101');
});

test('the keys choose an end, as in the pickers of the selection', async ({ page }) => {
	const asked = await paths(page, twoWays);
	await open(page, '/insight/path');
	await page.getByRole('button', { name: 'From: choose' }).click();
	await page.keyboard.type('S01');
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/is=site(:|%3A)101/);
	await page.getByRole('button', { name: 'To: choose' }).click();
	await expect(page.getByRole('option').first()).toHaveAttribute('aria-selected', 'true');
	await page.keyboard.press('ArrowDown');
	await expect(page.getByRole('option').nth(1)).toHaveAttribute('aria-selected', 'true');
	await page.keyboard.press('ArrowUp');
	await page.keyboard.press('Enter');
	await expect.poll(() => asked.at(-1)?.far).toBe('site/1');
	await expect(page.getByRole('combobox', { name: 'To: find a site' })).toHaveCount(0);
});

test('two hosts from the search box stay out of the address', async ({ page }) => {
	const asked = await paths(page, twoWays);
	// The mock API does not know the arrow. A real flo makes these two terms of it.
	await page.route('**/api/v1/search/parse', async (route) => {
		const end = (field: string, value: string) => ({ field, op: 'is', values: [value] });
		const terms = [end('near.host', '198.18.0.10'), end('far.host', '198.18.4.10')];
		const chips = terms.map((term) => ({ term, label: term.values[0], restricted: false }));
		await route.fulfill({ json: { terms, chips, mistakes: [] } });
	});
	await open(page, '/insight/path');
	await page.getByRole('combobox', { name: 'Search' }).fill('198.18.0.10 <-> 198.18.4.10');
	await page.keyboard.press('Enter');
	await expect.poll(() => asked.at(-1)?.near).toBe('198.18.0.10');
	expect(asked.at(-1)?.far).toBe('198.18.4.10');
	expect(page.url()).not.toContain('198.18');
});

test('a router in the selection is left out, and the page says so', async ({ page }) => {
	const asked = await paths(page, twoWays);
	await open(page, BOTH + '&is=router:301');
	await expect(page.getByText('so that part of the selection is left out')).toBeVisible();
	await expect.poll(() => asked[0]?.selection).toEqual([]);
});

test('it can fail, be incomplete, and be empty', async ({ page, context }) => {
	await open(page, BOTH, { scene: 'state=failed,only=getPath' });
	await expect(page.getByRole('alert').first()).toContainText('The flow database does not answer.');
	await context.clearCookies();
	await open(page, BOTH, { scene: 'state=partial,only=getPath' });
	await expect(page.locator('.partial')).toBeVisible();
	await paths(page, (p) => {
		p.out.hops = [];
		p.in.hops = [];
		p.changes = [];
		p.differ = null;
	});
	await page.reload();
	await expect(headline(page)).toContainText('no router saw this traffic');
});

for (const [theme, width] of [
	['light', 1440],
	['dark', 1440],
	['federal', 1440],
	['light', 768],
	['dark', 390]
] as const)
	test(`it reads well in ${theme} at ${width}`, async ({ page }) => {
		await paths(page, twoWays);
		await open(page, BOTH, { theme, width });
		await expect(hops(page, 'In')).toHaveCount(2);
		await noSidewaysScroll(page);
		await accessible(page);
		await page.screenshot({ path: `test-results/path-${theme}-${width}.png`, fullPage: true });
	});
