/** The list of servers under Definitions and the form of a server, as the tests find them. */
import { expect, type Locator, type Page } from '@playwright/test';
import { open } from './open.ts';

export const LIST = '/enterprise-servers?*';
export const rows = (page: Page) =>
	page.getByRole('region', { name: /^Servers: / }).locator('tbody tr');
export const group = (page: Page, name: string) =>
	page.getByRole('heading', { level: 3, name: new RegExp(`^${name}`) }).getByRole('button');

export const dialog = (page: Page) => page.getByRole('dialog');
export const row = (page: Page, n: number) =>
	dialog(page).getByRole('group', { name: `Address ${n}`, exact: true });
export const address = (of: Locator) => of.getByLabel('Address or range');
export const check = (page: Page) => dialog(page).getByRole('button', { name: 'Check' }).click();
/** As a browser does it when somebody pastes. */
export const paste = (field: Locator, text: string) =>
	field.evaluate((node, words) => {
		const clipboardData = new DataTransfer();
		clipboardData.setData('text', words);
		node.dispatchEvent(
			new ClipboardEvent('paste', { clipboardData, bubbles: true, cancelable: true })
		);
	}, text);
export async function change(page: Page, width = 1440, theme = 'light'): Promise<void> {
	await open(page, '/enterprise-servers', { width, theme });
	await page.getByRole('button', { name: 'Change Payroll' }).first().click();
	await expect(row(page, 2)).toBeVisible();
}
