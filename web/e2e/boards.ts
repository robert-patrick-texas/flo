/** An API that remembers the dashboards that it was sent. The mock API forgets each change. */
import type { Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';

type Dashboard = components['schemas']['Dashboard'];
type Input = components['schemas']['DashboardInput'];
interface Store {
	boards: Dashboard[];
	saved: { method: string; revision: string | null; body: Input }[];
	history: components['schemas']['Saved'][];
	/** The list waits for this. */
	slow?: Promise<void>;
}
export const text = (id: string, title: string, width = 6): Input['content']['panels'][number] => ({
	id,
	title,
	visual: 'text',
	text: `About ${title}`,
	width,
	height: 2
});
const ranking: Input['content']['panels'][number] = {
	id: 'p3',
	title: 'Sites',
	visual: 'bars',
	width: 6,
	height: 4,
	query: {
		view: 'counted',
		kind: 'ranking',
		measure: 'bits_per_second',
		group_by: ['near.site'],
		time: { last: '24h' }
	}
};
export const board = (more: Partial<Dashboard> = {}): Dashboard => ({
	id: 200,
	name: 'Night shift',
	shared: true,
	enabled: true,
	content: {
		focus: { time: { last: '6h' } },
		panels: [text('p1', 'First'), text('p2', 'Second'), ranking]
	},
	created_at: '2026-12-01T14:00:00Z',
	updated_at: '2026-12-20T14:00:00Z',
	updated_by: 'Example Operator',
	revision: 3,
	owner: 'Example Admin',
	mine: true,
	builtin: false,
	...more
});

/** Answers for one dashboard as flo-api does: with a revision that grows, and 409 for an old one. */
export async function remember(page: Page, first = board()): Promise<Store> {
	const store: Store = { boards: [first], saved: [], history: [] };
	await page.route(/\/api\/v1\/(dashboards|history\/dashboard)(\/\d+)?(\?.*)?$/, async (route) => {
		const r = route.request();
		const url = new URL(r.url());
		const id = Number(/\/(\d+)$/.exec(url.pathname)?.[1] ?? 0);
		const at = store.boards.findIndex((b) => b.id === id);
		const old = store.boards[at];
		if (url.pathname.includes('/history/'))
			return route.fulfill({ json: { items: store.history, total: store.history.length } });
		if (r.method() === 'GET' && id === 0) {
			await store.slow;
			const response = await route.fetch();
			const list = (await response.json()) as { items: Dashboard[]; total: number };
			return route.fulfill({
				json: { items: [...store.boards, ...list.items], total: list.total + 1 }
			});
		}
		if (!old && id !== 0) return route.fallback();
		if (r.method() === 'GET') return route.fulfill({ json: old });
		const revision = url.searchParams.get('revision');
		if (old && revision !== String(old.revision))
			return route.fulfill({
				status: 409,
				contentType: 'application/problem+json',
				json: {
					code: 'conflict',
					status: 409,
					title: 'Someone changed this dashboard.',
					next: 'Open it again.'
				}
			});
		if (r.method() === 'DELETE') {
			store.boards.splice(at, 1);
			return route.fulfill({ status: 204 });
		}
		const body = r.postDataJSON() as Input;
		store.saved.push({ method: r.method(), revision, body });
		const now = { ...(old ?? board({ id: 201, revision: 0 })), ...body };
		now.revision++;
		if (old) store.boards[at] = now;
		else store.boards.push(now);
		return route.fulfill({ status: old ? 200 : 201, json: now });
	});
	return store;
}
export const order = (page: Page): Promise<string[]> =>
	page
		.locator('[data-panel]')
		.evaluateAll((all) => all.map((e) => (e as HTMLElement).dataset['panel'] ?? ''));
export const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
