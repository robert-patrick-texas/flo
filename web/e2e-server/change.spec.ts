/** What people change on a real flo: a file goes in, a chart joins a dashboard, a rule watches it, and a link shows it to others. */
import { expect, test } from '@playwright/test';
import { HOUR, panel, signIn, watch } from './open.ts';

test('a CSV file goes to its plan, and a yes puts it in force', async ({ page }) => {
	const { wrong, quiet } = watch(page);
	await signIn(page, '/admin/imports?kind=labels');
	await page.locator('input[type=file]').setInputFiles({
		name: 'labels.csv',
		mimeType: 'text/csv',
		buffer: Buffer.from('label,range\nBackup servers,198.19.5.0/28\n')
	});
	await page.getByRole('button', { name: 'Check the file' }).click();
	await expect(page).toHaveURL(/\/admin\/imports\/\d+$/);
	await expect(page.getByRole('region', { name: 'Changes' })).toContainText('Backup servers');
	await page.getByRole('button', { name: 'Apply this import' }).click();
	await expect(page.getByText(/applied/i).first()).toBeVisible();
	await page.goto('/labels');
	await expect(page.locator('main')).toContainText('Backup servers');
	await quiet();
	expect(wrong).toEqual([]);
});

test('a chart joins a dashboard of an operator, and a rule watches its traffic', async ({
	page
}) => {
	const { wrong, quiet } = watch(page);
	await signIn(page, '/explore?' + HOUR, 'operator');
	await panel(page, 'Busiest sites').getByRole('button', { name: /^Menu/ }).click();
	await page.getByRole('button', { name: 'Make an alert' }).click();
	const rule = page.getByRole('dialog', { name: 'Add a rule' });
	await rule.getByLabel('Name').fill('All sites are busy');
	await rule.getByLabel('Over, Mbps').fill('500');
	const add = rule.getByRole('button', { name: 'Add the rule' });
	await add.click();
	// The flows of this server have ended, so nobody can say what the rule finds now. The form says so, and a second press keeps it.
	await expect(rule.getByRole('status')).toContainText('Flows are missing in the last minutes');
	await expect(rule).toBeVisible();
	await add.click();
	await expect(rule).toBeHidden();
	await expect(page.locator('main')).toContainText('All sites are busy');

	await page.goto('/explore?' + HOUR);
	await panel(page, 'Busiest sites').getByRole('button', { name: /^Menu/ }).click();
	await page.getByRole('button', { name: 'Add to dashboard' }).click();
	const form = page.getByRole('dialog', { name: 'Add to dashboard' });
	await form.getByLabel('Name of the new one').fill('Night shift');
	await form.getByRole('button', { name: 'Add' }).click();
	await page.getByRole('link', { name: 'Open it' }).click();
	await expect(panel(page, 'Busiest sites')).toBeVisible();
	await quiet();
	expect(wrong).toEqual([]);
});
