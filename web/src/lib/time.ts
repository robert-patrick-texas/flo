/** Times as people read them, in the time zone of flo and not of the browser. A time is in milliseconds. */

export const MINUTE = 60_000;
export const HOUR = 60 * MINUTE;
export const DAY = 24 * HOUR;

let zone = 'UTC';
const made = new Map<string, Intl.DateTimeFormat>();

/** The root layout sets it from GET /version, before any page is shown. */
export function setZone(name: string): void {
	zone = name;
	made.clear();
}
export const zoneName = (): string => zone;

function format(key: string, options: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
	let f = made.get(key);
	if (!f) {
		f = new Intl.DateTimeFormat('en-US', { timeZone: zone, hourCycle: 'h23', ...options });
		made.set(key, f);
	}
	return f;
}

/** Minutes and all, as if the clock on the wall were UTC. */
function wall(at: number): number {
	const p = new Map<string, number>();
	for (const { type, value } of format('wall', {
		year: 'numeric',
		month: 'numeric',
		day: 'numeric',
		hour: 'numeric',
		minute: 'numeric',
		second: 'numeric'
	}).formatToParts(at))
		p.set(type, Number(value));
	const n = (type: string): number => p.get(type) ?? 0;
	return Date.UTC(n('year'), n('month') - 1, n('day'), n('hour'), n('minute'), n('second'));
}

/** The time at which the wall shows this. In an hour that the clock skips, 02:30 gives 03:30: as long after the change. */
export function fromWall(shown: number): number {
	const a = shown - (wall(shown) - shown);
	const b = shown - (wall(a) - a);
	return wall(b) === shown ? b : Math.max(a, b);
}

/** The hours of the week that a period touches: Monday is 1, as in the API. */
export function hoursOfWeek(from: number, to: number): { weekday: number; hour: number }[] {
	// Eight days have them all.
	const end = Math.min(to - 1, from + 8 * DAY);
	return Array.from({ length: Math.max(0, Math.ceil((end - from) / HOUR)) + 1 }, (_, i) => {
		const shown = new Date(wall(Math.min(from + i * HOUR, end)));
		return { weekday: shown.getUTCDay() || 7, hour: shown.getUTCHours() };
	});
}

/** "10:10" */
export const clock = (at: number): string =>
	format('clock', { hour: '2-digit', minute: '2-digit' }).format(at);
/** "Dec 16" */
export const day = (at: number): string =>
	format('day', { month: 'short', day: 'numeric' }).format(at);
const weekday = (at: number): string => format('week', { weekday: 'short' }).format(at);
const year = (at: number): string => format('year', { year: 'numeric' }).format(at);
/** The day has its year when that is not this one. */
const dated = (at: number, withYear = year(at) !== year(Date.now())): string =>
	withYear ? `${day(at)}, ${year(at)}` : day(at);

/** Whether a time can stand without its day: it is one of today, beside a period of a day at most. Else a person takes it for another day. */
export const ofToday = (at: number, span = 0, now = Date.now()): boolean =>
	span <= DAY && day(at) === day(now) && Math.abs(now - at) < DAY;
/** "Wed, Dec 16, 10:10", beside a period that says the year. */
export const when = (at: number): string => `${weekday(at)}, ${day(at)}, ${clock(at)}`;
/** "Wed, Dec 16, 10:10 EST": it stands alone, and the hour that comes twice in autumn can be told apart. */
export const full = (at: number): string =>
	`${weekday(at)}, ${dated(at)}, ${clock(at)} ${shortZone(at)}`;
/** A time as the API gives it, in the same way, or the word for one that is not there. */
export const at = (time: string | null | undefined, never = 'Never'): string =>
	time ? full(Date.parse(time)) : never;

/**
 * "Dec 15, 00:00 to Dec 16, 14:40 EST". It has years when one of them is not this year, or `years` asks for them. When the
 * clock changes in between, both times have their zone: "Nov 1, 01:30 CDT to 01:30 CST".
 */
export function period(
	from: number,
	to: number,
	{ zone = true, years }: { zone?: boolean; years?: boolean } = {}
): string {
	const now = year(Date.now());
	const long = years ?? (year(from) !== now || year(to) !== now);
	const same = day(from) === day(to) && to - from <= DAY;
	const end = same ? clock(to) : `${dated(to, long)}, ${clock(to)}`;
	const [a, b] = [shortZone(from), shortZone(to)];
	const start = `${dated(from, long)}, ${clock(from)}`;
	return a === b ? `${start} to ${end}${zone ? ' ' + b : ''}` : `${start} ${a} to ${end} ${b}`;
}

function shortZone(at: number): string {
	const parts = format('zone', { timeZoneName: 'short' }).formatToParts(at);
	return parts.find((p) => p.type === 'timeZoneName')?.value ?? zone;
}

/** "40 s", "12 minutes", "3 hours", "14 days". `format.Length` of the API has the same rule. */
export function length(seconds: number): string {
	const s = Math.max(0, Math.round(seconds));
	if (s === 60) return '1 minute';
	if (s === 3600) return '1 hour';
	if (s < 120) return `${s} s`;
	if (s < 2 * 3600) return `${Math.round(s / 60)} minutes`;
	if (s < 2 * 86_400) return `${Math.round(s / 3600)} hours`;
	return `${Math.round(s / 86_400)} days`;
}

/** "10-minute points" */
export function points(step: number): string {
	const [n, unit] =
		step % 86_400 === 0
			? [step / 86_400, 'day']
			: step % 3600 === 0
				? [step / 3600, 'hour']
				: step % 60 === 0
					? [step / 60, 'minute']
					: [step, 'second'];
	return `${n}-${unit} points`;
}

export interface Tick {
	at: number;
	text: string;
	/** A midnight: it is drawn stronger. */
	day: boolean;
}

const EVERY = [1, 2, 5, 10, 15, 30, 60, 120, 180, 360, 720].map((m) => m * MINUTE);
const DAYS = [1, 2, 7, 14, 30, 90].map((d) => d * DAY);

/** Round times between two times, `most` at most. Midnights are always among them, unless days are left out. */
export function ticks(from: number, to: number, most: number): Tick[] {
	const span = to - from;
	const step = [...EVERY, ...DAYS].find((s) => span / s <= most) ?? 365 * DAY;
	const first = Math.ceil(wall(from) / step) * step;
	const out: Tick[] = [];
	/** Over more than a year a day comes twice, so the first tick of each year says which one it is. */
	let said = span > 366 * DAY ? '' : null;
	for (let shown = first; out.length <= most + 1; shown += step) {
		const at = fromWall(shown);
		if (at > to) break;
		// The hour that the clock skips has the ticks of the next one.
		if (at < from || at <= (out.at(-1)?.at ?? -Infinity)) continue;
		const midnight = shown % DAY === 0;
		const fresh = said !== null && said !== year(at);
		if (fresh) said = year(at);
		out.push({ at, text: midnight ? dated(at, fresh) : clock(at), day: midnight });
	}
	return out;
}

/** The text of an <input type="datetime-local">, in the zone of flo. */
export const toInput = (at: number): string => new Date(wall(at)).toISOString().slice(0, 16);
/** The same for a time of the API that may be absent. */
export const timeInput = (time: string | undefined): string =>
	time ? toInput(Date.parse(time)) : '';
export function fromInput(text: string): number | null {
	if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d$/.test(text)) return null;
	const shown = Date.parse(text + ':00Z');
	return Number.isNaN(shown) ? null : fromWall(shown);
}
