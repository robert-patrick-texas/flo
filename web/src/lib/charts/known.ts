/**
 * What it means that the API has no row for a cell of a heatmap or a matrix: nothing, or not known. A router that was silent
 * counted nothing. So a cell that it could have filled is null, and never 0.
 */
import type { Schema } from '../api/client.ts';
import { hoursOfWeek } from '../time.ts';

type Key = Schema['Key'];
/** An answer of `useAnswer` has its question, and with it the view. */
export type Seen = Schema['Answer'] & { asked?: Pick<Schema['Query'], 'view'> };
type InWeek = ReturnType<typeof hoursOfWeek>[number];

/** Fields whose values have an order of their own. */
export const BY_NUMBER: ReadonlySet<string> = new Set(['hour', 'weekday']);
/** An answer names this many silences, the longest first. There can be more. */
const MOST_SILENT = 200;
/** Outside, not known and none are no places with a router. */
const LAST_NO_PLACE = 3;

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
		return key && !key.rest && Number(id) > LAST_NO_PLACE ? id : undefined;
	};
	if (fields.includes('data_center')) return [at('data_center')];
	if ((answer.asked?.view ?? 'counted') !== 'counted') return [undefined];
	if (fields.includes('src.site')) return [at('src.site')];
	return [
		...(answer.total.out === undefined ? [] : [at('near.site')]),
		...(answer.total.in === undefined ? [] : [at('far.site')])
	];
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
	if (silent.length === 0) return () => true;
	const routers = new Set(silent.map((s) => s.router.id));
	const sites = new Set(silent.map((s) => s.site.id));
	const router = fields.indexOf('router');
	return (...keys) => {
		const own = keys[router];
		if (own) return !own.rest && !routers.has(own.id);
		return sources(answer, fields, keys).every((s) => s !== undefined && !sites.has(s));
	};
}
