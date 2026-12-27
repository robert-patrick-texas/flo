/** Where the picture of a forecast has its points: the busy hours of the past days, the line through them, and where it leads. */
import type { Schema } from '#lib/api/client.ts';
import { DAY } from '#lib/time.ts';
import { dateWords, moment, type Dir, type Forecast } from './use.ts';

export type Days = Schema['BusyDays'];
/** The line goes on for this long where it leads to no date, and for this long at most where it does. */
const AHEAD = 30 * DAY;
const FAR = 240 * DAY;

export interface Picture {
	from: number;
	/** The last day that was measured. */
	today: number;
	to: number;
	/** The top of the scale. */
	most: number;
	dots: { at: number; value: number }[];
	/** The line on the first and on the last day, and where the picture ends. */
	line: { first: number; last: number; end: number } | null;
	/** The day on which the line is at the rate, when it is in the picture. */
	full: number | null;
}

export function picture(f: Forecast, dir: Dir): Picture | null {
	const days = dir === 'in' ? f.in_days : f.out_days;
	const rate = f.use[dir].rate;
	const [first, last] = [f.days[0], f.days.at(-1)];
	if (!first || !last) return null;
	const [from, today] = [moment(first), moment(last)];
	const full = days.full_on ? moment(days.full_on) : null;
	const to = full !== null && full > today ? Math.min(full + 7 * DAY, today + FAR) : today + AHEAD;
	const dots = f.days.flatMap((d, i) => {
		const value = days.busy[i] ?? null;
		return value === null ? [] : [{ at: moment(d), value }];
	});
	let line: Picture['line'] = null;
	if (days.first !== null && days.last !== null) {
		const slope = today > from ? (days.last - days.first) / (today - from) : 0;
		line = {
			first: days.first,
			last: days.last,
			end: Math.max(0, days.last + slope * (to - today))
		};
	}
	const most = Math.max(
		rate * 1.12,
		...dots.map((d) => d.value * 1.05),
		(line?.end ?? 0) * 1.02,
		1
	);
	return { from, today, to, most, dots, line, full: full !== null && full <= to ? full : null };
}

/** The answer in one line. */
export function outcome(f: Forecast, dir: Dir): string {
	const days = dir === 'in' ? f.in_days : f.out_days;
	const way = `${dir}bound`;
	if (days.last === null) return `No forecast for ${way} yet`;
	const today = f.days.at(-1);
	if (days.full_on) {
		return today && days.full_on <= today
			? `Full already, ${way}`
			: `Full on ${dateWords(days.full_on)}, ${way}`;
	}
	if (f.use[dir].rate <= 0) return `No date ${way}: the rate is not known`;
	if (!days.clear) return `No clear change, ${way}`;
	return days.first !== null && days.last <= days.first
		? `It gets less, ${way}`
		: `Not full within 2 years, ${way}`;
}

/** "80% on Mar 15, 2027" */
export function nearly(f: Forecast, dir: Dir): string {
	const days = dir === 'in' ? f.in_days : f.out_days;
	const today = f.days.at(-1);
	if (!days.over_80_on || !today) return '';
	return days.over_80_on <= today
		? 'A busy hour is over 80% now.'
		: `A busy hour comes to 80% on ${dateWords(days.over_80_on)}.`;
}
