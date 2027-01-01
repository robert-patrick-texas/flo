/** Data quality: a gap is a gap, "not known" is not a zero, and each block can fail alone. */
import { expect, test } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { coverage } from './admin.ts';
import { accessible, block, changes, live, noSidewaysScroll, open, says } from './open.ts';

type Schema = components['schemas'];

test('silence, a part and not known are three things, and the worst stands first', async ({
	page
}) => {
	await says(page, '/quality/coverage*', coverage());
	await open(page, '/quality');
	const grid = block(page, 'Coverage');
	await expect(grid).toContainText('3 of 40 sites with a gap');
	await expect(grid.locator('.name')).toHaveText([
		/S07/,
		/S14/,
		/S09/,
		...Array<RegExp>(17).fill(/S\d\d/)
	]);
	await expect(grid.getByText('No router counts what leaves S09.')).toBeVisible();
	await expect(grid.getByText('20 more sites, all complete')).toBeVisible();
	// A row with cells that nobody knows has no share.
	await expect(grid.getByText('not known', { exact: true })).toHaveCount(1);

	const strip = grid.getByRole('img', { name: /^S14/ });
	const box = await strip.boundingBox();
	await page.mouse.move((box?.x ?? 0) + ((box?.width ?? 0) * 10.5) / 24, (box?.y ?? 0) + 12);
	await expect(grid).toContainText('S14, Dec 25, 20:00 to 21:00 EST: in 100%, out silent');

	await grid.getByRole('button', { name: 'Table: Coverage' }).click();
	const rows = grid.getByRole('table').getByRole('row');
	await expect(rows.filter({ hasText: 'S14' })).toHaveCount(1);
	await expect(rows.filter({ hasText: 'S14' })).toContainText(/Silent\s*0%/);
	await expect(rows.filter({ hasText: 'S09' })).toContainText(/Not known\s*not known/);
	await expect(rows.filter({ hasText: 'S07' })).toHaveCount(3);
});

test('more sites are a step away, and none is lost', async ({ page }) => {
	await says(page, '/quality/coverage*', coverage());
	await open(page, '/quality');
	const grid = block(page, 'Coverage');
	await expect(grid.locator('.name')).toHaveCount(20);
	await grid.getByRole('button', { name: 'More sites: Coverage' }).click();
	await expect(grid.locator('.name')).toHaveCount(40);
	await expect(grid.getByText(/more sites?,|more sites?$/)).toHaveCount(0);
});

for (const role of ['read-only', 'operator', 'admin'])
	test(`${role} sees the same figures, and only an admin the way to change them`, async ({
		page
	}) => {
		const asked: string[] = [];
		page.on('request', (r) => asked.push(new URL(r.url()).pathname));
		await open(page, '/quality', { scene: `role=${role}` });
		await expect(page.getByRole('heading', { level: 1 })).toHaveText(
			'98.7% of site minutes are covered. 3 routers need attention.'
		);
		await expect(block(page, 'Unknown traffic')).toContainText('192.0.2.0/24');
		await expect(block(page, 'Imports')).toContainText('Infoblox');
		const admin = role === 'admin' ? 1 : 0;
		await expect(page.getByRole('link', { name: 'Give them a role' })).toHaveCount(admin);
		await expect(page.getByRole('link', { name: /^Add a range/ })).toHaveCount(admin);
		expect(asked.filter((p) => p === '/api/v1/collectors')).toHaveLength(admin);
		expect(asked.filter((p) => p.startsWith('/api/v1/conflicts'))).toHaveLength(0);
		await accessible(page);
	});

test('a block that fails stays alone, and can be tried again', async ({ page, context }) => {
	await open(page, '/quality', { scene: 'state=failed,only=getBalance' });
	const balance = block(page, 'In against out');
	await expect(balance.getByRole('alert')).toContainText('The flow database does not answer.');
	await expect(block(page, 'Imports')).toContainText('Infoblox');
	await accessible(page);
	await context.clearCookies();
	await balance.getByRole('button', { name: 'Try again' }).click();
	await expect(balance).toContainText('0.7% of what entered was not seen leaving.');
});

test('the headline can fail while the blocks go on', async ({ page }) => {
	await open(page, '/quality', { scene: 'state=failed,only=getQuality' });
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('Data quality');
	await expect(page.getByRole('alert').first()).toContainText('The flow database does not answer.');
	await expect(block(page, 'Routers that need attention')).toContainText('s01-wan-r01');
	// What is not known has no tile. A 0 would say that all is well.
	await expect(page.locator('dt', { hasText: 'Newest data' })).toHaveCount(0);
	await expect(page.locator('dt', { hasText: 'In no known range' })).toHaveCount(0);
	await expect(page.locator('dt', { hasText: 'Routers sending' })).toHaveCount(1);
});

