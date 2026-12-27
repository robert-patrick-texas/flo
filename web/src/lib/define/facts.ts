/** A definition as facts with names, so that a page shows one, and says what differs between two of them. */
import type { Schema } from '../api/client.ts';
import { clock, day } from '../time.ts';
import { ruleWords, type Rule } from './rules.ts';

export type Named = 'site' | 'label' | 'provider' | 'group' | 'organization';
export type NameOf = (kind: Named, id: number) => string;

export interface Fact {
	name: string;
	/** One value, */
	text?: string;
	/** or several, in no order. */
	list?: string[];
}
export interface Difference {
	name: string;
	before?: string;
	after?: string;
	added?: string[];
	removed?: string[];
}

/** What a person would see change from one to the other. Facts that stay are not in it. */
export function differences(before: readonly Fact[], after: readonly Fact[]): Difference[] {
	const names = [...new Set([...before, ...after].map((f) => f.name))];
	return names.flatMap((name): Difference[] => {
		const [a, b] = [before, after].map((all) => all.find((f) => f.name === name));
		if (a?.list || b?.list) {
			const [was, is] = [a?.list ?? [], b?.list ?? []];
			const added = is.filter((x) => !was.includes(x));
			const removed = was.filter((x) => !is.includes(x));
			return added.length + removed.length > 0 ? [{ name, added, removed }] : [];
		}
		const [was, is] = [a?.text ?? '', b?.text ?? ''];
		return was === is ? [] : [{ name, before: was || 'nothing', after: is || 'nothing' }];
	});
}

const CLASSES: Record<string, string> = {
	extranet: 'Extranet',
	internal: 'Internal',
	internet: 'Internet'
};
export const className = (word: string): string => CLASSES[word] ?? word;

export function memberWords(m: Schema['GroupMembers'], name: NameOf): string[] {
	const all = (kind: Named, ids?: readonly number[]) => (ids ?? []).map((id) => name(kind, id));
	return [
		...(m.enterprise ? ['Enterprise addresses'] : []),
		...all('group', m.groups),
		...all('label', m.labels),
		...all('provider', m.providers),
		...(m.classes ?? []).map((c) => `class ${className(c)}`),
		...all('site', m.sites),
		...(m.prefixes ?? [])
	];
}

const used = (enabled: boolean): Fact => ({ name: 'State', text: enabled ? 'In use' : 'Disabled' });
const noted = (note?: string): Fact => ({ name: 'Note', text: note ?? '' });
const rules = (list: readonly Rule[], name: NameOf): Fact => ({
	name: 'Rules',
	list: list.map((r) => ruleWords(r, name))
});
const moment = (text?: string): string => {
	const at = Date.parse(text ?? '');
	return Number.isNaN(at) ? '' : `${day(at)}, ${clock(at)}`;
};

export const labelFacts = (i: Schema['LabelInput']): Fact[] => [
	{ name: 'Name', text: i.name },
	{ name: 'Ranges', list: i.ranges },
	noted(i.note),
	used(i.enabled)
];
export const groupFacts = (i: Schema['GroupInput'], name: NameOf): Fact[] => [
	{ name: 'Name', text: i.name },
	{ name: 'Includes', list: memberWords(i.includes, name) },
	{ name: 'Leaves out', list: memberWords(i.excludes, name) },
	noted(i.note),
	used(i.enabled)
];
export const categoryFacts = (i: Schema['CategoryInput'], name: NameOf): Fact[] => [
	{ name: 'Name', text: i.name },
	rules(i.rules, name),
	{ name: 'Color', text: i.slot === 0 ? 'None' : `Color ${i.slot}` },
	noted(i.note),
	used(i.enabled)
];
export const tagFacts = (i: Schema['TagInput'], name: NameOf): Fact[] => [
	{ name: 'Name', text: i.name },
	rules(i.rules, name),
	{ name: 'From', text: moment(i.from) },
	{ name: 'To', text: moment(i.to) },
	noted(i.note),
	used(i.enabled)
];
export const organizationFacts = (i: Schema['OrganizationInput'], name: NameOf): Fact[] => [
	{ name: 'Name', text: i.name },
	{ name: 'Code', text: i.code },
	{ name: 'Belongs to', text: i.parent_id ? name('organization', i.parent_id) : '' },
	used(i.enabled)
];
