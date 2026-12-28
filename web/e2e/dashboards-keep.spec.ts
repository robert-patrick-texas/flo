/** Saving, versions, sharing and files: nothing that a person made is lost without a word. */
import { expect, test } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { board, remember, text } from './boards.ts';
import { accessible, open, panel } from './open.ts';

test('when someone was faster, nothing is lost', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/200/edit');
	const save = page.getByRole('button', { name: 'Save', exact: true });
	const mine = async (): Promise<void> => {
		await expect(page.locator('[data-panel]')).toHaveCount(3);
		await expect(save).toBeVisible();
		store.boards[0] = board({ revision: 7, name: 'Theirs', updated_by: 'Example Two' });
		await page.getByLabel('Name').fill('Mine');
		await save.click();
		await expect(page.getByRole('dialog')).toContainText('Example Two saved it on');
	};
	await mine();
	await accessible(page);
	await page.keyboard.press('Escape');
	await expect(page.getByLabel('Name')).toHaveValue('Mine');
	expect(store.saved).toHaveLength(0);
	await save.click();
	await page.getByRole('button', { name: 'Save mine over it' }).click();
	await expect(page.getByRole('heading', { name: 'Mine' })).toBeVisible();
	expect(store.saved[0]?.revision).toBe('7');

	await page.getByRole('link', { name: 'Change' }).click();
	await mine();
	await page.getByRole('button', { name: 'Save mine as a copy' }).click();
	await expect(page).toHaveURL(/\/dashboards\/201\?/);
	expect(store.boards.map((b) => b.name)).toEqual(['Theirs', 'Mine (copy)']);
});

test('leaving without saving asks first', async ({ page }) => {
	await remember(page);
	await open(page, '/dashboards/200/edit');
	await page.getByRole('link', { name: 'Cancel' }).click();
	await expect(page).toHaveURL(/\/dashboards\/200(\?|$)/);
	await page.getByRole('link', { name: 'Change' }).click();
	await page.getByRole('button', { name: 'Remove First' }).click();
	// A change of the selection is no leaving.
	await page.getByRole('button', { name: 'Inbound', exact: true }).click();
	await expect(page).toHaveURL(/dir=in/);
	await page
		.getByRole('navigation', { name: 'Pages' })
		.getByRole('link', { name: 'Dashboards' })
		.click();
	await expect(page.getByRole('dialog')).toContainText(
		'Your changes to Night shift are lost then.'
	);
	await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
	await expect(page.locator('[data-panel]')).toHaveCount(2);
	await page.getByRole('link', { name: 'Cancel' }).click();
	await page.getByRole('button', { name: 'Leave' }).click();
	await expect(page.getByRole('heading', { name: 'Night shift' })).toBeVisible();
	await expect(page.locator('[data-panel]')).toHaveCount(3);
});

test('Back from a template asks only when something was changed', async ({ page }) => {
	await remember(page);
	await open(page, '/dashboards/new');
	const template = page.getByRole('link', { name: 'One site' });
	await template.click();
	await expect(page.getByLabel('Name')).toHaveValue('One site');
	await page.goBack();
	await expect(template).toBeVisible();
	await template.click();
	await page.getByLabel('Name').fill('S14 at night');
	await page.goBack();
	await expect(page.getByRole('dialog')).toContainText(
		'Your changes to S14 at night are lost then.'
	);
	await page.keyboard.press('Escape');
	await expect(page.getByLabel('Name')).toHaveValue('S14 at night');
});

test('an earlier version is looked at first, and then put back', async ({ page }) => {
	const store = await remember(page);
	const { content } = board();
	store.history = [
		{
			revision: 3,
			at: '2026-12-20T14:00:00Z',
			by: 'Example Operator',
			content: { name: 'Night shift', shared: true, enabled: true, content }
		},
		{
			revision: 2,
			at: '2026-12-19T14:00:00Z',
			by: 'Example Two',
			content: {
				name: 'Night',
				shared: false,
				enabled: true,
				content: { ...content, panels: [text('p1', 'Only one')] }
			}
		},
		{
			revision: 1,
			at: '2026-12-18T14:00:00Z',
			by: 'Example Two',
			content: { name: 'Contractors', ranges: [] }
		}
	];
	await open(page, '/dashboards/200');
	await page.getByRole('button', { name: 'Menu: Night shift' }).click();
	await page.getByRole('button', { name: 'Earlier versions' }).click();
	const list = page.getByRole('dialog', { name: 'Versions' });
	await expect(list).toContainText('Version 3, in use now');
	await expect(list).toContainText('This page cannot read it');
	await accessible(page);
	await list.getByRole('button', { name: /^Look at it ?: version 2/ }).click();
	await expect(panel(page, 'Only one')).toBeVisible();
	await expect(page.getByRole('status').filter({ hasText: 'It is not in use.' })).toBeVisible();
	await page.getByRole('button', { name: 'Put it back' }).click();
	await expect(page.getByText('Version 2 is in use again.')).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Night', exact: true })).toBeVisible();
	// It was personal then. Putting it back takes it from nobody.
	expect(store.saved[0]?.body).toMatchObject({ name: 'Night', shared: true, enabled: true });
});

