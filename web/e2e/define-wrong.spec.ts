/** The pages of definitions when something goes wrong: lists that do not come, mistakes out of sight, and other people. */
import { expect, test } from '@playwright/test';
import { alter, button, form, list, type Json } from './define.ts';
import { accessible, open, problem } from './open.ts';

const FAR = 'Ranges, one on each line';

test('without the list of labels, nothing says that there is no label', async ({ page }) => {
	await page.route(/\/api\/v1\/labels\?/, (route) => problem(route, 503, { code: 'busy' }));
	await open(page, '/labels');
	const box = page.getByRole('searchbox', { name: 'Look up an address, a range or a label' });
	await box.fill('192.0.2.128/26');
	const found = page.getByRole('region', { name: 'Known ranges in 192.0.2.128/26' });
	await expect(found.getByRole('status')).toHaveText(
		'flo has not read the list of labels, so it cannot say which label holds 192.0.2.128/26.'
	);
	await page.getByRole('link', { name: 'New label' }).click();
	await form(page).getByLabel(FAR).fill('192.0.2.128/26');
	await expect(form(page)).toContainText('so this does not show which ranges overlap');
});

test('the lookup reads a range in every form, and says what is no range', async ({ page }) => {
	await list(page, 'labels', ([a]) => [{ ...a, ranges: ['192.0.2.128/26', '2001:db8:42:7::/64'] }]);
	await open(page, '/labels');
	const box = page.getByRole('searchbox', { name: 'Look up an address, a range or a label' });
	for (const [typed, range] of [
		['2001:DB8:42:7::/64', '2001:db8:42:7::/64'],
		['192.0.2.128 - 192.0.2.191', '192.0.2.128/26']
	] as const) {
		await box.fill(typed);
		await expect(page.getByText(`${range} has the label Contractors.`)).toBeVisible();
		await expect(page.getByRole('link', { name: 'Contractors', exact: true })).toHaveCount(2);
	}
	await box.fill('192.0.2.5/25');
	await expect(page.getByText('Did you mean 192.0.2.0/25?')).toBeVisible();
	await box.fill('192.0.2.130-192.0.2.140');
	await expect(page.getByText('192.0.2.130-192.0.2.140 is more than one range.')).toBeVisible();
	await expect(page.locator('main a[href="#101"]')).toBeVisible();
});

test('a year is typed digit by digit, and one without four digits is not sent', async ({
	page
}) => {
	await open(page, '/tags#new');
	await form(page).getByLabel('Name', { exact: true }).fill('Case 1234');
	await form(page).getByText('Only for a period').click();
	const to = form(page).getByLabel(/^To\b/);
	await to.fill('2026-12-30T19:00');
	const year = async (digits: string): Promise<void> => {
		await to.focus();
		await page.keyboard.press('Tab');
		await page.keyboard.press('Tab');
		await page.keyboard.type(digits);
	};
	await year('2');
	await expect(form(page)).toContainText('A year has four digits');
	await button(page, 'Check').click();
	await expect(to).toBeFocused();
	await expect(form(page).getByRole('region', { name: 'What it does' })).toHaveCount(0);
	await page.locator('h1').click();
	await year('2027');
	await expect(to).toHaveValue('2027-12-30T19:00');
	const made = page.waitForRequest((r) => r.method() === 'POST' && r.url().includes('/tags'));
	await button(page, 'Check').click();
	expect((await made).postDataJSON()).toMatchObject({ to: '2027-12-31T00:00:00.000Z' });
});

test('the end of a tag has its year and its zone', async ({ page }) => {
	await list(page, 'tags', (all) => all.map((t) => ({ ...t, to: '2027-12-10T00:00:00Z' })));
	await open(page, '/tags');
	await expect(page.getByText('to Thu, Dec 9, 2027, 19:00 EST').first()).toBeVisible();
});

test('Check opens the closed part of a form that has the mistake', async ({ page }) => {
	await page.route(/\/api\/v1\/tags\?/, (route) =>
		route.request().method() === 'POST'
			? problem(route, 422, {
					code: 'invalid',
					fields: [{ field: 'rules.0.labels', message: 'The label 102 is gone.' }]
				})
			: route.fallback()
	);
	await open(page, '/tags#new');
	await form(page).getByLabel('Name', { exact: true }).fill('Case 1234');
	const more = form(page).getByText('More tests');
	const ranges = form(page).getByLabel('Address ranges');
	await more.click();
	await ranges.fill('192.0.2.5/25');
	await more.click();
	await expect(ranges).toBeHidden();
	await button(page, 'Check').click();
	await expect(ranges).toBeFocused();
	await ranges.fill('192.0.2.0/25');
	const period = form(page).getByText('Only for a period');
	await period.click();
	await form(page).getByLabel('From').fill('2026-12-27T10:00');
	const to = form(page).getByLabel(/^To\b/);
	await to.fill('2026-12-26T10:00');
	await period.click();
	await button(page, 'Check').click();
	await expect(form(page).getByText('The end comes before the start.')).toBeVisible();
	await expect(to).toBeFocused();
	await to.fill('2026-12-28T10:00');
	await more.click();
	await expect(ranges).toBeHidden();
	await button(page, 'Check').click();
	await expect(form(page).getByText('The label 102 is gone.')).toBeVisible();
	await expect(
		form(page).getByRole('group', { name: 'Label' }).getByRole('button').first()
	).toBeFocused();
	await accessible(page);
});

