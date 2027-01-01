import { describe, expect, it } from 'vitest';
import type { Answer } from '../ask/ask.ts';
import { gatesOf, ofGates, unseen } from './ways.ts';
import { answer } from './waysMade.ts';

describe('the gateways', () => {
	it('have their sites and hosts, and what was not seen is no gateway', () => {
		const all = answer(
			[
				['', '201', 990, 500],
				['', '0', 10, 1]
			],
			['gateway']
		);
		const sites = answer([
			['101', '201', 5, 5],
			['114', '201', 5, 5],
			['114', '0', 1, 0]
		]);
		const hosts = answer([['', '201', 7, 9]], ['gateway']);
		expect(gatesOf(all)).toMatchObject([{ name: 'DC1', sites: undefined, hosts: undefined }]);
		expect(gatesOf(all, sites, hosts)).toMatchObject([{ out: 990, in: 500, sites: 2, hosts: 9 }]);
		expect(unseen(all)).toEqual({ out: 10, in: 0 });
	});
	it('say at least, and not nothing, where an answer leaves some out', () => {
		const all = answer(
			[
				['', '201', 9, 9],
				['', '202', 5, 5]
			],
			['gateway']
		);
		const cut = (a: Answer): Answer => ({ ...a, rest: { ...a.rest, count: 7 } });
		const sites = answer([['101', '201', 5, 5]]);
		const hosts = answer([['', '201', 7, 9]], ['gateway']);
		const cells = (a: Answer, b: Answer) =>
			ofGates(gatesOf(all, a, b)).rows.map((r) => r.cells.slice(3, 5));
		expect(cells(sites, hosts)).toEqual([
			[1, 9],
			[0, 0]
		]);
		expect(cells(cut(sites), cut(hosts))).toEqual([
			['at least 1', 9],
			[null, null]
		]);
	});
});
