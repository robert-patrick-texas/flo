import { beforeAll, expect, test, vi } from 'vitest';
import type { Schema } from '../api/client.ts';
import type { Alert } from './alerts.ts';

vi.mock('$app/state', () => ({
	page: { url: new URL('http://127.0.0.1/explore?is=app:104'), state: {} }
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
let alerts: typeof import('./alerts.ts');
beforeAll(async () => {
	alerts = await import('./alerts.ts');
});

const now = Date.parse('2026-12-26T15:00:40Z');
const some = (more: object): Alert =>
	({
		page: '/explore',
		severity: 'warning',
		opened_at: '2026-12-26T14:53:00Z',
		focus: {
			selection: [{ field: 'circuit', values: ['814'] }],
			time: { from: '2026-12-26T13:50:00Z' }
		},
		...more
	}) as unknown as Alert;

test('the chart of an open alert follows the clock, and that of an ended one has an end', () => {
	expect(alerts.chartOf(some({}), now)).toMatch(/^\/explore\?is=circuit%3A814&t=71m$/);
	const old = some({ focus: { time: { from: '2026-12-01T00:00:00Z' } } });
	expect(alerts.chartOf(old, now)).toBe('/explore?t=616h');
	const ended = some({
		focus: { time: { from: '2026-12-26T13:50:00Z', to: '2026-12-26T14:20:00Z' } }
	});
	expect(alerts.chartOf(ended, now)).toBe('/explore?t=20261226T1350%2F20261226T1420');
	expect(alerts.chartOf(some({ page: '//example' }), now)).toMatch(/^\/explore/);
});

test('a time is never longer than it was', () => {
	expect(alerts.lasted(some({}), now)).toBe('7 minutes');
	expect(alerts.lasted(some({ opened_at: '2026-12-26T15:00:00Z' }), now)).toBe(
		'less than a minute'
	);
	expect(alerts.lasted(some({ closed_at: '2026-12-26T14:54:30Z' }), now)).toBe('1 minute');
});

test('the headline is an answer', () => {
	const bad = some({ severity: 'critical' });
	const all = { on: 3, blind: 0 };
	expect(alerts.headline([], 0, all, true)).toBe('Nothing is wrong now');
	expect(alerts.headline([some({})], 1, all, true)).toBe('One thing is wrong now');
	expect(alerts.headline([bad], 1, all, true)).toBe('One thing is wrong now, and it is critical');
	expect(alerts.headline([bad, some({})], 2, all, true)).toBe('2 things are wrong now, 1 critical');
	expect(alerts.headline([bad, bad], 2, undefined, false)).toBe(
		'2 things are wrong now, all critical'
	);
});

test('no alert is good news only when somebody looks at everything', () => {
	for (const rules of [undefined, { on: 0, blind: 0 }, { on: 3, blind: 1 }, { on: 3, blind: 3 }]) {
		expect(alerts.headline([], 0, rules, true)).toBe('No alert is open');
		expect(alerts.calm(rules, true)).not.toMatch(/flo looked at every rule/);
	}
	expect(alerts.calm({ on: 3, blind: 1 }, true)).toMatch(/^flo cannot judge 1 of 3 rules now/);
	expect(alerts.calm({ on: 3, blind: 3 }, true)).toMatch(
		/does not know whether something is wrong/
	);
	expect(alerts.calm({ on: 3, blind: 0 }, true)).toMatch(/^flo looked at every rule/);
});

test('after 10 minutes without a look at the rules nobody checks, and without a rule there is nothing to check', () => {
	const status = (alert_rules_on: number, alerts_checked_seconds: number | null) =>
		({ alert_rules_on, alerts_checked_seconds }) as Schema['Status'];
	for (const [rules, seconds, unchecked] of [
		[3, 20, false],
		[3, 6 * 60, false], // a rule about many contacts has its turn every 5 minutes
		[3, 10 * 60, true],
		[0, null, false]
	] as const) {
		expect(alerts.unchecked(status(rules, seconds))).toBe(unchecked);
		expect(alerts.ruleless(status(rules, seconds))).toBe(rules === 0);
	}
	expect([alerts.unchecked(undefined), alerts.ruleless(undefined)]).toEqual([false, false]); // not known yet
});

test('who does not see every alert is never told that none is open', () => {
	for (const rules of [undefined, { on: 0, blind: 0 }, { on: 3, blind: 1 }, { on: 3, blind: 0 }]) {
		expect(alerts.headline([], 0, rules, false)).toBe('No open alert to show here');
		expect(alerts.calm(rules, false)).not.toMatch(/none has a cause|have no cause/);
	}
	expect(alerts.calm({ on: 3, blind: 0 }, false)).toMatch(/for operators and admins only/);
});

test('an alert from a chart has its traffic, and what was chosen in it', async () => {
	const { formFor } = await import('./add.ts');
	const { ACTIONS } = await import('../frame/actions.ts');
	expect(ACTIONS.map((a) => [a.name, a.role])).toEqual([['Make an alert', 'operator']]);
	const question = {
		view: 'counted',
		kind: 'series',
		selection: [{ field: 'site', op: 'is', values: ['114'] }],
		direction: 'in',
		time: { last: '1h' }
	} as const;
	const to = new URL(
		formFor({ title: 'x', question: structuredClone(question) as never }),
		'http://x'
	);
	expect(to.pathname).toBe('/alerts');
	expect(to.searchParams.getAll('is')).toEqual(['site:114', 'app:104']);
	expect([to.searchParams.get('dir'), to.searchParams.get('new')]).toEqual(['in', 'traffic']);
});
