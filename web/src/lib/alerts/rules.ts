/** An alert rule as its form holds it, and as the API takes it. The words of a rule come from the API. */
import type { Schema } from '../api/client.ts';
import type { Term } from '../state/terms.ts';

export type Rule = Schema['AlertRule'];
export type Input = Schema['AlertRuleInput'];
export type Kind = Input['kind'];
type Content = Schema['RuleContent'];

/** The kinds, in the order in which most people need them. */
export const KINDS: readonly { value: Kind; name: string; help: string }[] = [
	{ value: 'router', name: 'Router', help: 'It sends nothing, or its records get lost.' },
	{ value: 'circuit', name: 'Circuit', help: 'A direction of it is near its rate.' },
	{
		value: 'traffic',
		name: 'Traffic',
		help: 'The traffic that you choose is over or under a limit.'
	},
	{
		value: 'unusual',
		name: 'Unusual traffic',
		help: 'Many times what is usual at this hour and weekday. It needs flows of two earlier weeks.'
	},
	{
		value: 'contact',
		name: 'Contact',
		help: 'A host has contact with a watched or threat range. Read-only accounts never see it.'
	},
	{
		value: 'fan-out',
		name: 'Many contacts',
		help: 'A host starts conversations with many others, as a scan does.'
	},
	{
		value: 'reached',
		name: 'Reached server',
		help: 'The Internet reached a server that is not marked as public.'
	}
];
export const kindName = (kind: string): string => KINDS.find((k) => k.value === kind)?.name ?? kind;

/** What a limit is written in: the measure, and how many of its units. */
export const UNITS = [
	{ value: 'bits_per_second 1e6', name: 'Mbps' },
	{ value: 'bits_per_second 1e9', name: 'Gbps' },
	{ value: 'bits_per_second 1e3', name: 'kbps' },
	{ value: 'packets_per_second 1e3', name: 'kpps' },
	{ value: 'flows 1', name: 'flows a minute' }
] as const;

export interface Thing {
	id: string;
	name: string;
}
export interface Form {
	name: string;
	kind: Kind;
	severity: Input['severity'];
	enabled: boolean;
	minutes: string;
	unit: string;
	over: string;
	under: string;
	times: string;
	minimum: string;
	percent: string;
	silent: string;
	contacts: string;
	circuits: Thing[];
	routers: Thing[];
	ranges: Thing[];
	search: string;
	selection: Term[];
	direction: 'both' | 'in' | 'out';
}

/** A new rule, with figures that suit most networks. */
export const fresh = (kind: Kind, selection: Term[] = []): Form => ({
	name: '',
	kind,
	severity: kind === 'contact' ? 'critical' : 'warning',
	enabled: true,
	minutes: '5',
	unit: UNITS[0].value,
	over: '',
	under: '',
	times: '3',
	minimum: '',
	percent: kind === 'circuit' ? '90' : '',
	silent: '10',
	contacts: '500',
	circuits: [],
	routers: [],
	ranges: [],
	search: '',
	selection: kind === 'traffic' || kind === 'unusual' || kind === 'fan-out' ? selection : [],
	direction: 'both'
});

/** What a rule is about, as terms: the page can name each one. */
export const termsOf = ({ content: c }: Rule): Term[] => [
	...(c.focus?.selection ?? []),
	...(['circuit', 'router'] as const).flatMap((field) => {
		const ids = c[`${field}s`] ?? [];
		return ids.length > 0 ? [{ field, values: ids.map(String) }] : [];
	})
];

const text = (n: number | undefined, per = 1): string =>
	n === undefined || n === 0 ? '' : String(Number((n / per).toPrecision(12)));
const things = (ids: number[] | undefined): Thing[] =>
	(ids ?? []).map((id) => ({ id: String(id), name: '' }));
const per = (unit: string): number => Number(unit.split(' ')[1] ?? 1);

/** The largest unit in which every limit of the rule is a short number. */
function unitOf(c: Content): string {
	const measure = c.measure ?? 'bits_per_second';
	const limits = [c.over, c.under, c.minimum].filter((n): n is number => !!n);
	const fit = UNITS.filter((u) => u.value.startsWith(measure + ' ')).sort(
		(a, b) => per(b.value) - per(a.value)
	);
	return (
		fit.find((u) => limits.every((n) => n >= per(u.value)))?.value ??
		fit.at(-1)?.value ??
		UNITS[0].value
	);
}

/** Bytes that a host sent, in MB. */
const MB = 1e6;

