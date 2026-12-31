import { expect, test } from 'vitest';
import {
	FEW,
	marking,
	readMarkings,
	readNames,
	readPorts,
	readProtocols,
	ruleWords,
	tidy
} from './rules.ts';

const name = (kind: string, id: number): string => `${kind} ${id}`;

test('markings by name and by number', () => {
	expect(readMarkings('EF, af41 cs3 10').values).toEqual([46, 34, 24, 10]);
	expect([46, 34, 24, 10, 0, 63].map(marking)).toEqual(['EF', 'AF41', 'CS3', 'AF11', 'DF', '63']);
	expect(readMarkings('EF AF51').mistake).toContain('AF51 is not a marking');
	expect(readMarkings('64').mistake).toBeDefined();
});

test('protocols and ports', () => {
	expect(readProtocols('tcp, UDP 47').values).toEqual([6, 17, 47]);
	expect(readProtocols('http').mistake).toContain('http is not a protocol');
	expect(readPorts('443, 3478 - 3481, 80-80').values).toEqual(['443', '3478-3481', '80']);
	for (const bad of ['70000', '20-10', '1-2-3', 'https'])
		expect(readPorts(bad).mistake, bad).toBeDefined();
	// A rule can test port 0: a router gives it for a part of a packet that has no ports.
	expect(readPorts('0').values).toEqual(['0']);
	expect(readPorts('443 0', 1).mistake).toContain('0 is not a port');
	expect(readNames('ms-teams, Cisco Webex,,').values).toEqual(['ms-teams', 'Cisco Webex']);
});

test('a rule in words, and an empty test is no test', () => {
	const rule = {
		dscp: [46, 34],
		protocols: [17],
		ports: ['3478-3481'],
		providers: [101],
		labels: []
	};
	expect(ruleWords(rule, name)).toBe('marked EF or AF41, UDP 3478-3481, in provider 101');
	expect(tidy(rule)).not.toHaveProperty('labels');
	expect(ruleWords({}, name)).toBe('');
	const six = { sites: [1, 2, 3, 4, 5, 6] };
	expect(ruleWords(six, name, FEW)).toContain('site 4 or 2 more');
	expect(ruleWords(six, name)).toContain('site 5 or site 6');
});
