/** More of the definitions: order, versions, disable and delete, looking up, groups and rules. */
import { expect, test, type Page } from '@playwright/test';
import { accessible, open } from './open.ts';

const form = (page: Page) => page.getByRole('complementary');
const button = (page: Page, name: string) => form(page).getByRole('button', { name, exact: true });
type Json = Record<string, unknown>;
const list = (page: Page, path: string, items: (all: Json[]) => Json[]) =>
	page.route(new RegExp(`/api/v1/${path}\\?`), async (route) => {
		if (route.request().method() !== 'GET') return route.fallback();
		const response = await route.fetch();
		const json = (await response.json()) as { items: Json[] };
		const changed = items(json.items);
		await route.fulfill({ response, json: { ...json, items: changed, total: changed.length } });
	});

test('the order changes by keyboard, and all of it is sent', async ({ page }) => {
	const orders: number[][] = [];
	page.on('request', (r) => {
		if (r.url().includes('/category-order'))
			orders.push((r.postDataJSON() as { ids: number[] }).ids);
	});
	await open(page, '/applications');
	const down = page.getByRole('button', { name: 'Move Voice and video down' });
	await down.focus();
	await page.keyboard.press('Enter');
	await expect(page.getByText('Voice and video is number 2 of 8 now.')).toBeAttached();
	await expect(down).toBeFocused();
	await page.keyboard.press('Enter');
	const box = page.getByRole('region', { name: 'New order' });
	await accessible(page);
	// Another page would lose it.
	await page.getByRole('link', { name: 'Data quality' }).click();
	await page.getByRole('button', { name: 'Go back to the form' }).click();
	await expect(page).toHaveURL(/\/applications$/);
	await box.getByRole('button', { name: 'Check' }).click();
	await expect(box).toContainText('What it does');
	await box.getByRole('button', { name: 'Save the order' }).click();
	await expect(page.getByText('The new order is saved.')).toBeVisible();
	await expect(box).toHaveCount(0);
	const wanted = [102, 103, 101, 104, 105, 106, 107, 108];
	expect(orders).toEqual([wanted, wanted]);
	// Back where it was is no change.
	await down.click();
	await page.getByRole('button', { name: 'Move Voice and video up' }).click();
	await expect(box).toHaveCount(0);
	// A list that shows only some of them cannot be put in order.
	await page.getByRole('searchbox').first().fill('voice');
	await expect(down).toHaveCount(0);
	await page.getByRole('searchbox').first().fill('');
	await expect(down).toBeVisible();
	await page.getByRole('button', { name: 'In use' }).click();
	await expect(down).toHaveCount(0);
});

test('an earlier version fills the form, says what differs, and is saved like any change', async ({
	page
}) => {
	await page.route('**/api/v1/history/group/*', (route) =>
		route.fulfill({
			json: {
				total: 3,
				items: [
					{ labels: [101], at: 3 },
					{ labels: [101, 102], at: 2 },
					{ enterprise: true, at: 1 }
				].map(({ at, ...includes }) => ({
					revision: at,
					at: `2026-12-2${at}T14:00:00Z`,
					by: 'Example Operator',
					content: { name: 'Internet business', includes, excludes: {}, enabled: true }
				}))
			}
		})
	);
	await open(page, '/groups#101');
	await form(page).getByText('Versions').click();
	const second = form(page).getByRole('listitem').filter({ hasText: 'Version 2' }).first();
	await expect(second).toContainText('added: Contractors');
	await expect(second).toContainText('removed: Enterprise addresses');
	await expect(form(page).getByRole('button', { name: 'Restore version 3' })).toHaveCount(0);
	await second.getByRole('button', { name: 'Restore version 2' }).click();
	await expect(form(page).getByRole('button', { name: 'Label Voice , remove' })).toBeVisible();
	await button(page, 'Check').click();
	await expect(form(page).getByRole('region', { name: 'What it does' })).toContainText(
		'added: Contractors'
	);
});

test('disable says what it does first, and what is in use is not deleted', async ({ page }) => {
	const sent: string[] = [];
	page.on('request', (r) => {
		if (/\/labels\/101\?/.test(r.url()) && r.method() !== 'GET')
			sent.push(`${r.method()} ${r.url().includes('dry_run') ? 'dry' : r.postData()}`);
	});
	await open(page, '/labels#101');
	await button(page, 'Delete').click();
	const dialog = page.getByRole('dialog');
	await expect(dialog).toContainText('is still used, so it cannot be deleted');
	await expect(dialog.getByRole('link', { name: 'Internet business' })).toBeVisible();
	await expect(dialog.getByRole('button', { name: 'Delete' })).toHaveCount(0);
	await accessible(page);
	await page.keyboard.press('Escape');
	await expect(button(page, 'Delete')).toBeFocused();
	await button(page, 'Disable').click();
	await expect(dialog).toContainText('Its ranges stay reserved');
	await expect(dialog).toContainText('What it does');
	await accessible(page);
	await dialog.getByRole('button', { name: 'Disable' }).click();
	await expect(page.getByText('Contractors is disabled.')).toBeVisible();
	expect(sent[0]).toBe('PUT dry');
	expect(sent[1]).toContain('"enabled":false');
	expect(sent).toHaveLength(2);
});

