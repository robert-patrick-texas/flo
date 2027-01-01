/** The proposals of flo for where traffic is measured: an admin confirms them or turns them down, on First week and on two more pages. */
import { expect, test } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, changes, open, panel, problem, says } from './open.ts';

type Schema = components['schemas'];
const FIRST_WEEK = '/admin/first-week';

test('an admin confirms all proposals, and flo first says what that does', async ({ page }) => {
	const all = sent(page, 'POST', '/interfaces/measured');
	await open(page, FIRST_WEEK);
	const fix = panel(page, 's05-wan-r01: 2 things to fix');
	await expect(fix.getByRole('row', { name: /Tu100/ })).toContainText('Where it leaves');
	await fix.getByRole('button', { name: 'Confirm all 3' }).click();
	const form = page.getByRole('dialog');
	await expect(form).toContainText('s05-wan-r01 Te0/0/0');
	await form.getByLabel('Count stored flows again too').check();
	await accessible(page);
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Confirm' }).click();
	await expect(page.getByText('3 interfaces changed: Where it leaves.')).toBeVisible();
	const body = { interfaces: [509, 1510, 1511], measured: 'leaving', rebuild: true };
	expect(all).toEqual([
		{ body, dry: true },
		{ body, dry: false }
	]);
});

test('an admin turns one proposal down', async ({ page }) => {
	const all = sent(page, 'POST', '/interfaces/measured');
	await open(page, FIRST_WEEK);
	const fix = panel(page, 's05-wan-r01: 2 things to fix');
	await fix.getByRole('button', { name: 'Choose', exact: true }).click();
	await expect(fix.getByRole('button', { name: 'Turn down 0' })).toHaveAttribute(
		'aria-disabled',
		'true'
	);
	await fix.getByRole('checkbox', { name: 'Choose s05-wan-r01 Tu100' }).check();
	await fix.getByRole('button', { name: 'Turn down 1' }).click();
	const form = page.getByRole('dialog');
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Turn down' }).click();
	await expect(
		page.getByText('Turned down. flo proposes it again when the role changes.')
	).toBeVisible();
	expect(all.at(-1)).toEqual({
		body: { interfaces: [1511], measured: 'leaving', dismiss: true },
		dry: false
	});
	await expect(fix.getByRole('checkbox')).toHaveCount(0);
});

test('two ways of measuring are two tables, each with its own yes', async ({ page }) => {
	await changes<Schema['MeasuredProposalList']>(page, '/interfaces/proposals*', (list) => {
		Object.assign(list.items[0] ?? {}, { measured: 'leaving', propose: 'arriving' });
	});
	const all = sent(page, 'POST', '/interfaces/measured');
	await open(page, '/admin/interfaces');
	const box = panel(page, 'Proposals');
	await expect(box.getByRole('table')).toHaveCount(2);
	await expect(box.getByRole('button', { name: 'Confirm all 2' })).toBeVisible();
	await box.getByRole('button', { name: 'Confirm it' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Check' }).click();
	await expect.poll(() => all[0]?.body).toMatchObject({ interfaces: [509], measured: 'arriving' });
});

test('the proposals of a router stand on its page', async ({ page }) => {
	const asked: string[] = [];
	page.on('request', (r) => {
		if (r.url().includes('/interfaces/proposals')) asked.push(new URL(r.url()).search);
	});
	await open(page, '/admin/routers/305');
	await expect(panel(page, 'Proposals')).toContainText('Tu100');
	expect(asked).toEqual(['?router=305']);
	await says(page, '/interfaces/proposals*', { items: [], total: 0 });
	await page.reload();
	await expect(panel(page, 'What it sends')).toBeVisible();
	await expect(panel(page, 'Proposals')).toHaveCount(0);
});

test('a page says that the proposals did not load, and asks again', async ({ page }) => {
	const path = '**/api/v1/interfaces/proposals*';
	for (const [where, name] of [
		[FIRST_WEEK, 's05-wan-r01: 2 things to fix'],
		['/admin/interfaces', 'Proposals'],
		['/admin/routers/305', 'Proposals']
	] as const) {
		await page.route(path, (route) => problem(route, 503, {}));
		await open(page, where);
		const box = panel(page, name);
		await expect(box.getByRole('alert')).toContainText('It did not work.');
		await expect(box.getByRole('table')).toHaveCount(0);
		await accessible(page);
		await page.unroute(path);
		await box.getByRole('button', { name: 'Try again' }).click();
		await expect(box.getByRole('row', { name: /Tu100/ })).toBeVisible();
		await expect(box.getByRole('alert')).toHaveCount(0);
	}
});