test('empty says what is good, and a slow page keeps its place', async ({ page }) => {
	await open(page, '/quality', { scene: 'state=empty' });
	await expect(block(page, 'Routers that need attention')).toContainText(
		'Every router sent what flo needs in this period.'
	);
	await expect(block(page, 'Interfaces with no role')).toContainText('Every interface has a role.');
	await accessible(page);
	await open(page, '/quality', { scene: 'state=slow,only=getCoverage' });
	await expect(block(page, 'Coverage')).toHaveAttribute('aria-busy', 'true');
	await expect(block(page, 'Coverage').getByText('Loading')).toBeAttached();
	await accessible(page);
});

test('partial names the router that was silent', async ({ page }) => {
	await open(page, '/quality', { scene: 'state=partial' });
	await expect(page.getByRole('status').filter({ hasText: 's14-wan-r01' })).toContainText(
		/s14-wan-r01 at S14 was silent from/
	);
	await accessible(page);
});

test('refused says who may see it', async ({ page }) => {
	await open(page, '/quality', { scene: 'state=refused,only=listUnknownTraffic' });
	await expect(block(page, 'Unknown traffic')).toContainText(
		'Only people who are signed in can see this.'
	);
});

test('the period of the page goes to each question, and yesterday ends at midnight', async ({
	page
}) => {
	const asked: URL[] = [];
	page.on('request', (r) => asked.push(new URL(r.url())));
	await open(page, '/quality?t=yesterday');
	await expect(block(page, 'Coverage').locator('.name').first()).toBeVisible();
	// The last run of an import and the last look at the sample have no period.
	const blocks = asked.filter(
		(u) => /\/quality(\/|$)/.test(u.pathname) && !/(imports|counted-once)$/.test(u.pathname)
	);
	const api = blocks.filter((u) => u.pathname.startsWith('/api/'));
	expect(api.length).toBe(6);
	for (const u of api) {
		expect(u.searchParams.get('from'), u.pathname).toBe('2026-12-25T05:00:00.000Z');
		expect(u.searchParams.get('to'), u.pathname).toBe('2026-12-26T05:00:00.000Z');
	}
});

test('a new minute reaches every block, not only the headline', async ({ page }) => {
	const say = await live(page);
	let to = '2026-12-26T15:00:00Z';
	await changes<Schema['Quality']>(page, '/quality?*', (q) => (q.info.to = to));
	const asked: string[] = [];
	page.on('request', (r) => asked.push(new URL(r.url()).pathname.replace('/api/v1', '')));
	await open(page, '/quality?t=1h');
	await expect(block(page, 'In against out')).toContainText('812 GB');
	const before = asked.filter((p) => p === '/quality/balance').length;
	to = '2026-12-26T15:10:00Z';
	await say('newest', { newest: '2026-12-26T15:12:30Z' });
	await expect
		.poll(() => asked.filter((p) => p === '/quality/balance').length)
		.toBeGreaterThan(before);
});

test('In against out does not hide that more left than entered', async ({ page }) => {
	await changes<Schema['Balance']>(page, '/quality/balance*', (b) => {
		b.entered = 100e9;
		b.left = 180e9;
		b.gap = -0.8;
	});
	await open(page, '/quality');
	await expect(block(page, 'In against out')).toContainText('More left than entered, by 80%.');
});

test('nothing measured is no zero', async ({ page }) => {
	const none = (info: Schema['Info']): void => {
		info.coverage = { ...info.coverage, status: 'none', share: null, silent: [], notes: [] };
	};
	await changes<Schema['Quality']>(page, '/quality?*', (q) => {
		Object.assign(q, {
			coverage: null,
			unclassified: 0,
			no_organization: 0,
			unknown_enterprise: 0
		});
		none(q.info);
	});
	await changes<Schema['Balance']>(page, '/quality/balance*', (b) => {
		Object.assign(b, { entered: 0, left: 0, gap: 0, routers: [] });
		none(b.info);
	});
	await changes<Schema['LossGrid']>(page, '/quality/loss*', (l) => (l.routers = []));
	await open(page, '/quality');
	for (const name of ['In no known range', 'Without an application', 'Without an organization'])
		await expect(
			page.locator('dl > div', { has: page.locator('dt', { hasText: name }) })
		).toContainText('Not known');
	await expect(block(page, 'In against out')).toContainText('No data');
	await expect(block(page, 'In against out')).not.toContainText('0 bytes');
	await expect(block(page, 'Records lost on the way')).toContainText('No data.');
});

test('a gap beside a silent router says so', async ({ page }) => {
	await open(page, '/quality', { scene: 'state=partial' });
	await expect(block(page, 'In against out')).toContainText('s14-wan-r01 at S14 was silent');
});

