/** Host names: what each role sees and may do, and a given name over a looked-up one. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, changes, noSidewaysScroll, open, panel, problem } from './open.ts';

type Schema = components['schemas'];
const dialog = (page: Page) => page.getByRole('dialog');
const rows = (page: Page) => page.getByRole('region', { name: 'Host names' }).getByRole('row');
/** The mock has one given name. These stand in its place. */
const names = (page: Page, all: Partial<Schema['HostName']>[]) =>
	changes<Schema['HostNameList']>(page, '/host-names?limit=*', (list) => {
		const [one] = list.items;
		if (one)
			list.items = all.map((n, i) => ({
				...one,
				id: i + 1,
				...(n.source === 'dns' ? { given: false, revision: null } : {}),
				...n
			}));
		list.total = all.length;
	});
const three: Partial<Schema['HostName']>[] = [
	{ address: '192.0.2.73', name: 's01-ph-073.example.com', revision: 3 },
	{ address: '192.0.2.200', name: 'printer.example.com', source: 'csv' },
	{ address: '2001:db8::5', name: 's02-ws-005.example.com', source: 'dns' }
];

for (const { theme, width } of [
	{ theme: 'light', width: 390 },
	{ theme: 'light', width: 768 },
	{ theme: 'dark', width: 1440 },
	{ theme: 'darkcb', width: 1440 },
	{ theme: 'federal', width: 390 }
])
	test(`the page in ${theme} at ${width}`, async ({ page }) => {
		await names(page, three);
		await open(page, '/host-names', { theme, width });
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('Host names');
		await expect(page).toHaveTitle('Host names · flo');
		for (const [i, from] of ['flo, Example Admin', 'CSV', 'Name server'].entries())
			await expect(rows(page).nth(i + 1)).toContainText(from);
		await noSidewaysScroll(page);
		await accessible(page);
	});

for (const [role, may, admin] of [
	['read-only', false, false],
	['operator', true, false],
	['admin', true, true]
] as const)
	test(`${role} sees every name, and only the buttons of the role`, async ({ page }) => {
		const asked: string[] = [];
		page.on('request', (r) => asked.push(new URL(r.url()).pathname));
		await names(page, three);
		await open(page, '/host-names', { scene: `role=${role}` });
		await expect(rows(page)).toHaveCount(4);
		const main = page.locator('main');
		for (const [name, count] of [
			['Add a name', may ? 1 : 0],
			[/^Change 192/, may ? 2 : 0],
			['Give a name to 2001:db8::5', may ? 1 : 0],
			[/^Delete/, admin ? 2 : 0],
			['Clear looked-up names', admin ? 1 : 0]
		] as const)
			await expect(main.getByRole('button', { name })).toHaveCount(count);
		await expect(main.getByRole('link')).toHaveText(admin ? ['Import a file'] : []);
		await expect(main.getByRole('columnheader', { name: 'Do' })).toHaveCount(may ? 1 : 0);
		const menu = page.getByRole('navigation', { name: 'Pages' });
		await menu.getByRole('button', { name: 'Definitions' }).click();
		await expect(menu.getByRole('link', { name: 'Host names' })).toHaveAttribute(
			'aria-current',
			'page'
		);
		// Only an admin may read the options, and only an empty list needs one of them.
		expect(asked.filter((p) => /\/api\/v1\/(options|imports|jobs)/.test(p))).toEqual([]);
	});

const NO_LOOKUPS =
	'flo asks no name server. To change that, turn on worker.reverse_dns with "flo config edit" on the server.';
const AN_ADMIN = 'An admin decides whether flo asks your name servers.';
for (const [role, says] of [
	['read-only', `Operators and admins can add one. ${AN_ADMIN}`],
	['operator', `Add one. ${AN_ADMIN}`],
	['admin', `Add one, or import a file. ${NO_LOOKUPS}`]
] as const)
	test(`without a name ${role} learns why, and what to do`, async ({ page }) => {
		await changes<Schema['OptionList']>(page, '/options', (list) => {
			const [one] = list.items;
			if (one) list.items = [{ ...one, key: 'worker.reverse_dns', value: 'false' }];
		});
		await open(page, '/host-names', { scene: `role=${role},state=empty,only=listHostNames` });
		await expect(page.getByText(`No host has a name yet. ${says}`, { exact: true })).toBeVisible();
		await page.getByLabel('Show', { exact: true }).selectOption('Given');
		await expect(page.getByText(/^No given name yet\./)).toBeVisible();
		await page.getByRole('searchbox').fill('printer');
		await expect(page.getByText('No name fits "printer".')).toBeVisible();
		await accessible(page);
	});

