/** The tests of a rule, as people type and read them. Categories and tags share them. */
import type { Schema } from '../api/client.ts';
import { nameOf } from '../state/names.svelte.ts';
import type { NameOf } from './facts.ts';

export type Rule = Schema['RuleTests'];

/** RFC 2474, 2597, 3246, 5865 and 8622. */
const DSCP: Record<string, number> = { DF: 0, LE: 1, VA: 44, EF: 46 };
for (let c = 1; c <= 7; c++) DSCP[`CS${c}`] = c * 8;
for (let c = 1; c <= 4; c++) for (let d = 1; d <= 3; d++) DSCP[`AF${c}${d}`] = c * 8 + d * 2;
const MARKING = new Map(Object.entries(DSCP).map(([name, n]) => [n, name]));

/** "EF". A value without a name is its number. */
export const marking = (n: number): string => MARKING.get(n) ?? String(n);
export const protocol = (n: number): string => nameOf('protocol', String(n));
const PROTOCOLS = new Map(Array.from({ length: 256 }, (_, n) => [protocol(n).toLowerCase(), n]));

export interface Parsed<T> {
	values: T[];
	mistake?: string;
}
const parts = (text: string): string[] => text.split(/[\s,;]+/).filter(Boolean);

function readEach<T>(text: string, one: (part: string) => T | undefined, what: string): Parsed<T> {
	const values: T[] = [];
	for (const part of parts(text)) {
		const value = one(part);
		if (value === undefined) return { values, mistake: `${part} is not ${what}.` };
		if (!values.includes(value)) values.push(value);
	}
	return { values };
}

const whole = (text: string, most: number): number | undefined =>
	/^\d{1,5}$/.test(text) && Number(text) <= most ? Number(text) : undefined;

export const readMarkings = (text: string): Parsed<number> =>
	readEach(
		text,
		(p) => DSCP[p.toUpperCase()] ?? (/^(CS0|BE)$/i.test(p) ? 0 : whole(p, 63)),
		'a marking, such as EF, AF41, CS3 or a number from 0 to 63'
	);

export const readProtocols = (text: string): Parsed<number> =>
	readEach(
		text,
		(p) => PROTOCOLS.get(p.toLowerCase()) ?? whole(p, 255),
		'a protocol, such as TCP, UDP or a number from 0 to 255'
	);

/** A rule can test port 0, and a server answers at none: then `least` is 1. */
export const readPorts = (text: string, least = 0): Parsed<string> =>
	readEach(
		text.replace(/\s*-\s*/g, '-'),
		(p) => {
			const [from = '', to = from, more] = p.split('-');
			const [a, b] = [whole(from, 65535), whole(to, 65535)];
			if (more !== undefined || a === undefined || b === undefined || a < least || b < a)
				return undefined;
			return a === b ? String(a) : `${a}-${b}`;
		},
		'a port, such as 443, or a range, such as 3478-3481'
	);

/** Names with commas between them: a name can have spaces. */
export const readNames = (text: string): Parsed<string> => ({
	values: [...new Set(text.split(',').map((s) => s.trim()))].filter(Boolean)
});

/** Without the tests that are empty: "no test" and "an empty list" are the same rule. */
export const tidy = <R extends object>(rule: R): R =>
	Object.fromEntries(
		Object.entries(rule).filter(([, v]) => v !== false && !(Array.isArray(v) && v.length === 0))
	) as R;

/** Values of one test in a cell of a list. */
export const FEW = 4;

/** A rule as words: "UDP 3478-3481, in Microsoft 365". Only a cell of a list leaves values out: a change can be in any. */
export function ruleWords(rule: Rule, name: NameOf, most = Infinity): string {
	const list = (words: readonly string[] | undefined): string => {
		const all = words ?? [];
		return (
			all.slice(0, most).join(' or ') + (all.length > most ? ` or ${all.length - most} more` : '')
		);
	};
	const things = (kind: Parameters<NameOf>[0], ids: readonly number[] | undefined): string =>
		list(ids?.map((id) => name(kind, id)));
	const said: [string, string][] = [
		['marked ', list(rule.dscp?.map(marking))],
		['', [list(rule.protocols?.map(protocol)), list(rule.ports)].filter(Boolean).join(' ')],
		['in ', things('provider', rule.providers)],
		['label ', things('label', rule.labels)],
		['at ', things('site', rule.sites)],
		['class ', list(rule.classes)],
		['traffic ', things('group', rule.groups)],
		['address in ', list(rule.prefixes)],
		['router says ', list(rule.router_apps)]
	];
	return said
		.filter(([, words]) => words !== '')
		.map(([before, words]) => before + words)
		.join(', ');
}
