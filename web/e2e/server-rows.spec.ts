/** The rows of the form of a server: how they come and go, what each sends, and where a mistake stands. */
import { expect, test } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, changes, open, says } from './open.ts';
import { address, change, check, dialog, LIST, paste, row } from './servers.ts';

type Schema = components['schemas'];
type Input = Schema['EnterpriseServerInput'];
const SAVE = '/enterprise-servers/101?*';

test('a pasted list becomes rows, with the ports of the row', async ({ page }) => {
	const bodies = sent(page, 'PUT', '/enterprise-servers/101');
	await change(page);
	await paste(address(row(page, 2)), '198.18.101.21\n198.18.101.22, 198.18.102.0/28\n');
	await expect(address(row(page, 4))).toBeFocused();
	for (const [i, range] of [
		'198.18.100.20',
		'198.18.101.21',
		'198.18.101.22',
		'198.18.102.0/28'
	].entries())
		await expect(address(row(page, i + 1))).toHaveValue(range);
	await expect(row(page, 4).getByLabel('Ports')).toHaveValue('443 8000-8100');
	await expect(dialog(page)).toContainText('counts the days again');
	// One address, and a text that is no list, go in as always: the browser puts them there.
	await paste(address(row(page, 1)), '198.18.100.99');
	await paste(address(row(page, 1)), 'see the ticket');
	await paste(address(row(page, 1)), '198.18.100.20 8443'); // as the list writes an address with its port
	await expect(dialog(page).getByRole('group')).toHaveCount(4);
	const all = Array.from({ length: 5001 }, (_, i) => `198.18.${i >> 8}.${i % 256}`).join('\n');
	await paste(address(row(page, 1)), all);
	await expect(dialog(page).getByRole('alert')).toContainText(
		'These are 5,001 addresses. A server has 5,000 at most.'
	);
	await expect(dialog(page).getByRole('group')).toHaveCount(4);
	// A line that is no address has a row of its own, where Check says so. The other lines are whole.
	await paste(address(row(page, 4)), '198.18.102.1\npayroll03\n198.18.102.3');
	await expect(dialog(page).getByRole('group')).toHaveCount(6);
	await expect(address(row(page, 5))).toHaveValue('payroll03');
	await expect(address(row(page, 6))).toHaveValue('198.18.102.3');
	await check(page);
	await expect.poll(() => (bodies[0]?.body as Input | undefined)?.entries.length).toBe(6);
});

test('a server with as many addresses as a rule of a firewall can bring opens and saves', async ({
	page
}) => {
	const bodies = sent(page, 'PUT', '/enterprise-servers/101');
	await changes<Schema['EnterpriseServerList']>(page, LIST, (a) => {
		const one = a.items[0]?.entries.find((e) => e.public === 'no');
		if (!a.items[0] || !one) throw new Error('the mock API has no such server');
		a.items[0].entries = Array.from({ length: 1000 }, (_, i) => ({
			...one,
			range: `198.18.${i >> 8}.${i % 256}`
		}));
	});
	await change(page);
	await expect(dialog(page).getByRole('group')).toHaveCount(1000);
	await check(page);
	await expect.poll(() => (bodies[0]?.body as Input | undefined)?.entries.length).toBe(1000);
});

test('a protocol without ports has none outside either, and sends 0 for both', async ({ page }) => {
	const bodies = sent(page, 'PUT', '/enterprise-servers/101');
	await change(page);
	const nat = row(page, 1);
	for (const [i, [name, protocol, has]] of (
		[
			['ESP', 50, false],
			['ICMP (IPv4)', 1, false],
			['UDP', 17, true]
		] as const
	).entries()) {
		await nat.getByLabel('Protocol').selectOption(name);
		for (const [field, text] of [
			['Ports', '8443'],
			['Public port', '443']
		] as const) {
			await expect(nat.getByLabel(field)).toBeEnabled({ enabled: has });
			await expect(nat.getByLabel(field)).toHaveValue(has ? text : '');
		}
		await check(page);
		await expect.poll(() => bodies.length).toBe(i + 1);
		expect((bodies[i]?.body as Input).entries[0]).toMatchObject({
			protocol,
			ports: has ? [{ from: 8443, to: 8443 }] : [],
			public_port: has ? 443 : 0
		});
	}
});

test('a server that lost its last address can have a note, an end and an address', async ({
	page
}) => {
	await changes<Schema['EnterpriseServerList']>(page, LIST, (list) => {
		for (const s of list.items) s.entries = [];
	});
	const bodies = sent(page, 'PUT', '/enterprise-servers/101');
	await open(page, '/enterprise-servers');
	await page.getByRole('button', { name: 'Change Payroll' }).click();
	const form = dialog(page);
	await form.getByLabel('Note').fill('Its last address has ended');
	await check(page);
	await expect.poll(() => bodies[0]?.body).toMatchObject({ entries: [] });
	// A row that somebody adds can go again, and the focus stays in the form.
	const add = form.getByRole('button', { name: 'Add an address' });
	await add.click();
	await expect(address(row(page, 1))).toBeFocused();
	await form.getByRole('button', { name: 'Remove this row' }).click();
	await expect(add).toBeFocused();
	await expect(form.getByRole('group')).toHaveCount(0);
	await accessible(page);
});

test('a mistake in the third row gets the focus, and stays with its row', async ({ page }) => {
	await change(page);
	await paste(address(row(page, 2)), '198.18.101.21\n198.18.101.22');
	await row(page, 3).getByLabel('Ports').fill('443 https');
	await check(page);
	const ports = row(page, 3).getByLabel('Ports');
	await expect(ports).toBeFocused();
	await expect(ports).toHaveAccessibleDescription(/https is not a port/);
	await accessible(page);
	await dialog(page).getByRole('button', { name: 'Remove 198.18.101.21' }).click();
	await expect(row(page, 2).getByLabel('Ports')).toHaveAccessibleDescription(/https is not a port/);
	await row(page, 2).getByLabel('Ports').fill('443');
	// The same for a mistake that the API finds.
	const wrong = 'is one address, when it has another address outside';
	await says(page, SAVE, { fields: [{ field: 'entries.1.range', message: wrong }] }, 422);
	await check(page);
	await expect(address(row(page, 2))).toHaveAccessibleDescription(new RegExp(wrong));
	await expect(address(row(page, 2))).toBeFocused();
});

test('an address that another server has is named above the buttons, and the focus stays there', async ({
	page
}) => {
	await change(page);
	const taken =
		'The server Directory and DNS has the address 198.18.101.20 TCP 443 at the same time.';
	await says(
		page,
		SAVE,
		{ code: 'taken', title: taken, fields: [{ field: 'entries', message: taken }] },
		409
	);
	const button = dialog(page).getByRole('button', { name: 'Check' });
	await button.click();
	await expect(dialog(page).getByRole('alert').last()).toContainText(taken);
	await expect(button).toBeFocused();
	// Who sent the form from a field is still there.
	const name = dialog(page).getByLabel('Name');
	await name.fill('Payroll 2');
	await name.press('Enter');
	await expect(dialog(page).getByRole('alert').last()).toContainText(taken);
	await expect(name).toBeFocused();
});
