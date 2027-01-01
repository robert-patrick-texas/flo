/** The groups of the list of servers: their order, what is open, and lists of any length. And the way to that list from the page of one server. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, changes, open, panel } from './open.ts';
import { group, LIST, rows } from './servers.ts';

type Schema = components['schemas'];
type Server = Schema['EnterpriseServer'];

/** A list of so many servers, all like the first one, at one of 40 sites each. The mock API has three. */
async function many(page: Page, n: number): Promise<string[]> {
	const asked: string[] = [];
	const site = (i: number): Schema['Ref'] => ({
		kind: 'site',
		id: String(101 + (i % 40)),
		name: `S${String((i % 40) + 1).padStart(2, '0')}`
	});
	let like: Server | undefined;
	await changes<Schema['EnterpriseServerList']>(page, LIST, (list, request) => {
		const query = new URL(request.url()).searchParams;
		const one = (like ??= list.items[0]); // the mock API has none at most of these sites
		if (!one || query.get('limit') === '1') return;
		asked.push(query.toString());
		const all = Array.from({ length: n }, (_, i): Server => {
			const [entry] = one.entries;
			return {
				...one,
				id: 1000 + i,
				name: `Server ${i + 1}`,
				entries: entry ? [{ ...entry, site: site(i) }] : []
			};
		}).filter(
			(s) =>
				(!query.has('site') || s.entries[0]?.site.id === query.get('site')) &&
				(!query.has('find') || s.name === query.get('find'))
		);
		const from = Number(query.get('cursor') ?? 0);
		const size = Number(query.get('limit'));
		list.items = all.slice(from, from + size);
		list.total = all.length;
		delete list.next;
		if (from + size < all.length) list.next = String(from + size);
	});
	await changes<Schema['ServerSiteList']>(page, '/enterprise-servers/sites*', (list) => {
		list.items = Array.from({ length: 40 }, (_, i) => ({
			site: site(i),
			servers: Math.ceil((n - i) / 40),
			bytes_day: 1e9
		}));
		list.total = 40;
	});
	return asked;
}
test('one order holds for all groups', async ({ page }) => {
	await changes<Schema['EnterpriseServerList']>(page, LIST, (list) => {
		const [like] = list.items;
		const [entry] = like?.entries ?? [];
		if (!like || !entry) return;
		list.items = [
			['A1', '1', 1e9],
			['A2', '1', 9e9],
			['B1', '2', 1e9],
			['B2', '2', 9e9]
		].map(([name, dc, bytes_day], i) => ({
			...like,
			id: 201 + i,
			name: String(name),
			bytes_day: Number(bytes_day),
			entries: [{ ...entry, site: { kind: 'site', id: `20${dc}`, name: `DC${dc}` } }]
		}));
		list.total = 4;
	});
	const names = rows(page).locator('td:first-child a');
	await open(page, '/enterprise-servers');
	await expect(names).toHaveText(['A1', 'A2', 'B1', 'B2']);
	for (const column of ['Past day', 'Name']) {
		const head = page.getByRole('button', { name: column, exact: true });
		await head.click();
		if (column === 'Name') await head.click();
		await expect(names, column).toHaveText(['A2', 'A1', 'B2', 'B1']); // the largest traffic first, as in every list
	}
	await page.getByRole('button', { name: 'Name', exact: true }).click();
	await expect(names).toHaveText(['A1', 'A2', 'B1', 'B2']);
});

test('500 servers are all open', async ({ page }) => {
	const asked = await many(page, 500);
	await open(page, '/enterprise-servers');
	await expect(page.getByText('500 at 40 sites')).toBeVisible();
	await expect(rows(page)).toHaveCount(500);
	expect(asked).toHaveLength(1);
});

test('of 5,000 servers each site asks for its own when somebody opens it', async ({ page }) => {
	const asked = await many(page, 5000);
	await open(page, '/enterprise-servers');
	await expect(page.getByText('5,000 at 40 sites')).toBeVisible();
	await expect(group(page, 'S01')).toHaveAttribute('aria-expanded', 'false');
	await expect(group(page, 'S40')).toContainText('125 servers, 1.00 GB in the past day');
	await expect(rows(page)).toHaveCount(0);
	await group(page, 'S07').click();
	await expect(rows(page)).toHaveCount(125);
	expect(asked.at(-1)).toContain('site=107');
	await accessible(page);
	// By organization they come in that order, a page at a time.
	await page.getByLabel('Group by').selectOption('Organization');
	await expect(page.getByText('Showing 500 of 5,000')).toBeVisible();
	expect(asked.at(-1)).toContain('order=organization');
	await page.getByRole('button', { name: 'Show more' }).click();
	await expect(page.getByText('Showing 1,000 of 5,000')).toBeVisible();
});

test('a search shows what it found, also at a site that somebody opened or closed', async ({
	page
}) => {
	await many(page, 5000);
	await open(page, '/enterprise-servers');
	const find = page.getByLabel(/^Find/);
	const only = async (name: string): Promise<void> => {
		await find.fill(name);
		await expect(page.getByText('1 at 1 site')).toBeVisible();
		await expect(rows(page)).toContainText([name]);
		await expect(group(page, 'S07')).toHaveAttribute('aria-expanded', 'true');
	};
	await group(page, 'S07').click();
	await expect(rows(page)).toHaveCount(125);
	await only('Server 7');
	// A group that somebody closes in one list is open in the next one.
	await group(page, 'S07').click();
	await expect(rows(page)).toHaveCount(0);
	await only('Server 47');
	// The whole list is as it was left.
	await find.fill('');
	await expect(page.getByText('5,000 at 40 sites')).toBeVisible();
	await expect(rows(page)).toHaveCount(125);
	await expect(group(page, 'S08')).toHaveAttribute('aria-expanded', 'false');
});

test('the page Server without a server leads to those that have a name', async ({ page }) => {
	await open(page, '/servers', { scene: 'role=read-only' });
	await expect(page.getByText('Type an address in the search box')).toBeVisible();
	await accessible(page);
	await page.getByRole('link', { name: 'Definitions, Servers' }).click();
	await expect(page).toHaveURL(/\/enterprise-servers$/);
	await expect(panel(page, 'Servers')).toBeVisible();
});
