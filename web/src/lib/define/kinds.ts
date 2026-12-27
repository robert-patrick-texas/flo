/**
 * The five things that people define. What a page of definitions needs to know of each one is here, so that the list, the
 * form, the check, the versions and the ways to disable or delete are written once.
 */
import { api, type Schema } from '../api/client.ts';
import { everyPage, PAGE, type All, type Page, type Reply } from './all.ts';
import * as facts from './facts.ts';
import { tidy } from './rules.ts';

/** What every stored definition has. */
export interface Stored {
	id: number;
	revision: number;
	name: string;
	enabled: boolean;
	created_at: string;
	updated_at: string;
	updated_by?: string;
	disabled_at?: string;
	disabled_by?: string;
	used_by?: Schema['Ref'][];
	builtin?: boolean;
	rest?: boolean;
}
export interface Input {
	name: string;
	enabled: boolean;
}

export interface Kind<T extends Stored, I extends Input> {
	kind: 'label' | 'group' | 'category' | 'tag' | 'organization';
	path: Path;
	/** What a chart and a selection call it. */
	field: string;
	/** Who may add and change it. Only an admin deletes. */
	role: Schema['AccountRole'];
	blank: () => I;
	/** What a change sends of a stored one, in one fixed form: two that mean the same are the same text. */
	input: (from: I) => I;
	facts: (input: I, name: facts.NameOf) => facts.Fact[];
	/** Which flows a change reaches. */
	reach: string;
	disabled: string;
	deleted: string;
	list: (signal: AbortSignal) => Reply<All<T>>;
	get: (id: number, signal?: AbortSignal) => Reply<T>;
	/** Without `at` it is a new one. */
	check: (input: I, at?: At) => Reply<Schema['Effect']>;
	save: (input: I, at?: At) => Reply<T>;
	remove: (at: At) => Reply<unknown>;
}
type At = Pick<Stored, 'id' | 'revision'>;
type Path = '/labels' | '/groups' | '/categories' | '/tags' | '/organizations';

/** The five paths take the same parameters, so the types of one stand for all. */
function routes<T extends Stored, I extends Input>(path: Path) {
	const all = path as '/labels';
	const one = `${path}/{id}` as '/labels/{id}';
	const send = (input: I, at: At | undefined, dry: { dry_run?: true }): Reply<unknown> => {
		const body = input as unknown as Schema['LabelInput'];
		return at
			? api.PUT(one, {
					params: { path: { id: at.id }, query: { revision: at.revision, ...dry } },
					body
				})
			: api.POST(all, { params: { query: dry }, body });
	};
	return {
		path,
		list: (signal: AbortSignal) =>
			everyPage<T>(
				(cursor) =>
					api.GET(all, {
						params: { query: { state: 'all', limit: PAGE, ...cursor } },
						signal
					}) as unknown as Reply<Page<T>>
			),
		get: (id: number, signal?: AbortSignal) =>
			api.GET(one, {
				params: { path: { id } },
				...(signal ? { signal } : {})
			}) as unknown as Reply<T>,
		check: (input: I, at?: At) => send(input, at, { dry_run: true }) as Reply<Schema['Effect']>,
		save: (input: I, at?: At) => send(input, at, {}) as Reply<T>,
		remove: (at: At) =>
			api.DELETE(one, { params: { path: { id: at.id }, query: { revision: at.revision } } })
	};
}

const PAST = 'A change reaches past flows too: the totals of last month change with it.';
const NEW = 'A change applies to new flows only. Stored flows keep what they have.';
const note = (text?: string): { note?: string } => (text ? { note: text } : {});

export const LABEL: Kind<Schema['Label'], Schema['LabelInput']> = {
	kind: 'label',
	field: 'label',
	role: 'operator',
	...routes('/labels'),
	blank: () => ({ name: '', ranges: [], enabled: true }),
	input: (i) => ({ name: i.name, ranges: i.ranges, enabled: i.enabled, ...note(i.note) }),
	facts: facts.labelFacts,
	reach: PAST,
	disabled:
		'Nobody can choose the label. Its ranges stay reserved, and a larger label around them applies. Enable it again, and it works for past and new flows.',
	deleted: 'Its ranges are then free for other labels.'
};
export const GROUP: Kind<Schema['Group'], Schema['GroupInput']> = {
	kind: 'group',
	field: 'group',
	role: 'operator',
	...routes('/groups'),
	blank: () => ({ name: '', includes: {}, excludes: {}, enabled: true }),
	input: (i) => ({
		name: i.name,
		includes: tidy(i.includes),
		excludes: tidy(i.excludes),
		enabled: i.enabled,
		...note(i.note)
	}),
	facts: facts.groupFacts,
	reach: PAST,
	disabled:
		'Nobody can choose the group. It still counts inside each group that includes it. Traffic that has no other group then shows as Not grouped, so totals stay right.',
	deleted: 'Its traffic then shows in the other groups that hold it, or as Not grouped.'
};
export const CATEGORY: Kind<Schema['Category'], Schema['CategoryInput']> = {
	kind: 'category',
	field: 'app',
	role: 'operator',
	...routes('/categories'),
	blank: () => ({ name: '', slot: 0, rules: [{}], enabled: true }),
	input: (i) => ({
		name: i.name,
		slot: i.slot,
		rules: i.rules.map(tidy),
		enabled: i.enabled,
		...note(i.note)
	}),
	facts: facts.categoryFacts,
	reach: NEW,
	disabled:
		'New flows go to the next application that matches, or to Unclassified. Enable it again, and it takes new flows only.',
	deleted: 'New flows go to the next application that matches. Stored flows keep this one.'
};
export const TAG: Kind<Schema['Tag'], Schema['TagInput']> = {
	kind: 'tag',
	field: 'tag',
	role: 'operator',
	...routes('/tags'),
	blank: () => ({ name: '', rules: [{}], enabled: true }),
	input: (i) => ({
		name: i.name,
		rules: i.rules.map(tidy),
		enabled: i.enabled,
		...note(i.note),
		...(i.from ? { from: i.from } : {}),
		...(i.to ? { to: i.to } : {})
	}),
	facts: facts.tagFacts,
	reach: NEW,
	disabled:
		'It leaves filters, charts and exports at once. flo keeps marking flows, so nothing is missing when you enable it again.',
	deleted:
		'flo stops marking new flows at once. The marks on stored flows stay, and nobody sees them.'
};
export const ORGANIZATION: Kind<Schema['Organization'], Schema['OrganizationInput']> = {
	kind: 'organization',
	field: 'organization',
	role: 'admin',
	...routes('/organizations'),
	blank: () => ({ code: '', name: '', parent_id: null, enabled: true }),
	input: (i) => ({
		code: i.code,
		name: i.name,
		parent_id: i.parent_id ?? null,
		enabled: i.enabled
	}),
	facts: facts.organizationFacts,
	reach: PAST,
	disabled: 'Nobody can choose it in the selection. Its ranges keep it, and reports still show it.',
	deleted: 'An organization that still has ranges or members cannot be deleted.'
};