test('an empty list of given names asks for no option', async ({ page }) => {
	const asked: string[] = [];
	page.on('request', (r) => asked.push(new URL(r.url()).pathname));
	await open(page, '/host-names?show=given', { scene: 'state=empty,only=listHostNames' });
	await expect(
		page.getByText('No given name yet. Add one, or import a file.', { exact: true })
	).toBeVisible();
	expect(asked).not.toContain('/api/v1/options');
	// The other lists say whether flo asks name servers.
	await page.getByLabel('Show', { exact: true }).selectOption('Looked up');
	await expect.poll(() => asked).toContain('/api/v1/options');
});

test('the filter and the search go to the API, and a link keeps the filter', async ({ page }) => {
	const asked: (string | null)[][] = [];
	page.on('request', (r) => {
		const { pathname, searchParams: q } = new URL(r.url());
		if (pathname === '/api/v1/host-names') asked.push([q.get('given'), q.get('find') || null]);
	});
	await open(page, '/host-names?show=looked-up');
	await expect.poll(() => asked).toEqual([['false', null]]);
	const show = page.getByLabel('Show', { exact: true });
	await show.selectOption('Given');
	await expect.poll(() => asked.at(-1)).toEqual(['true', null]);
	await expect(page).toHaveURL(/show=given$/);
	await page.getByRole('searchbox').fill('192.0.2.0/24');
	await expect.poll(() => asked.at(-1)).toEqual(['true', '192.0.2.0/24']);
	await show.selectOption('All');
	await expect.poll(() => asked.at(-1)).toEqual([null, '192.0.2.0/24']);
	// What somebody looks for is no part of the address of the page.
	await expect(page).toHaveURL(/\/host-names$/);
	// An old link, or one that somebody typed.
	await open(page, '/host-names?show=what');
	await expect.poll(() => asked.at(-1)).toEqual([null, null]);
	await expect(rows(page)).toHaveCount(2);
});

test('the page says when it failed, and tries again', async ({ page, context }) => {
	await open(page, '/host-names', { scene: 'state=failed,only=listHostNames' });
	await expect(page.getByRole('alert').first()).toContainText('The flow database does not answer.');
	await context.clearCookies();
	await page.getByRole('button', { name: 'Try again' }).first().click();
	await expect(rows(page).nth(1)).toContainText('s01-ph-073.example.com');
});

test('an address opens the page of its host, and stands in no address of a page', async ({
	page
}) => {
	await names(page, three);
	await open(page, '/host-names');
	await page.getByRole('button', { name: '2001:db8::5', exact: true }).click();
	await expect(page).toHaveURL(/\/hosts\?/);
	await expect(page.locator('main')).toContainText('2001:db8::5');
	expect(decodeURIComponent(page.url())).not.toContain('2001:db8::5');
});

