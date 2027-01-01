/** Made-up answers for the page Path. */
import type { Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { changes, untilTheEnd } from './open.ts';

export type Schema = components['schemas'];
export type Path = Schema['PathAnswer'];
export type Gateways = Schema['PathGateways'];
export const BOTH = '/insight/path?is=site:101&is=far.site:201';
export const ref = (kind: string, id: string, name: string): Schema['Ref'] => ({ kind, id, name });
export const hop = (
	id: string,
	router: string,
	site: string,
	more: Partial<Schema['Hop']> = {}
) => ({
	router: ref('router', id, router),
	site: ref('site', '101', site),
	in_interface: ref('interface', '501', 'Te0/0/1'),
	out_interface: ref('interface', '502', 'Te0/0/0'),
	bytes: 6_000_000,
	share: 1,
	sure: true,
	beside: false,
	only: false,
	little: false,
	...more
});
export const r1 = hop('1', 's01-wan-r01', 'S01');
export const r2 = hop('2', 's02-wan-r01', 'S02', {
	bytes: 3_000_000,
	share: 0.5,
	sure: false,
	only: true
});
export const hub = hop('3', 'dc1-hub-r01', 'DC1');
export const twoWays = (p: Path): void => {
	p.out = { hops: [r1, r2, hub], inferred: 'From next hops and the addresses of interfaces.' };
	p.in = { hops: [hub, r1], inferred: 'From next hops and the addresses of interfaces.' };
	p.differ = true;
	p.by_gateway = false;
	p.settles_seconds = 900;
	p.changes = [
		{
			at: '2026-12-26T14:20:00Z',
			direction: 'out',
			from: [r1.router, hub.router],
			to: [r1.router, r2.router, hub.router]
		}
	];
};
export const far = hop('5', 'dc2-inside-r01', 'DC2');
const mute = hop('6', 'dc1-hub-r02', 'DC1');
export const gate = (id: string, name: string, share: number, ...hops: Schema['Hop'][]) => ({
	gateway: ref('site', id, name),
	bytes: share * 6_000_000,
	share,
	hops: hops.map((h) => ({ ...h, bytes: share * 6_000_000 }))
});
/** The traffic passes several gateways, both ways. */
export const several = (p: Path): void => {
	twoWays(p);
	p.by_gateway = true;
	const part = (h: Schema['Hop'], share: number) => ({ ...h, share, bytes: share * 6_000_000 });
	p.out.hops = [
		r1,
		part(hub, 0.5),
		part({ ...far, beside: true, only: true }, 0.4),
		part({ ...mute, beside: true }, 0.1)
	];
	p.in.hops = [part(hub, 0.7), part({ ...far, beside: true }, 0.3), r1];
};
export const divided = (g: Gateways): void => {
	g.out = [
		gate('201', 'DC1', 0.5, r1, hub),
		gate('202', 'DC2', 0.4, r1, far),
		gate('0', 'Not seen', 0.1, r1, mute)
	];
	g.in = [gate('201', 'DC1', 0.7, hub, r1), gate('202', 'DC2', 0.3, far, r1)];
};
/** Something that a test lets happen when it wants. */
export function held() {
	let go = (): void => undefined;
	const until = new Promise<void>((done) => (go = done));
	return { until, go: () => go() };
}
/** Changes the answers about a path on their way, and gives the questions. */
export async function paths(page: Page, change: (p: Path) => void): Promise<Schema['PathQuery'][]> {
	const asked: Schema['PathQuery'][] = [];
	await changes<Path>(page, '/path', (json, r) => {
		asked.push(r.postDataJSON() as Schema['PathQuery']);
		change(json);
	});
	return asked;
}
/** Answers the second question, when `may` lets it, and gives the questions. */
export async function second(
	page: Page,
	change: (g: Gateways) => void = divided,
	may: (n: number) => Promise<void> | undefined = () => undefined
): Promise<Schema['PathQuery'][]> {
	const asked: Schema['PathQuery'][] = [];
	await page.route(
		'**/api/v1/path/gateways',
		untilTheEnd(async (route) => {
			await may(asked.push(route.request().postDataJSON() as Schema['PathQuery']));
			const response = await route.fetch();
			const json = (await response.json()) as Gateways;
			change(json);
			await route.fulfill({ response, json });
		})
	);
	return asked;
}
