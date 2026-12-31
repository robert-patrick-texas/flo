/** Each list that the API sorts takes the order of each of its columns. */
import { expect, test } from '@playwright/test';
import { block, changes, open, quiet } from './open.ts';

/** Its page, its route, its title, and the order that it begins with. */
const LISTS = [
	['/admin/routers', '/routers', 'Routers', 'name'],
	['/admin/interfaces', '/interfaces', 'Interfaces', '-bytes_day'],
	['/admin/circuits', '/circuits', 'Circuits', 'name'],
	['/admin/places', '/sites', 'Sites', 'code'],
	['/admin/places?show=regions', '/regions', 'Regions', 'name'],
	['/admin/places?show=locations', '/locations', 'Locations', 'name'],
	['/admin/addresses', '/ranges', 'Ranges in force', null],
	['/admin/addresses?show=entries', '/range-entries', 'Entries', null],
	['/admin/conflicts', '/conflicts', 'To look at', null],
	['/admin/users', '/accounts', 'Users', 'name'],
	['/admin/snmp', '/snmp-credentials', 'Credentials', 'name'],
	['/admin/dashboards', '/dashboards', 'Dashboards', 'name'],
	['/enterprise-servers?group=none', '/enterprise-servers', 'Servers', 'name'],
	['/host-names', '/host-names', 'Host names', 'address'],
	['/insight/security?view=ranges', '/watch-ranges', 'Watched and threat ranges', null]
] as const;

for (const [path, route, title, first] of LISTS)
	test(`${title}: the API takes the order of each column`, async ({ page }) => {
		await changes<{ total: number; next?: string }>(page, `${route}?limit=500*`, (list) => {
			list.next = 'more';
			list.total = 900;
		});
		const asked: (string | null)[] = [];
		page.on('response', (r) => {
			const url = new URL(r.url());
			if (url.pathname !== `/api/v1${route}` || url.searchParams.get('limit') !== '500') return;
			// The mock API refuses an order that the contract does not have.
			expect(r.status()).toBe(200);
			asked.push(url.searchParams.get('order'));
		});
		await open(page, path);
		const heads = block(page, title).locator('th button');
		await expect(page.getByText(/^Showing \d+ of 900/)).toBeVisible();
		await quiet(page);
		expect(asked).toEqual([first]);
		const count = await heads.count();
		expect(count).toBeGreaterThan(2);
		for (let i = 0; i < count; i++)
			for (let n = 0; n < 2; n++) {
				const before = asked.length;
				await heads.nth(i).click();
				// Both ways of a column were asked for once, or an earlier answer is still good.
				await quiet(page);
				expect(asked.length - before).toBeLessThanOrEqual(1);
			}
		expect(new Set(asked.filter(Boolean)).size).toBe(count * 2);
	});
