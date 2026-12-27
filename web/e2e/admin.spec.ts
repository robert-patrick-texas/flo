/** What an admin does: each change is checked first, says what it would do, and only then is saved. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { changes, says, sent } from './admin.ts';
import { accessible, open } from './open.ts';

type Schema = components['schemas'];
const EFFECT: Schema['Effect'] = {
	summary: 'S99 would be a new site.',
	bytes_day: 0,
	share_day: 0,
	warnings: [],
	used_by: []
};
const PROBLEM = {
	code: 'invalid',
	status: 422,
	title: 'This is not right.',
	next: 'Look at the fields.'
};
const dialog = (page: Page) => page.getByRole('dialog');

test('a change is checked first, and a new letter asks again', async ({ page }) => {
	const all = sent(page, 'POST', '/sites');
	await says(page, '/sites?dry_run=true', EFFECT, 202);
	await open(page, '/admin/places');
	await page.getByRole('button', { name: 'Add a site' }).click();
	const form = dialog(page);
	await form.getByLabel('Code').fill('S99');
	await form.getByLabel('Name').fill('Example');
	await expect(form.getByRole('button', { name: 'Save' })).toHaveCount(0);
	await form.getByRole('button', { name: 'Check' }).click();
	await expect(form.getByRole('status')).toContainText('S99 would be a new site.');
	await expect(form.getByRole('button', { name: 'Save' })).toBeVisible();
	await accessible(page);
	await form.getByLabel('Name').fill('Example 2');
	await expect(form.getByRole('button', { name: 'Save' })).toHaveCount(0);
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);
	await expect(page.getByText('S99 is saved.')).toBeVisible();
	expect(all.map((r) => r.dry)).toEqual([true, true, false]);
	expect(all[2]?.body).toEqual({
		code: 'S99',
		name: 'Example 2',
		kind: 'field',
		region_id: null,
		latitude: null,
		longitude: null,
		enabled: true
	});
});

test('the second click of a double click never saves', async ({ page }) => {
	const all = sent(page, 'POST', '/sites');
	await open(page, '/admin/places');
	await page.getByRole('button', { name: 'Add a site' }).click();
	const form = dialog(page);
	await form.getByLabel('Code').fill('S99');
	await form.getByLabel('Name').fill('Example');
	await form.getByRole('button', { name: 'Check' }).click();
	const save = form.getByRole('button', { name: 'Save' });
	await save.hover();
	await page.mouse.down({ clickCount: 2 });
	await page.mouse.up({ clickCount: 2 });
	await expect(save).toBeEnabled();
	expect(all.map((r) => r.dry)).toEqual([true]);
	await save.click();
	await expect(form).toHaveCount(0);
	expect(all.map((r) => r.dry)).toEqual([true, false]);
});

test('an answer about an older form is not shown', async ({ page }) => {
	let go = (): void => undefined;
	const held = new Promise<void>((done) => (go = done));
	await page.route('**/api/v1/sites?dry_run=true', async (route) => {
		await held;
		await route.fulfill({ status: 202, json: EFFECT });
	});
	await open(page, '/admin/places');
	await page.getByRole('button', { name: 'Add a site' }).click();
	const form = dialog(page);
	await form.getByLabel('Code').fill('S99');
	await form.getByLabel('Name').fill('Example');
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByLabel('Name').fill('Something else');
	const answered = page.waitForResponse('**/api/v1/sites?dry_run=true');
	go();
	await answered;
	await expect(form.getByRole('button', { name: 'Check' })).toBeEnabled();
	await expect(form.getByText('S99 would be a new site.')).toHaveCount(0);
});

test('what touches much needs a second yes', async ({ page }) => {
	await says(
		page,
		'/routers/301?*dry_run=true*',
		{
			...EFFECT,
			bytes_day: null,
			share_day: null,
			needs_approval: 'It would empty the site S01.'
		},
		202
	);
	await open(page, '/admin/routers/301');
	await page.getByRole('button', { name: 'Change', exact: true }).first().click();
	const form = dialog(page);
	await form.getByLabel('In use').uncheck();
	await form.getByRole('button', { name: 'Check' }).click();
	await expect(form.getByRole('status')).toContainText('How much traffic it touches is not known');
	const save = form.getByRole('button', { name: 'Save' });
	await expect(save).toBeDisabled();
	await form.getByLabel('I looked at this. Go on.').check();
	await expect(save).toBeEnabled();
	await form.getByLabel('In use').check();
	await expect(save).toHaveCount(0);
});

