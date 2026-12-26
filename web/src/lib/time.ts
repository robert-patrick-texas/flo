/** Times as people read them, in the time zone of flo and not of the browser. A time is in milliseconds. */

const MINUTE = 60_000;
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

/** The time at which the wall shows this. An hour that the clock skips gives the time just after it. */
export function fromWall(shown: number): number {
	let at = shown - (wall(shown) - shown);
	at = shown - (wall(at) - at);
	return at;
}

/** "10:10" */
export const clock = (at: number): string =>
	format('clock', { hour: '2-digit', minute: '2-digit' }).format(at);
/** "Dec 16" */
export const day = (at: number): string =>
	format('day', { month: 'short', day: 'numeric' }).format(at);
/** "Wed, Dec 16, 10:10" */
export const when = (at: number): string =>
	`${format('week', { weekday: 'short' }).format(at)}, ${day(at)}, ${clock(at)}`;

/** "Dec 15, 00:00 to Dec 16, 14:40 EST" */
export function period(from: number, to: number, withZone = true): string {
	const same = day(from) === day(to) && to - from <= DAY;
	const end = same ? clock(to) : `${day(to)}, ${clock(to)}`;
	return `${day(from)}, ${clock(from)} to ${end}${withZone ? ' ' + shortZone(to) : ''}`;
}

function shortZone(at: number): string {
	const parts = format('zone', { timeZoneName: 'short' }).formatToParts(at);
	return parts.find((p) => p.type === 'timeZoneName')?.value ?? zone;
}

/** "40 s", "12 minutes", "3 hours", "14 days" */
export function length(seconds: number): string {
	const s = Math.max(0, Math.round(seconds));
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
	for (let shown = first; out.length <= most + 1; shown += step) {
		const at = fromWall(shown);
		if (at > to) break;
		if (at < from) continue;
		const midnight = shown % DAY === 0;
		out.push({ at, text: midnight ? day(at) : clock(at), day: midnight });
	}
	return out;
}

/** The text of an <input type="datetime-local">, in the zone of flo. */
export const toInput = (at: number): string => new Date(wall(at)).toISOString().slice(0, 16);
export function fromInput(text: string): number | null {
	if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d$/.test(text)) return null;
	const shown = Date.parse(text + ':00Z');
	return Number.isNaN(shown) ? null : fromWall(shown);
}