test('delete asks once more, and says that nobody can take it back', async ({ page }) => {
	await page.route(/\/tags\/101$/, async (route) => {
		const response = await route.fetch();
		await route.fulfill({ response, json: { ...((await response.json()) as Json), used_by: [] } });
	});
	const gone = page.waitForRequest((r) => r.method() === 'DELETE');
	await open(page, '/tags#101');
	await button(page, 'Delete').click();
	const dialog = page.getByRole('dialog');
	await expect(dialog).toContainText('Nobody can take this back.');
	await dialog.getByRole('button', { name: 'Delete' }).click();
	expect((await gone).url()).toMatch(/\/tags\/101\?revision=3$/);
	await expect(page.getByText('Teams unmarked is deleted.')).toBeVisible();
});

test('an address shows its label, the range that decided, and the larger ones', async ({
	page
}) => {
	await list(page, 'labels', ([a, b]) => [
		{ ...a, ranges: ['192.0.2.128/26'] },
		{ ...b, ranges: ['192.0.2.0/24', '198.51.100.0/24'] },
		{ ...b, id: 103, name: 'Old', enabled: false, ranges: ['192.0.2.128/27'] }
	]);
	await page.route('**/api/v1/explain/address/*', async (route) => {
		const response = await route.fetch();
		const label = { kind: 'label', id: '101', name: 'Contractors' };
		await route.fulfill({ response, json: { ...((await response.json()) as Json), label } });
	});
	await open(page, '/labels');
	const box = page.getByRole('searchbox', { name: 'Look up an address, a range or a label' });
	await box.fill('192.0.2.133');
	const found = page.getByRole('region', { name: '192.0.2.133', exact: true });
	await expect(found).toContainText(
		'192.0.2.133 has the label Contractors, from 192.0.2.128/26. It also lies in 192.0.2.0/24 (Voice), which is larger.'
	);
	// The address of a host stays out of the address of the page, and of the link.
	await expect(page).toHaveURL(/\/labels$/);
	const traffic = found.getByRole('link', { name: /Show traffic/ });
	await expect(traffic).toHaveAttribute('href', /^\/explore\?own=/);
	await accessible(page);
	await box.fill('198.51.100.0/22');
	await expect(page.getByRole('region', { name: 'Known ranges in 198.51.100.0/22' })).toContainText(
		'No label holds all of 198.51.100.0/22. 1 label has smaller ranges in it.'
	);
	await expect(page.getByRole('link', { name: 'Contractors', exact: true })).toHaveCount(0);
	await box.fill('192.0.2.0/24');
	await expect(page.getByText('192.0.2.0/24 has the label Voice.')).toBeVisible();
	await page.getByRole('link', { name: 'New label' }).click();
	const ranges = form(page).getByLabel('Ranges, one on each line');
	await ranges.fill('192.0.2.0/25\n198.51.100.0/24');
	await expect(form(page)).toContainText(
		'198.51.100.0/24 belongs to Voice. Take it out there first.'
	);
	await expect(form(page)).toContainText('Larger ranges of Voice lie around some of these.');
	await ranges.fill('192.0.2.0/23');
	await expect(form(page)).toContainText('Smaller ranges of Contractors, Voice, Old lie in these.');
	await button(page, 'Cancel').click();
	await expect(page.getByRole('link', { name: 'New label' })).toBeFocused();
	await box.fill('contr');
	await expect(page.getByRole('link', { name: 'Contractors', exact: true })).toBeVisible();
	await expect(page.getByRole('link', { name: 'Voice', exact: true })).toHaveCount(0);
	await box.fill('');
	await page.getByRole('button', { name: 'Disabled', exact: true }).click();
	await expect(page.getByRole('link', { name: 'Old', exact: true })).toBeVisible();
	await expect(page.getByRole('link', { name: 'Show traffic of Old' })).toHaveCount(0);
});

test('a group takes members by keyboard, and not one that holds it', async ({ page }) => {
	await list(page, 'groups', (all) =>
		all.map((g) => ({
			...g,
			includes: g['id'] === 103 ? { groups: [101] } : {},
			excludes: {},
			rest: false
		}))
	);
	await open(page, '/groups#101');
	const inside = form(page).getByRole('group', { name: 'Includes' });
	await inside.getByRole('button', { name: 'Any' }).focus();
	await page.keyboard.press('Enter');
	await expect(inside.getByRole('searchbox')).toBeFocused();
	const pick = inside.getByRole('dialog');
	await accessible(page);
	await expect(pick.getByRole('button', { name: /^Internet holds this group/ })).toHaveAttribute(
		'aria-disabled',
		'true'
	);
	await page.keyboard.type('voice');
	await page.keyboard.press('Tab');
	await page.keyboard.press('Enter');
	await page.keyboard.press('Escape');
	const chip = inside.getByRole('button', { name: 'Label Voice , remove' });
	await expect(chip).toBeVisible();
	const checked = page.waitForRequest((r) => r.method() === 'PUT');
	await button(page, 'Check').click();
	expect((await checked).postDataJSON()).toMatchObject({ includes: { labels: [102] } });
	await chip.press('Enter');
	await expect(inside.getByRole('button', { name: 'Any' })).toBeFocused();
});