test('a mistake stands beside its field, and one without a field above the buttons', async ({
	page
}) => {
	await open(page, '/admin/places');
	await page.getByRole('button', { name: 'Add a site' }).click();
	const form = dialog(page);
	await form.getByLabel('Code').fill('S01');
	await form.getByLabel('Name').fill('Example');
	await says(
		page,
		'/sites?*',
		{
			...PROBLEM,
			fields: [{ field: 'code', message: 'S01 is used by another site.' }]
		},
		422
	);
	await form.getByRole('button', { name: 'Check' }).click();
	await expect(form.getByLabel('Code')).toHaveAttribute('aria-invalid', 'true');
	await expect(form.getByLabel('Code')).toHaveAccessibleDescription(
		/S01 is used by another site\./
	);
	await page.unroute('**/api/v1/sites?*');
	await says(
		page,
		'/sites?*',
		{ ...PROBLEM, code: 'wrong_revision', title: 'Someone was faster.', next: 'Open it again.' },
		409
	);
	await form.getByRole('button', { name: 'Check' }).click();
	await expect(form.getByRole('alert')).toContainText('Someone was faster. Open it again.');
	await form.getByLabel('Latitude').fill('95');
	await expect(form.getByText('Give a number from -90 to 90.')).toBeVisible();
	await expect(form.getByRole('button', { name: 'Check' })).toBeDisabled();
});

test('what is in use cannot go, and the page says what uses it', async ({ page }) => {
	await page.route('**/api/v1/sites/*', (route) =>
		route.request().method() === 'DELETE'
			? route.fulfill({
					status: 409,
					contentType: 'application/problem+json',
					json: {
						...PROBLEM,
						code: 'in_use',
						status: 409,
						title: 'Two things use S01.',
						next: 'Move them first.',
						used_by: [
							{ kind: 'router', id: '301', name: 's01-wan-r01' },
							{ kind: 'location', id: '7', name: 'Room 2' }
						]
					}
				})
			: route.continue()
	);
	await open(page, '/admin/places');
	await page.getByRole('button', { name: 'Delete S01', exact: true }).click();
	const form = dialog(page);
	await form.getByRole('button', { name: 'Delete', exact: true }).click();
	await expect(form.getByRole('alert')).toContainText('Two things use S01. Move them first.');
	await expect(form.getByRole('link', { name: 's01-wan-r01' })).toHaveAttribute(
		'href',
		'/routers/301'
	);
	await expect(form).toContainText('Room 2');
	await accessible(page);
	// Escape goes back to the button that opened it.
	await page.keyboard.press('Escape');
	await expect(form).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Delete S01', exact: true })).toBeFocused();
});

test('interfaces get the role that their description suggests, and older flows too', async ({
	page
}) => {
	const bodies = sent(page, 'POST', '/interfaces/roles');
	await changes<Schema['InterfaceList']>(page, '/interfaces?*', (list) => {
		list.items = list.items.slice(0, 6);
		list.total = 6;
		for (const [i, r] of list.items.entries()) {
			r.role = 'not-set';
			r.suggested_role = i % 2 === 0 ? 'wan' : 'hosts';
			r.suggested_why = 'Its description says so.';
		}
	});
	await open(page, '/admin/interfaces?role=not-set');
	await page.getByRole('button', { name: 'WAN, 3' }).click();
	await expect(page.getByText('3 chosen')).toBeVisible();
	await page.getByRole('button', { name: 'Give a role' }).click();
	const form = dialog(page);
	await expect(form.getByLabel('On the far side is')).toHaveValue('wan');
	await form.getByLabel('Count stored flows again too').check();
	await form.getByLabel('From').fill('2026-12-24T00:00');
	await accessible(page);
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('3 interfaces changed.')).toBeVisible();
	expect(bodies.map((b) => b.dry)).toEqual([true, false]);
	expect(bodies[1]?.body).toMatchObject({ role: 'wan', rebuild_from: '2026-12-24T05:00:00.000Z' });
	expect((bodies[1]?.body as Schema['RoleChange']).interfaces).toHaveLength(3);
	await expect(page.getByText('Choose interfaces first.')).toBeVisible();
});

