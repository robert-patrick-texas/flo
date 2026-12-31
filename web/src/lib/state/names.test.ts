import { readFileSync } from 'node:fs';
import { expect, test, vi } from 'vitest';
import { api } from '../api/client.ts';
import { chipText, forgetNames, learn, learnFrom, nameOf, need } from './names.svelte.ts';

test('a chip says its field, its end and its values in words', () => {
	learn('site', '101', 'S01 Alabama');
	learn('site', '102', 'S02 Arizona');
	expect(chipText({ field: 'site', values: ['101'] })).toEqual({
		kind: 'Site',
		value: 'S01 Alabama'
	});
	expect(chipText({ field: 'far.site', op: 'not', values: ['101', '102'] })).toEqual({
		kind: 'Site, other end',
		value: 'not S01 Alabama or S02 Arizona'
	});
	expect(chipText({ field: 'site', values: ['101', '102', '103', '104'] }).value).toBe(
		'S01 Alabama, S02 Arizona and 2 more'
	);
	expect(chipText({ field: 'bytes', op: 'over', values: ['1000000000'] })).toEqual({
		kind: 'Size',
		value: 'over 1.00 GB'
	});
	expect(chipText({ field: 'initiator', values: ['far'] }).value).toBe('at the other end');
	learn('server', '12', 'Payroll');
	expect(chipText({ field: 'far.server', values: ['12'] })).toEqual({
		kind: 'Server, other end',
		value: 'Payroll'
	});
	expect(nameOf('app', '1')).toBe('Unclassified');
	expect(nameOf('router', '301')).toBe('number 301');
});

test('a protocol has the name that the search box of the API knows', () => {
	const file = new URL('../../../../internal/query/wellknown.go', import.meta.url);
	const list = /var protocols = map\[uint8\]string\{(.*)\}/.exec(readFileSync(file, 'utf8'))?.[1];
	const names = [...(list ?? '').matchAll(/(\d+): "([^"]+)"/g)];
	expect(names.length).toBeGreaterThan(10);
	for (const [, id = '', name] of names) expect(nameOf('protocol', id)).toBe(name);
	expect(chipText({ field: 'protocol', values: ['47'] })).toEqual({
		kind: 'Protocol',
		value: 'GRE'
	});
	expect(nameOf('protocol', '253')).toBe('253');
});

test('each name is asked once, and one that every network has is not asked', async () => {
	const get = vi.spyOn(api, 'GET').mockResolvedValue({
		data: { name: 's01-wan-r01' },
		response: new Response(null, { status: 200 })
	} as never);
	const terms = [
		{ field: 'router', values: ['301'] },
		{ field: 'app', values: ['1'] },
		{ field: 'port', values: ['445'] }
	];
	need(terms);
	need(terms);
	await vi.waitFor(() => expect(nameOf('router', '301')).toBe('s01-wan-r01'));
	expect(get).toHaveBeenCalledTimes(1);
});

test('the list of names has a limit', () => {
	for (let i = 0; i < 2100; i++) learn('host', String(i), `h${i}`);
	expect(nameOf('host', '2099')).toBe('h2099');
	expect(nameOf('host', '0')).toBe('0');
});

test('a name that failed once is asked again', async () => {
	const get = vi
		.spyOn(api, 'GET')
		.mockReset()
		.mockResolvedValueOnce({ error: {}, response: new Response(null, { status: 503 }) } as never)
		.mockResolvedValue({
			data: { name: 's02-wan-r01' },
			response: new Response(null, { status: 200 })
		} as never);
	const terms = [{ field: 'router', values: ['302'] }];
	need(terms);
	await new Promise((done) => setTimeout(done));
	expect(nameOf('router', '302')).toBe('number 302');
	need(terms);
	await vi.waitFor(() => expect(nameOf('router', '302')).toBe('s02-wan-r01'));
	expect(get).toHaveBeenCalledTimes(2);
	forgetNames();
	expect(nameOf('router', '302')).toBe('number 302');
});

test('the answer of a search names what it found', () => {
	forgetNames();
	learnFrom({ field: 'label', values: ['105'] }, 'Label Contractors');
	learnFrom({ field: 'far.site', values: ['101'] }, 'Far site S01');
	learnFrom({ field: 'site', values: ['102', '103'] }, 'Site S02 or S03');
	expect(nameOf('label', '105')).toBe('Contractors');
	expect(nameOf('site', '101')).toBe('number 101');
	expect(nameOf('site', '102')).toBe('number 102');
});
