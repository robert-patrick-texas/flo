/** The form of a server: its look, what it sends, what it offers, and what it says when somebody else was faster. */
import { expect, test } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, changes, facts, noSidewaysScroll, open, says } from './open.ts';
import { address, change, check, dialog, row } from './servers.ts';

type Schema = components['schemas'];
type Input = Schema['EnterpriseServerInput'];

for (const [theme, width] of [
	['light', 390],
	['dark', 390],
	['federal', 390],
	['light', 1440],
	['dark', 1440],
	['darkcb', 1440],
	['federal', 1440]
] as const)
	test(`the form in ${theme} at ${width}`, async ({ page }) => {
		await change(page, width, theme);
		const form = dialog(page);
		expect(await form.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
		await noSidewaysScroll(page);
		await accessible(page);
		await expect(row(page, 1)).toContainText('DC1, Operations, servers, env=prod');
		// On a phone each address is a card, and its fields have their names in sight.
		const label = row(page, 2).getByText('Protocol', { exact: true });
		if (width === 390) await expect(label).toBeInViewport();
		else await expect(label).not.toBeInViewport();
	});

test('a server that nobody changed goes back as it came', async ({ page }) => {
	const bodies = sent(page, 'PUT', '/enterprise-servers/101');
	await change(page);
	await expect(dialog(page)).not.toContainText('counts the days again');
	await check(page);
	await expect.poll(() => bodies.length).toBe(1);
	expect(bodies[0]).toEqual({
		dry: true,
		body: {
			name: 'Payroll',
			note: 'Ask the finance team before a change',
			entries: [
				{
					range: '198.18.100.20',
					protocol: 6,
					ports: [{ from: 8443, to: 8443 }],
					public: 'other',
					public_address: '203.0.113.80',
					public_port: 443
				},
				{
					range: '198.18.101.20',
					protocol: 6,
					ports: [
						{ from: 443, to: 443 },
						{ from: 8000, to: 8100 }
					],
					public: 'no'
				}
			]
		}
	});
});

test('Add, with each kind of Public, asks what it does and then saves', async ({ page }) => {
	const bodies = sent(page, 'POST', '/enterprise-servers');
	await open(page, '/enterprise-servers');
	await page.getByRole('button', { name: 'Add a server' }).click();
	const form = dialog(page);
	await expect(form).toContainText('counts the days again that still have flow records');
	await form.getByLabel('Name').fill(' Citizen portal ');
	// A server begins with all ports, and only a protocol that has ports offers some.
	const ports = row(page, 1).getByLabel('Ports');
	await expect(ports).toBeDisabled();
	await row(page, 1).getByLabel('Protocol').selectOption('ICMP (IPv4)');
	await expect(ports).toBeDisabled();
	await row(page, 1).getByLabel('Protocol').selectOption('TCP');
	await address(row(page, 1)).fill('198.18.100.30');
	await ports.fill('443, 8000-8100');
	await form.getByRole('button', { name: 'Add an address' }).click();
	await expect(address(row(page, 2))).toBeFocused();
	await address(row(page, 2)).fill('2001:db8:d001:1::a');
	await row(page, 2).getByLabel('Reached from the Internet').selectOption('At this address');
	await form.getByRole('button', { name: 'Add an address' }).click();
	await address(row(page, 3)).fill('198.18.100.31');
	await expect(row(page, 3).getByLabel('Public address')).toHaveCount(0);
	await row(page, 3).getByLabel('Reached from the Internet').selectOption('At another address');
	await row(page, 3).getByLabel('Public address').fill('203.0.113.81');
	await row(page, 3).getByLabel('Protocol').selectOption('TCP'); // flo refuses any protocol here
	await accessible(page);
	await check(page);
	await expect(form.getByRole('region', { name: 'What it would do' })).toBeVisible();
	const entries: Input['entries'] = [
		{
			range: '198.18.100.30',
			protocol: 6,
			ports: [
				{ from: 443, to: 443 },
				{ from: 8000, to: 8100 }
			],
			public: 'no'
		},
		{ range: '2001:db8:d001:1::a', protocol: 0, ports: [], public: 'same' },
		{
			range: '198.18.100.31',
			protocol: 6,
			ports: [],
			public: 'other',
			public_address: '203.0.113.81',
			public_port: 0
		}
	];
	expect(bodies[0]).toMatchObject({ dry: true, body: { name: 'Citizen portal', entries } });
	// A row that goes is another change: flo asks again, and does not save what nobody has read.
	await form.getByRole('button', { name: 'Remove 2001:db8:d001:1::a' }).click();
	await expect(form.getByRole('button', { name: 'Save' })).toHaveCount(0);
	await check(page);
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);
	expect(bodies.at(-1)).toMatchObject({ dry: false, body: { entries: [entries[0], entries[2]] } });
	await expect(page.getByText('Citizen portal is saved.')).toBeVisible();
});

test('two people who change one server: the second one is told, and nothing is lost', async ({
	page
}) => {
	await change(page);
	await dialog(page).getByLabel('Name').fill('Payroll 2');
	await says(
		page,
		'/enterprise-servers/101?*',
		{
			code: 'conflict',
			title: 'Example Operator changed Payroll in the meantime.',
			next: 'Load it again, then make your change.'
		},
		409
	);
	await check(page);
	await expect(dialog(page).getByRole('alert').last()).toContainText(
		'Example Operator changed Payroll in the meantime. Load it again, then make your change.'
	);
	await expect(dialog(page).getByLabel('Name')).toHaveValue('Payroll 2');
});

test('where an address passes without NAT, "At this address" is offered first and never chosen', async ({
	page
}) => {
	await facts(page, '/explain/address/*', { scope: 'registered-no-nat' });
	await open(page, '/enterprise-servers');
	await page.getByRole('button', { name: 'Add a server' }).click();
	const reached = row(page, 1).getByLabel('Reached from the Internet');
	const options = () => reached.locator('option').allTextContents();
	expect(await options()).toEqual(['No', 'At this address', 'At another address']);
	await address(row(page, 1)).fill('2001:db8:d001:1::a');
	await address(row(page, 1)).press('Tab');
	await expect(row(page, 1)).toContainText('passes the firewall without NAT');
	expect(await options()).toEqual(['At this address', 'No', 'At another address']);
	await expect(reached).toHaveValue('no');
});

test('a server that something uses names it, and stays', async ({ page }) => {
	await changes<Schema['EnterpriseServerList']>(page, '/enterprise-servers?*', () => undefined);
	await says(
		page,
		'/enterprise-servers/103?*',
		{
			code: 'in_use',
			title: 'Something uses File server S27.',
			next: 'Take it out first.',
			used_by: [{ kind: 'dashboard', id: '100', name: 'Network today' }]
		},
		409
	);
	await open(page, '/enterprise-servers');
	await page.getByRole('button', { name: 'Delete File server S27' }).click();
	await dialog(page).getByRole('button', { name: 'Delete' }).click();
	await expect(dialog(page).getByRole('link', { name: 'Network today' })).toBeVisible();
});
