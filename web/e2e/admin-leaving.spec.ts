/** An interface whose arriving traffic is measured where it leaves, on the LANs: where a person says it, and where it shows. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, changes, noSidewaysScroll, open, panel } from './open.ts';

type Schema = components['schemas'];
const line = { kind: 'interface', id: '504', name: 'Te0/0/2', detail: 'To the Internet' };
/** The second interface of the list is measured so. */
const ports = (page: Page) =>
	changes<Schema['InterfaceList']>(page, '/interfaces?*', (list) => {
		list.items = list.items.slice(0, 4);
		list.total = 4;
		for (const [i, r] of list.items.entries())
			Object.assign(r, { role: 'firewall', measured: i === 1 ? 'leaving' : 'arriving' });
	});

test('a person says that an interface is measured where its traffic leaves', async ({ page }) => {
	await ports(page);
	await open(page, '/admin/interfaces');
	const rows = page.getByRole('region', { name: 'Interfaces' }).getByRole('table').getByRole('row');
	await expect(rows.nth(2)).toContainText('Measured where it leaves');
	await expect(rows.nth(1)).not.toContainText('Measured where it leaves');
	const asked: { body: unknown; dry: boolean }[] = [];
	page.on('request', (r) => {
		if (r.method() === 'PUT')
			asked.push({ body: r.postDataJSON(), dry: r.url().includes('dry_run=true') });
	});
	await rows
		.nth(1)
		.getByRole('button', { name: /Change/ })
		.click();
	const form = page.getByRole('dialog');
	const measured = form.getByLabel('What arrives here is measured');
	await expect(measured).toHaveValue('arriving');
	expect(await measured.getByRole('option').allTextContents()).toEqual([
		'As it arrives',
		'Where it leaves, on the LANs'
	]);
	await expect(form.getByRole('button', { name: 'Check' })).toBeDisabled(); // nothing differs yet
	await measured.selectOption('leaving');
	await accessible(page);
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText(/is saved\./)).toBeVisible();
	expect(asked).toEqual([
		{ body: { measured: 'leaving' }, dry: true },
		{ body: { measured: 'leaving' }, dry: false }
	]);
});

test('the form begins with the role of now, and sends only what a person changes', async ({
	page
}) => {
	await changes<Schema['InterfaceList']>(page, '/interfaces?*', (list) => {
		list.items = list.items.slice(0, 3);
		list.total = 3;
		const now = [
			{ role: 'firewall', suggested_role: 'tunnel', measured: 'arriving' }, // to a cloud security service
			{ role: 'firewall', measured: 'arriving' },
			{ role: 'tunnel', measured: 'leaving' }
		];
		for (const [i, r] of list.items.entries()) Object.assign(r, now[i]);
	});
	const bodies = sent(page, 'POST', '/interfaces/roles');
	await open(page, '/admin/interfaces');
	const boxes = page.getByRole('checkbox', { name: /^Choose/ });
	const form = page.getByRole('dialog');
	const role = form.getByLabel('On the far side is');
	const measured = form.getByLabel('What arrives there is measured');
	const give = async (...rows: number[]): Promise<void> => {
		for (const i of [0, 1, 2]) await boxes.nth(i).setChecked(rows.includes(i));
		await page.getByRole('button', { name: 'Give a role' }).click();
	};
	await give(0);
	await expect(role).toHaveValue('firewall');
	await expect(measured).toHaveValue('arriving');
	await measured.selectOption('leaving');
	await form.getByRole('button', { name: 'Check' }).click();
	await expect
		.poll(() => bodies.at(-1)?.body)
		.toMatchObject({ role: 'firewall', measured: 'leaving' });
	await page.keyboard.press('Escape');

	await give(0, 1, 2); // they differ in both
	await expect(role).toHaveValue('');
	await expect(measured).toHaveValue('');
	await expect(role.getByRole('option', { name: 'Not changed' })).toHaveCount(1);
	await expect(form.getByRole('button', { name: 'Check' })).toBeDisabled(); // nothing changes yet
	await measured.selectOption('leaving');
	await form.getByLabel('Count stored flows again too').check();
	await form.getByLabel('From').fill('2026-12-24T00:00');
	await accessible(page);
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('3 interfaces changed.')).toBeVisible();
	expect(bodies.at(-1)?.dry).toBe(false);
	const { interfaces, ...rest } = bodies.at(-1)?.body as Schema['RoleChange'];
	expect(interfaces).toHaveLength(3);
	expect(rest).toEqual({ measured: 'leaving', rebuild_from: '2026-12-24T05:00:00.000Z' });
});

test('the page of the router says whether it measures what the settings ask for', async ({
	page
}) => {
	let egress = true;
	let asked: Schema['Ref'][] = [line];
	await changes<Schema['RouterPage']>(page, '/routers/301/page', (json) => {
		json.report.measured_leaving = asked;
		for (const d of json.report.domains) d.egress = egress;
		for (const [i, x] of json.interfaces.entries()) x.measured = i === 0 ? 'leaving' : 'arriving';
	});
	const says = async (text: string): Promise<void> => {
		await open(page, '/routers/301');
		await expect(page.getByText(text)).toBeVisible();
	};
	await says('Yes, as the settings ask for Te0/0/2');
	await expect(page.getByRole('table', { name: 'Interfaces of this router' })).toContainText(
		', measured where it leaves'
	);
	await accessible(page);
	egress = false;
	await says('No, and the settings ask for it for Te0/0/2');
	asked = [];
	egress = true;
	await says('Yes: flo leaves those records out');
});

test('Data quality names a monitor that is missing or too many', async ({ page }) => {
	await changes<Schema['RouterFaultList']>(page, '/quality/routers?*', (list) => {
		const kinds = ['leaving-not-metered', 'arrival-metered-too'] as const;
		list.items = list.items.slice(0, 2);
		for (const [i, f] of list.items.entries()) f.fault = kinds[i % 2] ?? 'silent';
	});
	await open(page, '/quality');
	await expect(page.getByText('Not measured when leaving').first()).toBeVisible();
	await page.setViewportSize({ width: 390, height: 844 });
	await noSidewaysScroll(page);
});

test('the page of the interface says it too', async ({ page }) => {
	await changes<Schema['InterfacePage']>(page, '/interfaces/501/page', (a) => {
		a.interface.measured = 'leaving';
	});
	await open(page, '/interfaces/501');
	await expect(page.getByText('measured where its traffic leaves')).toBeVisible();
	await expect(panel(page, 'Five figures')).toBeVisible();
});