export function formOf(r: Rule): Form {
	const c = r.content;
	const unit = unitOf(c);
	// A measure that the form does not have: its limits would say something else in another one.
	const same = unit.startsWith((c.measure ?? 'bits_per_second') + ' ');
	const limit = (n: number | undefined): string => (same ? text(n, per(unit)) : '');
	return {
		name: r.name,
		kind: r.kind,
		severity: r.severity,
		enabled: r.enabled,
		minutes: text(c.for_minutes) || '1',
		unit,
		over: limit(c.over),
		under: limit(c.under),
		times: text(c.times),
		minimum: r.kind === 'fan-out' ? text(c.minimum, MB) : limit(c.minimum),
		percent: text(c.percent),
		silent: text(c.silent_minutes),
		contacts: text(c.contacts),
		circuits: things(c.circuits),
		routers: things(c.routers),
		ranges: things(c.ranges),
		search: c.focus?.search ?? '',
		selection: c.focus?.selection ?? [],
		direction: c.focus?.direction ?? 'both'
	};
}

/** What was typed, or undefined. A comma between thousands is no mistake. */
export function number(typed: string): number | undefined {
	const clean = typed.trim().replace(/,(?=\d{3}(\D|$))/g, '');
	if (clean === '') return undefined;
	const n = Number(clean);
	return Number.isFinite(n) && n >= 0 ? n : NaN;
}

/** The fields that hold no number. The API says the rest. */
export function mistakes(f: Form): Partial<Record<keyof Form, string>> {
	const out: Partial<Record<keyof Form, string>> = {};
	for (const field of [
		'minutes',
		'over',
		'under',
		'times',
		'minimum',
		'percent',
		'silent',
		'contacts'
	] as const)
		if (Number.isNaN(number(f[field]) ?? 0)) out[field] = 'is not a number';
	if (
		f.kind === 'router' &&
		f.percent.trim() !== '' &&
		!out.minutes &&
		(number(f.minutes) ?? 5) < 5
	)
		out.minutes = 'is 5 or more';
	return out;
}

const USES: Record<Kind, readonly (keyof Content)[]> = {
	traffic: ['focus', 'measure', 'over', 'under', 'for_minutes'],
	unusual: ['focus', 'measure', 'times', 'minimum', 'for_minutes'],
	circuit: ['circuits', 'percent', 'for_minutes'],
	router: ['routers', 'silent_minutes', 'percent', 'for_minutes'],
	contact: ['ranges'],
	'fan-out': ['focus', 'contacts', 'minimum'],
	reached: []
};

/** Only what the kind uses is sent: a field that does nothing would mislead whoever reads the rule. */
export function inputOf(f: Form): Input {
	const scale = per(f.unit);
	const times = (n: number | undefined, by: number) => (n === undefined ? undefined : n * by);
	const ids = (list: Thing[]) => (list.length > 0 ? list.map((t) => Number(t.id)) : undefined);
	const all: Content = {
		focus: {
			time: { last: '1h' },
			direction: f.direction,
			...(f.selection.length > 0 ? { selection: f.selection } : {}),
			...(f.search.trim() ? { search: f.search.trim() } : {})
		},
		measure: f.unit.split(' ')[0] as Schema['Measure'],
		over: times(number(f.over), scale),
		under: times(number(f.under), scale),
		times: number(f.times),
		minimum: times(number(f.minimum), f.kind === 'fan-out' ? MB : scale),
		percent: number(f.percent),
		silent_minutes: number(f.silent),
		contacts: number(f.contacts),
		circuits: ids(f.circuits),
		routers: ids(f.routers),
		ranges: ids(f.ranges),
		for_minutes: number(f.minutes)
	};
	const content = Object.fromEntries(
		USES[f.kind].flatMap((k) => (all[k] === undefined ? [] : [[k, all[k]]]))
	) as Content;
	return { name: f.name.trim(), kind: f.kind, severity: f.severity, enabled: f.enabled, content };
}

/** Three rules that suit nearly every network, for a flo that has none. */
export const FIRST: readonly { why: string; input: Input }[] = [
	{
		why: 'Its traffic is missing in every total.',
		input: { ...inputOf(fresh('router')), name: 'Router is silent' }
	},
	{
		why: 'People feel it before a graph shows it.',
		input: { ...inputOf(fresh('circuit')), name: 'Circuit nearly full' }
	},
	{
		why: 'Someone put the range on the list for a reason.',
		input: { ...inputOf(fresh('contact')), name: 'Contact with a watched or threat range' }
	}
];