test('a list in pages is not sorted by what is here, and brings the rest', async ({ page }) => {
	await page.route('**/api/v1/circuits?*', async (route) => {
		const url = new URL(route.request().url());
		const second = url.searchParams.get('cursor') === 'more';
		url.searchParams.delete('cursor');
		const response = await route.fetch({ url: url.href });
		const { items } = (await response.json()) as Schema['CircuitList'];
		await route.fulfill({
			response,
			json: second
				? { items: items.slice(2, 4), total: 4 }
				: { items: items.slice(0, 2), total: 4, next: 'more' }
		});
	});
	await open(page, '/admin/circuits');
	const table = page.getByRole('region', { name: 'Circuits' }).getByRole('table');
	await expect(page.getByText('Showing 2 of 4')).toBeVisible();
	await expect(table.locator('th button')).toHaveCount(0);
	await page.getByRole('button', { name: 'Show more' }).click();
	await expect(table.locator('tbody tr')).toHaveCount(4);
	await expect(page.getByText('Showing 2 of 4')).toHaveCount(0);
	await expect(table.locator('th button')).not.toHaveCount(0);
});

test('a gap in a graph of the collector stays open, and the keys read it', async ({ page }) => {
	await changes<Schema['CollectorSeries']>(page, '/collectors/*/series*', (s) => {
		for (const key of ['records', 'peak', 'cpu', 'memory', 'disk', 'spool'] as const)
			s[key] = [10, 20, null, null, 90, 40];
	});
	await open(page, '/admin');
	const cpu = page.getByRole('slider', { name: 'Processor' });
	await expect(cpu.locator('path.line')).toHaveCount(2);
	await cpu.focus();
	await page.keyboard.press('Home');
	await expect(cpu).toHaveAttribute('aria-valuetext', /: 10%$/);
	await page.keyboard.press('ArrowRight');
	await page.keyboard.press('ArrowRight');
	await expect(cpu).toHaveAttribute('aria-valuetext', /: no data$/);
	await page.keyboard.press('End');
	await expect(cpu).toHaveAttribute('aria-valuetext', /: 40%$/);
});

test('silent routers stand on top, and nobody says what they lost', async ({ page }) => {
	await changes<Schema['RouterList']>(page, '/routers?*', (list) => {
		const last = list.items.at(-1);
		if (last)
			Object.assign(last.health, {
				state: 'silent',
				faults: ['Nothing came for 12 minutes.'],
				lost: 0
			});
	});
	await open(page, '/admin');
	const first = page
		.getByRole('region', { name: 'Routers, in records a second' })
		.getByRole('row')
		.nth(1);
	await expect(first).toContainText('Silent');
	await expect(first).toContainText('Nothing came for 12 minutes.');
	await expect(first).toContainText('not known');
});

test('only what is said in flo can be changed here', async ({ page }) => {
	await changes<Schema['RangeEntryList']>(page, '/range-entries?*', (list) => {
		const [one] = list.items;
		if (!one) return;
		list.items = [
			{
				...one,
				id: 1,
				prefix: '192.0.2.0/25',
				source: { kind: 'source', id: '100', name: 'CSV', detail: 'csv' }
			},
			{
				...one,
				id: 2,
				prefix: '192.0.2.128/25',
				source: { kind: 'source', id: '101', name: 'Infoblox', detail: 'infoblox' }
			}
		];
	});
	await open(page, '/admin/addresses?show=entries&add=192.0.2.0%2F24');
	// The link of Data quality opens the form with the range that nobody knows.
	await expect(dialog(page).getByLabel('Range', { exact: true })).toHaveValue('192.0.2.0/24');
	await dialog(page).getByRole('button', { name: 'Cancel' }).click();
	await expect(page).not.toHaveURL(/add=/);
	await expect(page.getByRole('button', { name: 'Change 192.0.2.0/25' })).toBeVisible();
	await expect(page.getByRole('row', { name: /192\.0\.2\.128/ })).toContainText(
		'Change it at its source'
	);
});