test('a list that is cut says so, and the last cell ends with the period', async ({ page }) => {
	await changes<Schema['UnknownTrafficList']>(page, '/quality/unknown*', (l) => (l.total = 3400));
	await changes<Schema['Quality']>(page, '/quality?*', (q) => {
		q.info.from = '2026-12-25T15:00:00Z';
		q.info.to = '2026-12-26T15:02:00Z';
	});
	const grid = coverage();
	for (const s of grid.sites) {
		s.in.push(1);
		s.out.push(s.site.name === 'S14' ? 0 : 1);
	}
	await says(page, '/quality/coverage*', grid);
	await open(page, '/quality');
	await expect(block(page, 'Unknown traffic')).toContainText('largest of 3,400.');
	const strip = block(page, 'Coverage').getByRole('img', { name: /^S14/ });
	const box = await strip.boundingBox();
	await page.mouse.move((box?.x ?? 0) + ((box?.width ?? 0) * 24.5) / 25, (box?.y ?? 0) + 12);
	await expect(block(page, 'Coverage')).not.toContainText('11:00 EST');
	await expect(block(page, 'Coverage')).toContainText('10:00 to 10:02 EST: in 100%, out silent');
});

test('what is no fault stands below, and the number on top leaves it out', async ({ page }) => {
	await changes<Schema['UnknownTrafficList']>(page, '/quality/unknown*', (l) => {
		const [one] = l.items;
		if (!one) throw new Error('the mock has no unknown traffic');
		const fine = {
			...one,
			kind: 'from-firewall',
			no_fault: true,
			prefix: '198.51.100.0/24'
		} as const;
		Object.assign(l, { items: [fine, fine, one], total: 198, no_fault: 196 });
	});
	await open(page, '/quality');
	const box = block(page, 'Unknown traffic');
	await expect(box.locator('header')).toContainText(/Unknown traffic\s*2/);
	const wrong = box.getByRole('table', { name: 'Unknown traffic', exact: true });
	await expect(wrong).toContainText('What is wrong');
	await expect(wrong.locator('tbody tr')).toHaveCount(1);
	await expect(wrong).toContainText('192.0.2.0/24');
	await expect(box.getByRole('heading', { name: 'No fault: 196' })).toBeVisible();
	await expect(box).toContainText('The 2 largest of 196.');
	const fine = box.getByRole('table', { name: 'Unknown traffic that is no fault' });
	await expect(fine.getByRole('row').first()).toHaveText(/Addresses\s*Why\s*Entered at/);
	await accessible(page);
});

test('a silence that ended says when it was, and not since when', async ({ page }) => {
	await changes<Schema['RouterFaultList']>(page, '/quality/routers*', (list) => {
		const [one] = list.items;
		if (one) list.items = [{ ...one, until: '2026-12-26T15:19:00Z' }, one];
	});
	await open(page, '/quality');
	const rows = block(page, 'Routers that need attention').locator('tbody tr');
	await expect(rows.nth(0)).toContainText(/Was silent.*Dec 26, 09:47 to 10:19 EST/);
	await expect(rows.nth(1)).toContainText(/Silent.*Since Sat, Dec 26, 09:47 EST/);
	await expect(rows.nth(1)).not.toContainText('Was silent');
});

test('two faults that are the same in every field are two rows', async ({ page }) => {
	const twice = <T>(list: { items: T[]; total: number }): void => {
		list.items = [...list.items, ...list.items];
		list.total = list.items.length;
	};
	await changes<Schema['RouterFaultList']>(page, '/quality/routers*', twice);
	await changes<Schema['UnknownTrafficList']>(page, '/quality/unknown*', twice);
	await open(page, '/quality');
	await expect(block(page, 'Routers that need attention').locator('tbody tr')).toHaveCount(2);
	await expect(block(page, 'Unknown traffic').locator('tbody tr')).toHaveCount(2);
});

test('a finger reads a cell, and it stays', async ({ browser }) => {
	const context = await browser.newContext({ hasTouch: true, isMobile: true });
	const page = await context.newPage();
	await says(page, '/quality/coverage*', coverage());
	await open(page, '/quality', { width: 390 });
	await block(page, 'Coverage').getByRole('img', { name: /^S14/ }).tap();
	await expect(block(page, 'Coverage')).toContainText(/S14, Dec \d+, \d\d:00 to /);
	await context.close();
});

for (const theme of ['light', 'dark', 'federal'])
	for (const width of [390, 768, 1440])
		test(`Data quality in ${theme} at ${width}`, async ({ page }) => {
			await says(page, '/quality/coverage*', coverage());
			await open(page, '/quality', { theme, width });
			await expect(block(page, 'Coverage').locator('.name').first()).toBeVisible();
			await expect(block(page, 'Records lost on the way').getByRole('table')).toBeVisible();
			await expect(block(page, 'Unknown traffic').getByRole('table')).toBeVisible();
			await noSidewaysScroll(page);
			await accessible(page);
		});