test('a new application joins an order that is being changed, and one that is gone leaves it', async ({
	page
}) => {
	const orders: number[][] = [];
	let extra: number[] = [];
	let gone = 0;
	await list(page, 'categories', (all) => [
		...all.filter((c) => c['id'] !== gone),
		...extra.map((id) => ({ ...all[0], id, name: `New ${id}`, slug: `new-${id}`, place: id }))
	]);
	await page.route(/\/category-order\?/, async (route) => {
		orders.push((route.request().postDataJSON() as { ids: number[] }).ids);
		if (orders.length > 1) return route.fallback();
		extra = [109, 110];
		gone = 108;
		await problem(route, 409, { code: 'wrong_revision', title: 'The list is another one.' });
	});
	await open(page, '/applications');
	await page.getByRole('button', { name: 'Move Voice and video down' }).click();
	await page.getByRole('link', { name: 'New application' }).click();
	await form(page).getByLabel('Name', { exact: true }).fill('New 109');
	await form(page).getByLabel('Ports').first().fill('8443');
	await button(page, 'Check').click();
	extra = [109];
	await button(page, 'Save').click();
	const row = page.getByRole('row').filter({ hasText: 'New 109' });
	await expect(row).toContainText('9');
	await page.getByRole('button', { name: 'Move New 109 up' }).click();
	await expect(page.getByText('New 109 is number 8 of 9 now.')).toBeAttached();
	const box = page.getByRole('region', { name: 'New order' });
	await box.getByRole('button', { name: 'Check' }).click();
	expect(orders).toEqual([[102, 101, 103, 104, 105, 106, 107, 109, 108]]);
	await box.getByRole('button', { name: 'Keep my change, on the newest version' }).click();
	await expect(page.getByRole('row').filter({ hasText: 'New 110' })).toBeVisible();
	await box.getByRole('button', { name: 'Check' }).click();
	await expect(box).toContainText('What it does');
	expect(orders[1]).toEqual([102, 101, 103, 104, 105, 106, 107, 109, 110]);
});

test('without the lists of names, the form of a rule says so', async ({ page }) => {
	await page.route(/\/api\/v1\/(labels|sites|groups|providers)(\?|$)/, (route) =>
		problem(route, 503, { code: 'busy' })
	);
	await open(page, '/tags#new');
	await expect(form(page).getByRole('alert')).toContainText('Some lists did not come');
	const lists = form(page).getByRole('group', { name: 'Provider list' });
	await lists.getByRole('button').click();
	await expect(lists).toContainText('flo has not read this list: Provider list.');
	await expect(lists).not.toContainText('Nothing has this name');
	await accessible(page);
});

test('an effect names what uses the thing, and a second yes comes before disabling', async ({
	page
}) => {
	const used_by = [{ kind: 'dashboard', id: '7', name: 'Morning view' }];
	const sent: string[] = [];
	await alter(
		page,
		/\/organizations\/101\?/,
		(json, route) => {
			const dry = route.request().url().includes('dry_run');
			sent.push(dry ? 'dry' : 'saved');
			return dry
				? { ...json, used_by, records_changed: 1200, needs_approval: 'It holds half.' }
				: json;
		},
		'PUT'
	);
	await open(page, '/organizations#101');
	await button(page, 'Disable').click();
	const dialog = page.getByRole('dialog');
	await expect(dialog.getByRole('link', { name: 'Morning view' })).toBeVisible();
	await expect(dialog).toContainText('1,200');
	const go = dialog.getByRole('button', { name: 'Disable' });
	await expect(go).toBeDisabled();
	await dialog.getByLabel('Yes, do it').check();
	expect(sent).toEqual(['dry']);
	await go.click();
	await expect(page.getByText('Operations is disabled.')).toBeVisible();
	expect(sent).toEqual(['dry', 'saved']);
});

