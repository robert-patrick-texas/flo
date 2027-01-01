/**
 * What it means that the API has no row for a cell of a heatmap or a matrix: nothing, or not known. A router that was silent
 * counted nothing. So a cell that it could have filled is null, and never 0.
 */
import type { Schema } from '../api/client.ts';
import { slight } from '../frame/states.ts';
import { hoursOfWeek } from '../time.ts';

type Key = Schema['Key'];
type Query = Schema['Query'];
/** An answer of `useAnswer` has its question, and with it the view and the selection. */
export type Seen = Schema['Answer'] & {
	asked?: Pick<Query, 'view'> & Partial<Pick<Query, 'selection'>>;
};
type InWeek = ReturnType<typeof hoursOfWeek>[number];

/** Fields whose values have an order of their own. */
export const BY_NUMBER: ReadonlySet<string> = new Set(['hour', 'weekday']);
/** An answer names this many silences, the longest first. There can be more. */
const MOST_SILENT = 200;
/** Outside, not known and none are no places with a router. */
const LAST_NO_PLACE = 3;
export const isPlace = (site: string): boolean => Number(site) > LAST_NO_PLACE;
/** Terms that say which sites the traffic is about, but for those with the word "far". */
const PLACES =
	/^((near|src|dst)\.)?(site|region|site_kind|host|address|server|label|organization|range)$/;

/** An hour can be outside the period, or have no data. So it is 0 only when the period has it and is complete. */
function clock(answer: Seen, fields: readonly string[]): (keys: readonly Key[]) => boolean {
	const { from, to, coverage } = answer.info;
	const hours = coverage.status === 'complete' ? hoursOfWeek(Date.parse(from), Date.parse(to)) : [];
	return (keys) =>
		hours.some((h) =>
			fields.every((f, i) => !BY_NUMBER.has(f) || h[f as keyof InWeek] === Number(keys[i]?.id))
		);
}

/** Whether there were minutes in which nothing was measured at all. */
function hole({ info, total }: Seen): boolean {
	const long = Math.floor((Date.parse(info.to) - Date.parse(info.from)) / 1000);
	return (
		(total.in !== undefined && info.seconds_in < long) ||
		(total.out !== undefined && info.seconds_out < long)
	);
}

/**
 * The sites whose routers count the traffic of a cell: each packet counts where it enters (contract/query.md). So what goes out
 * counts at the near end, and what comes in at the far one. undefined: the cell does not say which site it is.
 */
function sources(answer: Seen, fields: readonly string[], keys: readonly Key[]) {
	const at = (field: string): string | undefined => {
		const key = keys[fields.indexOf(field)];
		// The table of networks writes the field before the ID.
		const id = key?.id.replace(field + ':', '');
		return key && !key.rest && id !== undefined && isPlace(id) ? id : undefined;
	};
	if (fields.includes('data_center')) return [at('data_center')];
	if ((answer.asked?.view ?? 'counted') !== 'counted') return [undefined];
	if (fields.includes('src.site')) return [at('src.site')];
	return [
		...(answer.total.out === undefined ? [] : [at('near.site')]),
		...(answer.total.in === undefined ? [] : [at('far.site')])
	];
}

/**
 * The sites of which `silent` has every router. undefined: it has those of all sites. Once the selection names a place, it has
 * only those of that place and of the data centers. That another site did not send there for a time then stands in a note alone.
 */
function named({ asked, info }: Seen): ReadonlySet<string> | undefined {
	if ((asked?.view ?? 'counted') !== 'counted' || info.coverage.notes.length === 0)
		return undefined;
	const places = (asked?.selection ?? []).filter(
		(t) => (t.op ?? 'is') === 'is' && PLACES.test(t.field)
	);
	const [one] = places;
	if (!one) return undefined;
	// Two terms together can name fewer sites than each of them, and only the API knows the sites of a region.
	return new Set(places.length === 1 && /^(near\.)?site$/.test(one.field) ? one.values : []);
}

/** For a cell without a row: whether that means 0. */
export function isNothing(
	answer: Seen,
	fields: readonly string[]
): (...keys: readonly Key[]) => boolean {
	const { status, silent } = answer.info.coverage;
	if (fields.some((f) => BY_NUMBER.has(f))) {
		const there = clock(answer, fields);
		return (...keys) => there(keys);
	}
	if (status === 'complete') return () => true;
	if (status === 'none' || hole(answer) || silent.length >= MOST_SILENT) return () => false;
	const own = named(answer);
	if (silent.length === 0 && !own) return () => true;
	const routers = new Set(silent.map((s) => s.router.id));
	const sites = new Set(silent.map((s) => s.site.id));
	const router = fields.indexOf('router');
	return (...keys) => {
		const by = keys[router];
		if (by) return !own && !by.rest && !routers.has(by.id);
		return sources(answer, fields, keys).every(
			(s) => s !== undefined && !sites.has(s) && (!own || own.has(s))
		);
	};
}

/** No traffic was seen, and so little is missing that a hatch would say too much. It is still no 0. */
export const UNSEEN = 'none seen';
/** What stands in the place of a row that is not there. undefined: `UNSEEN`. null: not known. */
export type Absent = 0 | null | undefined;
const SITE = /^((near|far|src|dst)\.)?site$|^data_center$/;
/** A site or a router that was silent keeps its hatch: what it sent then is not known (docs/DECISIONS.md, D-61). */
export function absent(
	answer: Seen,
	fields: readonly string[]
): (...keys: readonly Key[]) => Absent {
	const nothing = isNothing(answer, fields);
	if (
		answer.info.coverage.status !== 'incomplete' ||
		!slight(answer.info) ||
		fields.some((f) => BY_NUMBER.has(f))
	)
		return (...keys) => (nothing(...keys) ? 0 : null);
	const silent = new Set(
		answer.info.coverage.silent.flatMap((s) => [`site ${s.site.id}`, `router ${s.router.id}`])
	);
	const was = (key: Key, i: number): boolean => {
		const field = fields[i] ?? '';
		const kind = SITE.test(field) ? 'site' : field;
		return silent.has(`${kind} ${key.id.replace(field + ':', '')}`);
	};
	// One look for all without traffic: beside "none seen", a 0 for the cells of which flo is sure would only raise a question.
	return (...keys) => (!nothing(...keys) && keys.some(was) ? null : undefined);
}
/** The same for a site in a ranking of all sites. A row that was cut had traffic. */
export function absentSite({ info, rest }: Schema['Answer']): (id: string) => Absent {
	if (rest.count > 0) return () => null;
	if (info.coverage.status === 'complete') return () => 0;
	if (!slight(info)) return () => null;
	const silent = new Set(info.coverage.silent.map((s) => s.site.id));
	return (id) => (silent.has(id) ? null : undefined);
}
