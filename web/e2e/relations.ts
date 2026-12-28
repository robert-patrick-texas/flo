/** Made-up answers for the page Relationships. */
import type { Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { untilTheEnd } from './open.ts';

type Schema = components['schemas'];

/** Every site with every other one, as a network of 100 sites gives it. `quiet` has no rows, as after a silent router. */
export function sites(n: number, quiet?: string) {
	const key = (i: number): Schema['Key'] => ({
		id: String(101 + i),
		name: `S${String(i + 1).padStart(3, '0')}`
	});
	return (a: Schema['Answer'], q: Schema['Query']): void => {
		if (q.kind !== 'cross' || !q.group_by?.includes('src.site')) return;
		const all = Array.from({ length: n }, (_, i) => key(i));
		a.rows = all.flatMap((from, i) =>
			all.flatMap((to, k) =>
				from.id === quiet || (i * k) % 7 === 3
					? []
					: [{ key: [from, to], in: 0, out: 1e9 / (1 + i + k) ** 1.5 }]
			)
		);
		const sum = a.rows.reduce((s, r) => s + (r.out ?? 0), 0);
		a.total = { key: [], in: 0, out: sum };
		if (!quiet) return;
		const at = { kind: 'site', id: quiet, name: key(Number(quiet) - 101).name };
		a.info.seconds_in = a.info.seconds_out =
			(Date.parse(a.info.to) - Date.parse(a.info.from)) / 1000;
		a.info.coverage = {
			status: 'incomplete',
			share: 0.99,
			lost: 0,
			notes: [],
			silent: [
				{ router: { kind: 'router', id: '301', name: 'a-router' }, site: at, from: a.info.from }
			]
		};
	};
}

/** A made-up graph: each opened host has its own servers, and shares one with all others. */
export async function graphs(page: Page): Promise<Schema['GraphQuery'][]> {
	const asked: Schema['GraphQuery'][] = [];
	await page.route(
		'**/api/v1/relations/graph',
		untilTheEnd(async (route) => {
			const q = route.request().postDataJSON() as Schema['GraphQuery'];
			asked.push(q);
			const json = (await (await route.fetch()).json()) as Schema['Graph'];
			const nodes = new Map<string, Schema['GraphNode']>();
			const links: Schema['GraphLink'][] = [];
			const site = { kind: 'site', id: '101', name: 'S01' };
			for (const id of q.open)
				nodes.set(id, {
					id,
					name: `host-${id}`,
					site,
					role: 'client',
					open: true,
					more: 40,
					bytes: 5e9
				});
			q.open.forEach((id, i) => {
				for (let n = 0; n < (q.limit ?? 12); n++) {
					const to = n === 0 ? '198.51.100.1' : `198.51.100.${10 + i * 50 + n}`;
					if (!nodes.has(to))
						nodes.set(to, {
							id: to,
							name: `server-${to}`,
							site,
							role: 'server',
							open: false,
							more: 0,
							bytes: 1e9 / (n + 1)
						});
					if (to !== id)
						links.push({
							from: id,
							to,
							bytes: 1e9 / (n + 1),
							sent: 1e8 / (n + 1),
							received: 9e8 / (n + 1),
							category: { kind: 'category', id: '106', name: 'Backup' },
							slot: 1 + (n % 8),
							initiator: 'from'
						});
				}
				nodes.set(`rest/${id}`, {
					id: `rest/${id}`,
					name: '40 more',
					role: 'rest',
					open: false,
					more: 40,
					bytes: 3e8
				});
				links.push({
					from: id,
					to: `rest/${id}`,
					bytes: 3e8,
					sent: 3e8,
					received: 0,
					initiator: 'unknown'
				});
			});
			await route.fulfill({ json: { ...json, nodes: [...nodes.values()], links } });
		})
	);
	return asked;
}