test('a label does not overlap itself, and a range with a dash meets that of another', async ({
	page
}) => {
	await list(page, 'labels', ([a, b]) => [
		{ ...a, ranges: ['192.0.2.128/26'] },
		{ ...b, ranges: ['198.51.100.0/24'] }
	]);
	await alter(page, /\/labels\/101$/, (json) => ({ ...json, ranges: ['192.0.2.128/26'] }));
	await open(page, '/labels#101');
	const ranges = form(page).getByLabel(FAR);
	await ranges.fill('192.0.2.128/26\n198.51.100.0-198.51.100.255');
	await expect(form(page)).toContainText('198.51.100.0/24 belongs to Voice.');
	await expect(form(page)).not.toContainText('belongs to Contractors');
});

test('groups say why there is no share, and a disabled organization offers no traffic', async ({
	page
}) => {
	await list(page, 'groups', (all) => all.map((g) => ({ ...g, share_day: null })));
	await list(page, 'organizations', (all) => all.map((o) => ({ ...o, enabled: false })));
	await open(page, '/groups');
	await expect(page.getByText('"no data": a range of it is less than a day old')).toBeVisible();
	await page.goto('/organizations');
	await expect(page.getByText('Disabled', { exact: true }).nth(1)).toBeVisible();
	await expect(page.getByRole('table').getByRole('link', { name: /Show traffic/ })).toHaveCount(0);
});

test('a provider list that someone else changed takes the change on its newest version', async ({
	page
}) => {
	let revision = 3;
	const sent: Json[] = [];
	await list(page, 'providers', (all) =>
		all.map((p) => ({ ...p, revision, added: revision > 3 ? ['203.0.113.64/27'] : [] }))
	);
	await page.route(/\/providers\/\d+\?/, async (route) => {
		sent.push({
			revision: new URL(route.request().url()).searchParams.get('revision'),
			...(route.request().postDataJSON() as Json)
		});
		if (sent.length > 1) return route.fallback();
		revision = 50;
		await problem(route, 409, { code: 'wrong_revision', title: 'Someone changed this list.' });
	});
	await open(page, '/applications', { scene: 'role=operator' });
	await page.getByRole('button', { name: 'Change Microsoft 365' }).click();
	const dialog = page.getByRole('dialog', { name: 'Microsoft 365' });
	await dialog.getByLabel('Add these ranges').fill('203.0.113.0/27');
	await dialog.getByRole('button', { name: 'Check' }).click();
	await dialog.getByRole('button', { name: 'Keep my change, on the newest version' }).click();
	await expect(dialog.getByLabel('Add these ranges')).toHaveValue(
		'203.0.113.64/27\n203.0.113.0/27'
	);
	await dialog.getByRole('button', { name: 'Check' }).click();
	await expect(dialog.getByRole('region', { name: 'What it does' })).toBeVisible();
	expect(sent[1]).toMatchObject({
		revision: '50',
		added: ['203.0.113.64/27', '203.0.113.0/27']
	});
	// Opened again, it is the list of now.
	revision = 51;
	await dialog.getByRole('button', { name: 'Cancel' }).click();
	await page.getByRole('button', { name: 'Change Microsoft 365' }).click();
	await dialog.getByLabel('Add these ranges').fill('203.0.113.0/28');
	await dialog.getByRole('button', { name: 'Check' }).click();
	await expect(dialog.getByRole('region', { name: 'What it does' })).toBeVisible();
	expect(sent[2]).toMatchObject({ revision: '51' });
});

test('Escape asks before typed ranges go', async ({ page }) => {
	await open(page, '/applications');
	const ask = page.getByRole('dialog', { name: 'Your change is not saved' });
	for (const [path, press, title, label] of [
		['/applications', 'Change Microsoft 365', 'Microsoft 365', 'Add these ranges'],
		['/organizations', 'Assign ranges', 'Assign ranges', FAR]
	] as const) {
		await page.goto(path);
		await page.getByRole('button', { name: press }).click();
		const dialog = page.getByRole('dialog', { name: title });
		await dialog.getByLabel(label).fill('203.0.113.0/27');
		await page.keyboard.press('Escape');
		await expect(ask).toBeVisible();
		// The browser closes a window by itself when Escape comes again and again.
		await page.keyboard.press('Escape');
		await expect(ask).toHaveCount(0);
		await page.keyboard.press('Escape');
		await ask.getByRole('button', { name: 'Go back to the form' }).click();
		await expect(dialog.getByLabel(label)).toHaveValue('203.0.113.0/27');
		await dialog.getByRole('button', { name: 'Close' }).click();
		await ask.getByRole('button', { name: 'Leave it' }).click();
		await expect(dialog).toHaveCount(0);
		await page.getByRole('button', { name: press }).click();
		// The window opens when the newest list is here.
		await expect(dialog).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(dialog).toHaveCount(0);
		await expect(ask).toHaveCount(0);
	}
});