test('sharing, disabling and deleting from the menu', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards');
	const menu = page.getByRole('button', { name: 'Menu: Night shift' });
	const choose = async (name: string): Promise<void> => {
		await menu.click();
		await page.getByRole('button', { name, exact: true }).click();
	};
	await expect(menu).toBeVisible();
	// The next change does not wait for the list, which still has the revision before.
	let go = (): void => undefined;
	store.slow = new Promise((done) => (go = done));
	await choose('Stop sharing');
	await expect(page.getByText('Night shift is personal now.')).toBeVisible();
	await choose('Disable');
	await expect(page.getByText('Night shift is disabled.')).toBeVisible();
	expect(store.saved.map((s) => [s.revision, s.body.shared, s.body.enabled])).toEqual([
		['3', false, true],
		['4', false, false]
	]);
	go();
	await page.goto('/dashboards/200');
	await expect(page.getByText('Read-only accounts do not see it.')).toBeVisible();
	await page.getByRole('button', { name: 'Enable' }).click();
	await expect(page.getByText('Night shift is enabled again.')).toBeVisible();
	await choose('Delete');
	await expect(page.getByRole('dialog')).toContainText('Disable it instead');
	await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
	await expect(page).toHaveURL(/\/dashboards(\?|$)/);
	await expect(page.getByRole('link', { name: 'Night shift' })).toHaveCount(0);
});

test('an operator deletes nothing, and does not stop the sharing of another person', async ({
	page
}) => {
	await remember(page, board({ mine: false, owner: 'Example Two' }));
	await open(page, '/dashboards', { scene: 'role=operator' });
	await page.getByRole('button', { name: 'Menu: Night shift' }).click();
	await expect(page.getByRole('link', { name: 'Change' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Disable', exact: true })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Delete' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Stop sharing' })).toHaveCount(0);
	// One that comes with flo is copied, and not changed.
	await page.goto('/dashboards/100/edit');
	await expect(page.getByText(/comes with flo and stays as it is/)).toBeVisible();
});

test('a dashboard goes into a file and comes back', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards');
	await page.getByRole('button', { name: 'Menu: Night shift' }).click();
	const download = page.waitForEvent('download');
	await page.getByRole('button', { name: 'Save as a file' }).click();
	const file = await download;
	expect(file.suggestedFilename()).toBe('flo-night-shift.json');
	const path = await file.path();
	const choose = page.getByLabel('File of a dashboard');
	await choose.setInputFiles({
		name: 'other.json',
		mimeType: 'application/json',
		buffer: Buffer.from('{}')
	});
	await expect(page.getByText(/other.json is no dashboard of flo\./)).toBeVisible();
	await choose.setInputFiles({
		name: 'mine.json',
		mimeType: 'application/json',
		buffer: readFileSync(path)
	});
	await expect(page.getByLabel('Name')).toHaveValue('Night shift');
	await expect(page.locator('[data-panel]')).toHaveCount(3);
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page).toHaveURL(/\/dashboards\/201\?/);
	expect(store.saved[0]?.body.content).toEqual(board().content);
});

test('a chart joins another dashboard from its menu', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/100?is=site:102');
	await panel(page, 'Largest changes').getByRole('button', { name: /^Menu/ }).click();
	await page.getByRole('button', { name: 'Add to dashboard' }).click();
	const form = page.getByRole('dialog', { name: 'Add to dashboard' });
	await expect(form.getByLabel('Dashboard')).toHaveValue('200');
	await expect(form.getByLabel('Look')).toHaveValue('changed');
	await accessible(page);
	await form.getByRole('button', { name: 'Add' }).click();
	await page.getByRole('link', { name: 'Open it' }).click();
	await expect(panel(page, 'Largest changes')).toBeVisible();
	const added = store.saved[0]?.body.content.panels[3];
	expect(added).toMatchObject({
		id: 'p4',
		title: 'Largest changes',
		visual: 'table',
		query: { order: 'change' }
	});
	// It follows the new dashboard, so the site of the page stays behind.
	expect(added?.query?.selection).toEqual([]);
});
