import { readFileSync } from 'node:fs';
import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { offered, serverRefused, WITH_SERVERS } from './byserver.ts';

const by = (...group_by: string[]) => ({ group_by });
const chosen = (...fields: string[]): Schema['Term'][] =>
	fields.map((field) => ({ field, values: ['101'] }));

test('flo counts by server beside a few fields only', () => {
	expect(serverRefused(by('near.site', 'near.host'))).toBe(false);
	expect(serverRefused(by('near.server'))).toBe(false);
	for (const f of ['near.site', 'far.site', 'app', 'initiator', 'hour'])
		expect(serverRefused(by('near.server', f)), f).toBe(false);
	for (const f of ['near.host', 'service', 'near.label', 'router', 'far.server'])
		expect(serverRefused(by('near.server', f)), f).toBe(true);
	expect(serverRefused({ ...by('near.server'), measure: 'hosts' })).toBe(true);
	expect(serverRefused({ ...by('near.server'), selection: chosen('site', 'far.region') })).toBe(
		false
	);
	for (const f of ['host', 'label', 'router', 'far.organization'])
		expect(serverRefused({ ...by('near.server'), selection: chosen(f) }), f).toBe(true);
});

test('a page offers the server only where the API takes it', () => {
	const ids = (asks: Parameters<typeof offered>[1]): string[] =>
		offered(WITH_SERVERS, asks).map((f) => f.id);
	const all = ids({});
	expect(all).toContain('near.server');
	expect(all[all.indexOf('near.server') - 1]).toBe('near.host');
	expect(ids(by('near.host'))).not.toContain('near.server');
	expect(ids(by('near.server'))).toEqual(['app', 'near.site', 'far.site', 'initiator']);
	expect(ids({ selection: chosen('host') })).toEqual(all.filter((f) => !f.endsWith('.server')));
});

test('the rule is that of the API', () => {
	const go = readFileSync(new URL('../../../../internal/model/check.go', import.meta.url), 'utf8');
	const list = (name: string): string[] =>
		[...(new RegExp(`${name} += .*?\\{(.*?)\\}`).exec(go)?.[1] ?? '').matchAll(/"(\w+)"/g)].map(
			(m) => m[1]!
		);
	const beside = list('serverBeside');
	expect(beside.length).toBeGreaterThan(3);
	for (const f of beside) {
		expect(serverRefused(by('near.server', f)), f).toBe(false);
		expect(serverRefused({ ...by('near.server'), selection: chosen(f) }), f).toBe(false);
	}
	for (const f of list('serverTerms'))
		expect(serverRefused({ ...by('near.server'), selection: chosen(f) }), f).toBe(false);
});
