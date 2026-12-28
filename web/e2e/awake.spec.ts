/** The screen stays on while a dashboard is on it, and may sleep on every other page. */
import { expect, test, type Page } from '@playwright/test';
import { headline, open } from './open.ts';

declare global {
	interface Window {
		locks: Set<object>;
		see: (there: boolean) => void;
	}
}

/** A browser that counts its locks. As a real one does, it takes them back when nobody can see the page. */
async function counted(page: Page): Promise<void> {
	await page.addInitScript(() => {
		window.locks = new Set();
		const request = async (type: string): Promise<object> => {
			const lock = {
				type,
				released: false,
				release: async (): Promise<void> => {
					lock.released = true;
					window.locks.delete(lock);
				}
			};
			window.locks.add(lock);
			return lock;
		};
		Object.defineProperty(navigator, 'wakeLock', { value: { request } });
		window.see = (there) => {
			Object.defineProperty(document, 'hidden', { value: !there, configurable: true });
			if (!there) for (const lock of window.locks) void (lock as WakeLockSentinel).release();
			document.dispatchEvent(new Event('visibilitychange'));
		};
	});
}
const locks = (page: Page) => expect.poll(() => page.evaluate(() => window.locks.size));

test('a dashboard keeps the screen on, and the list of them does not', async ({ page }) => {
	await counted(page);
	await open(page, '/dashboards/100');
	await expect(headline(page)).toBeVisible();
	await locks(page).toBe(1);
	await page.evaluate(() => window.see(false));
	await locks(page).toBe(0);
	await page.evaluate(() => window.see(true));
	await locks(page).toBe(1);
	await page.getByRole('navigation').getByRole('link', { name: 'Dashboards' }).first().click();
	await expect(page).toHaveURL(/\/dashboards(\?|$)/);
	await locks(page).toBe(0);
});

test('a wall keeps the screen on', async ({ page }) => {
	await counted(page);
	await open(page, '/wall/100');
	await locks(page).toBe(1);
});

test('a dashboard works in a browser that gives no lock', async ({ page }) => {
	await page.addInitScript(() => {
		const request = () => Promise.reject(new DOMException('no', 'NotAllowedError'));
		Object.defineProperty(navigator, 'wakeLock', { value: { request } });
	});
	await open(page, '/dashboards/100'); // a promise that nobody catches would end this test
	await expect(headline(page)).toBeVisible();
});
