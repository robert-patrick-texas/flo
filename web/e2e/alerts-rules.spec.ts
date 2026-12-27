/** The rules of the alerts page, and their form. */
import { expect, test } from '@playwright/test';
import { network, rule, type Schema } from './alerts.ts';
import { accessible, open } from './open.ts';

test('an operator adds a rule about the selection, and a mistake stands at its field', async ({
	page
}) => {
	const sent = await network(page);
	await open(page, '/alerts?view=rules&is=site:114', { scene: 'role=operator' });
	await page.getByRole('button', { name: 'Add a rule' }).click();
	const form = page.getByRole('dialog', { name: 'Add a rule' });
	await expect(form.getByRole('button', { name: /Site S14.*remove/ })).toBeVisible();
	await form.getByLabel('Name').fill('S14 is busy');
	await form.getByLabel('Over, Mbps').fill('many');
	await form.getByRole('button', { name: 'Add the rule' }).click();
	await expect(form.getByText('is not a number')).toBeVisible();
	await accessible(page);
	await form.getByLabel('Over, Mbps').fill('500');
	await form.getByLabel('Which traffic').fill('app:backup');
	await page.screenshot({ path: 'test-results/alerts-form.png' });
	await form.getByRole('button', { name: 'Add the rule' }).click();
	await expect(form).toBeHidden();
	expect(sent).toEqual([
		{
			name: 'S14 is busy',
			kind: 'traffic',
			severity: 'warning',
			enabled: true,
			content: {
				focus: {
					time: { last: '1h' },
					direction: 'both',
					selection: [{ field: 'site', op: 'is', values: ['114'] }],
					search: 'app:backup'
				},
				measure: 'bits_per_second',
				over: 5e8,
				for_minutes: 5
			}
		}
	]);
});

test('the menu of a chart leads to the form with its traffic, once', async ({ page }) => {
	await network(page);
	await open(page, '/alerts?view=rules&new=traffic&is=site:114&dir=in');
	const form = page.getByRole('dialog', { name: 'Add a rule' });
	await expect(form.getByLabel('Kind')).toHaveValue('traffic');
	await expect(form.getByLabel('Direction')).toHaveValue('in');
	await expect(form.getByRole('button', { name: /Site S14.*remove/ })).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(form).toBeHidden();
	await expect(page).not.toHaveURL(/new=/);
});

test('each kind of rule has its own fields', async ({ page }) => {
	const sent = await network(page);
	await open(page, '/alerts?view=rules', { width: 390 });
	await page.getByRole('button', { name: 'Add a rule' }).click();
	const form = page.getByRole('dialog', { name: 'Add a rule' });
	for (const kind of ['router', 'circuit', 'traffic', 'unusual', 'contact', 'fan-out']) {
		await form.getByLabel('Kind').selectOption(kind);
		await accessible(page);
	}
	await form.getByLabel('Kind').selectOption('circuit');
	const circuits = form.getByRole('group', { name: 'Circuits' }).first();
	await circuits.getByRole('button', { name: 'Chosen' }).click();
	await expect(circuits).toContainText('so the rule is about all of them');
	const find = circuits.getByRole('combobox', { name: 'Find a circuit' });
	await find.fill('S01');
	await find.press('Enter');
	await expect(circuits.getByRole('option', { selected: true })).toHaveCount(1);
	await accessible(page);
	await circuits.getByRole('button', { name: /, remove$/ }).click();
	await expect(circuits.getByRole('option', { selected: true })).toHaveCount(0);
	await circuits.getByRole('option').first().click();
	await expect(circuits.getByRole('button', { name: 'Chosen: 1' })).toBeVisible();
	await form.getByLabel('Name').fill('Main circuits');
	await form.getByRole('button', { name: 'Add the rule' }).click();
	await expect(form).toBeHidden();
	expect((sent[0] as Schema['AlertRuleInput']).content.circuits).toHaveLength(1);
});

test('a rule that opens many alerts is saved with the second press', async ({ page }) => {
	const many = '87 things are wrong now by this rule, and each one is an alert.';
	const sent = await network(page, [], [], [many]);
	await open(page, '/alerts?view=rules');
	await page.getByRole('button', { name: 'Add a rule' }).click();
	const form = page.getByRole('dialog', { name: 'Add a rule' });
	await form.getByLabel('Kind').selectOption('fan-out');
	await form.getByLabel('Name').fill('Scans');
	await form.getByLabel('Other hosts in an hour').fill('5');
	await form.getByRole('button', { name: 'Add the rule' }).click();
	await expect(form.getByRole('status')).toContainText(many);
	expect(sent).toHaveLength(0);
	await accessible(page);
	await form.getByRole('button', { name: 'Add the rule' }).click();
	await expect(form).toBeHidden();
	expect(sent).toHaveLength(1);
});

test('a switch changes nothing but whether the rule is on', async ({ page }) => {
	const content = { measure: 'bytes', over: 5e8, for_minutes: 5 } as const;
	const sent = await network(page, [], [rule(101, { kind: 'traffic', content })]);
	await open(page, '/alerts?view=rules');
	await page.getByRole('switch', { name: 'Circuit nearly full' }).click();
	await expect.poll(() => sent.length).toBe(1);
	expect(sent[0]).toEqual({
		name: 'Circuit nearly full',
		kind: 'traffic',
		severity: 'warning',
		content,
		enabled: false
	});
});

test('a switch turns a rule off, and an admin deletes it in two steps', async ({ page }) => {
	const sent = await network(page);
	await open(page, '/alerts?view=rules');
	await page.screenshot({ path: 'test-results/alerts-rules.png', fullPage: true });
	await page.getByRole('switch', { name: 'Circuit nearly full' }).click();
	await expect.poll(() => sent.length).toBe(1);
	expect(sent[0]).toMatchObject({ enabled: false, content: { percent: 90, circuits: [801] } });
	await page.getByRole('button', { name: /^Circuit nearly full ?, change$/ }).click();
	const form = page.getByRole('dialog', { name: 'Change a rule' });
	await expect(form.getByRole('button', { name: /remove$/ })).not.toContainText('number');
	await form.getByRole('button', { name: 'Delete' }).click();
	await form.getByRole('button', { name: 'Yes, delete it for good' }).click();
	await expect.poll(() => sent.at(-1)).toBe('deleted');
});

test('the menu of every chart has "Make an alert"', async ({ page }) => {
	await network(page);
	await open(page, '/parts');
	await page
		.getByRole('button', { name: /^Menu: / })
		.first()
		.click();
	await page.getByRole('button', { name: 'Make an alert' }).click();
	await expect(page).toHaveURL(/\/alerts\?.*new=traffic/);
	// Nothing is selected, and the rule is about traffic all the same.
	await expect(page.getByRole('dialog', { name: 'Add a rule' }).getByLabel('Kind')).toHaveValue(
		'traffic'
	);
});