test('a looked-up name gets a given one, and a given one changes', async ({ page }) => {
	const made = sent(page, 'POST', '/host-names');
	const changed = sent(page, 'PUT', '/host-names/1');
	await names(page, three);
	await open(page, '/host-names');
	await page.getByRole('button', { name: 'Give a name to 2001:db8::5' }).click();
	const form = dialog(page);
	await expect(form.getByRole('heading')).toHaveText('Give 2001:db8::5 a name');
	await expect(form.getByLabel('Address')).toHaveValue('2001:db8::5');
	// The title and the help are about this address and no other.
	await expect(form.getByLabel('Address')).not.toBeEditable();
	const name = form.getByLabel('Name', { exact: true });
	await expect(name).toHaveValue('');
	await expect(name).toHaveAccessibleDescription(
		'A name server says s02-ws-005.example.com. Your name wins.'
	);
	await accessible(page);
	await name.fill(' lab.example.com ');
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('The name of 2001:db8::5 is saved.')).toBeVisible();
	const body = { address: '2001:db8::5', name: 'lab.example.com' };
	expect(made).toEqual([
		{ body, dry: true },
		{ body, dry: false }
	]);

	const put = page.waitForRequest((r) => r.method() === 'PUT');
	await page.getByRole('button', { name: 'Change 192.0.2.73' }).click();
	await expect(name).toHaveValue('s01-ph-073.example.com');
	await expect(form.getByLabel('Address')).toBeEditable();
	await name.fill('phone.example.com');
	await form.getByRole('button', { name: 'Check' }).click();
	expect(new URL((await put).url()).searchParams.get('revision')).toBe('3');
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);
	expect(changed.at(-1)).toEqual({
		body: { address: '192.0.2.73', name: 'phone.example.com' },
		dry: false
	});
});

test('a mistake stands beside its field', async ({ page }) => {
	await page.route('**/api/v1/host-names?dry_run=true', (route) =>
		problem(route, 400, { fields: [{ field: 'name', message: 'has a space in it' }] })
	);
	await open(page, '/host-names');
	await page.getByRole('button', { name: 'Add a name' }).click();
	await dialog(page).getByLabel('Address').fill('192.0.2.9');
	const name = dialog(page).getByLabel('Name', { exact: true });
	await name.fill('two words');
	await dialog(page).getByRole('button', { name: 'Check' }).click();
	await expect(name).toHaveAccessibleDescription(/has a space in it/);
});

test('Delete says which name shows then', async ({ page }) => {
	const gone = page.waitForRequest((r) => r.method() === 'DELETE');
	await names(page, three);
	await open(page, '/host-names');
	await page.getByRole('button', { name: 'Delete 192.0.2.73' }).click();
	await expect(dialog(page)).toContainText(
		'If a name server said a name for 192.0.2.73, that one shows again.'
	);
	await dialog(page).getByRole('button', { name: 'Delete' }).click();
	expect((await gone).url()).toMatch(/\/host-names\/1\?revision=3$/);
	await expect(page.getByText('s01-ph-073.example.com is deleted.')).toBeVisible();
});

test('a long name and a long address fit on a phone', async ({ page }) => {
	const name = `${'a-very-long-name-of-one-host-'.repeat(2)}.${'site.'.repeat(12)}example.com`;
	await names(page, [
		{ address: '2001:db8:1234:5678:9abc:def0:1234:5678', name },
		{ address: '198.18.200.200', name: 's02-ws-005.example.com', source: 'dns' }
	]);
	for (const width of [360, 390]) {
		await open(page, '/host-names', { width });
		const list = page.getByRole('region', { name: 'Host names' }).last();
		await expect(rows(page)).toHaveCount(3);
		expect(await list.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
		await noSidewaysScroll(page);
		for (const button of [/^Delete/, /^Give a name/]) {
			await page.getByRole('button', { name: button }).scrollIntoViewIfNeeded();
			await expect(page.getByRole('button', { name: button })).toBeInViewport({ ratio: 1 });
		}
	}
});

test('the page Imports begins with the file of host names', async ({ page }) => {
	await open(page, '/host-names');
	await page.getByRole('link', { name: 'Import a file' }).click();
	await expect(page.getByLabel('What is in the file')).toHaveValue('hosts');
	await expect(page.getByText('Columns: address, name')).toBeVisible();
});

for (const [given, says] of [
	[true, 's01-ph-073.example.com, given'],
	[false, 's01-ph-073.example.com, looked up']
] as const)
	test(`Labels says of a host name: ${says}`, async ({ page }) => {
		await changes<Schema['AddressExplained']>(page, '/explain/address/*', (a) => {
			Object.assign(a, { name: 's01-ph-073.example.com', name_given: given });
		});
		await open(page, '/labels');
		await page.getByRole('searchbox').fill('192.0.2.73');
		await expect(panel(page, '192.0.2.73')).toContainText(says);
	});