test('a new tag with two rules and a period sends what was typed', async ({ page }) => {
	await open(page, '/tags');
	await page.getByRole('link', { name: 'New tag' }).click();
	await form(page).getByLabel('Name', { exact: true }).fill('Case 1234');
	const first = form(page).getByRole('group', { name: 'Rule 1' });
	await first.getByLabel('Marking').fill('EF af51');
	await expect(first).toContainText('af51 is not a marking');
	await first.getByLabel('Marking').fill('EF af41');
	await form(page).getByRole('button', { name: 'Add a rule' }).click();
	const second = form(page).getByRole('group', { name: 'Rule 2' });
	await second.getByLabel('Protocols').fill('udp');
	await second.getByLabel('Ports').fill('3478 - 3481');
	await form(page).getByRole('button', { name: 'Take rule 1 away' }).click();
	await expect(first.getByLabel('Ports')).toHaveValue('3478 - 3481');
	await form(page).getByText('Only for a period').click();
	await form(page).getByLabel('From').fill('2026-12-26T08:00');
	const made = page.waitForRequest((r) => r.method() === 'POST' && r.url().includes('/tags'));
	await button(page, 'Check').click();
	expect((await made).postDataJSON()).toEqual({
		name: 'Case 1234',
		rules: [{ protocols: [17], ports: ['3478-3481'] }],
		enabled: true,
		from: '2026-12-26T13:00:00.000Z'
	});
	await expect(button(page, 'Save')).toBeVisible();
	await accessible(page);
});

test('organizations stand in their tree, and ranges go to one', async ({ page }) => {
	await open(page, '/organizations');
	await expect(page.getByRole('heading', { level: 1 })).toHaveText(
		/Organizations: \d+% of the traffic has none/
	);
	await page.getByRole('button', { name: 'Assign ranges' }).click();
	const dialog = page.getByRole('dialog', { name: 'Assign ranges' });
	await dialog.getByLabel('Organization').selectOption({ label: 'Field operations (ops-field)' });
	await dialog.getByLabel('Ranges, one on each line').fill('192.0.2.0/25');
	await accessible(page);
	await dialog.getByRole('button', { name: 'Check' }).click();
	const sent = page.waitForRequest((r) => /\/organizations\/assign$/.test(r.url()));
	await dialog.getByRole('button', { name: 'Assign', exact: true }).click();
	expect((await sent).postDataJSON()).toEqual({ ranges: ['192.0.2.0/25'], organization_id: 102 });
	await expect(page.getByText('1 range is assigned.')).toBeVisible();
	// One cannot belong to itself or to what is below it.
	await page.locator('main a[href="#101"]').first().click();
	await expect(form(page).getByLabel('Belongs to').locator('option')).toHaveText([
		'Nothing: it stands at the top',
		'Example partner (partner-a)'
	]);
});

test('a provider list keeps the published copy, and takes changes', async ({ page }) => {
	await open(page, '/applications', { scene: 'role=operator' });
	await page.getByRole('button', { name: 'Change Microsoft 365' }).click();
	const dialog = page.getByRole('dialog', { name: 'Microsoft 365' });
	await dialog.getByLabel('Add these ranges').fill('203.0.113.0/27');
	await dialog.getByRole('button', { name: 'Check' }).click();
	const sent = page.waitForRequest((r) => r.method() === 'PUT' && !r.url().includes('dry_run'));
	await dialog.getByRole('button', { name: 'Save' }).click();
	expect((await sent).postDataJSON()).toMatchObject({ added: ['203.0.113.0/27'] });
	await expect(page.getByText('The list of Microsoft 365 is saved.')).toBeVisible();
});

test('a finger finds every control of a form', async ({ browser }) => {
	const context = await browser.newContext({ hasTouch: true, isMobile: true });
	const page = await context.newPage();
	await open(page, '/applications#101', { width: 390 });
	await expect(button(page, 'Check')).toBeVisible();
	const low = await page.evaluate(() =>
		[
			...document.querySelectorAll(
				'main button, main summary, main input:not([type=checkbox], [type=radio])'
			)
		]
			.filter((b) => b.getClientRects().length > 0 && b.getBoundingClientRect().height < 39.5)
			.map((b) => `${b.className} ${b.textContent}`)
	);
	expect(low).toEqual([]);
	await context.close();
});
