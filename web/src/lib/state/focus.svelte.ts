/**
 * The one selection. Every page and chart reads it, and the address of the page is where it lives: Back, a bookmark
 * and a second tab work as in any site.
 *
 *     focus.toggle('app', '106', 'Backup')        a click in a chart
 *     focus.ask('app')                            for a chart by application: all but the terms about applications
 *     <a href={focus.href('/dashboards')}>        to another page, with the same selection
 */
import { goto } from '$app/navigation';
import { page } from '$app/state';
import type { Schema } from '../api/client.ts';
import { rooted } from '../root.ts';
import { learn, learnFrom } from './names.svelte.ts';
import { notices } from './notices.svelte.ts';
import * as own from './own.ts';
import * as move from './window.ts';
import {
	exact,
	isChosen,
	plain,
	MOST_TERMS,
	read,
	sameTerm,
	write,
	type Choice,
	type Direction,
	type Part,
	type Term,
	type TimeRange,
	type View
} from './terms.ts';

/** The names that terms.ts gives to the parts of a view. */
const OWN = new Set(['is', 'not', 'over', 'under', 'own', 'dir', 't', 'z']);

interface Stored {
	/** Terms that came from its search text. */
	extra?: Choice[];
	total?: boolean;
	options?: Record<string, string>;
}

function tail(view: View, options: Record<string, string>): string {
	const query = write(view, own.keep);
	for (const [name, value] of Object.entries(options)) query.set(name, value);
	const text = query.toString();
	return text === '' ? '' : '?' + text;
}

class Focus {
	/** What the address says now. */
	readonly view: View = $derived(read(page.url.searchParams, own.find));
	readonly terms: Term[] = $derived(this.view.choices.map((c) => c.term));
	/** The period of the charts: a part of the whole one after a zoom. */
	readonly time: TimeRange = $derived(this.view.part ? exact(this.view.part) : this.view.whole);
	readonly steps: number = $derived(page.state.steps ?? 0);
	readonly empty: boolean = $derived(this.terms.length === 0);
	/** The one direction that the page is about, if it is. */
	readonly oneWay: 'in' | 'out' | undefined = $derived(
		this.view.direction === 'in' || this.view.direction === 'out' ? this.view.direction : undefined
	);

	/**
	 * The selection for a question. `but` leaves out what was chosen of the field that the chart itself is about. What was
	 * excluded stays out of every chart.
	 */
	ask(but?: string): Schema['Focus'] {
		const { direction } = this.view;
		return {
			selection: but ? this.terms.filter((t) => !isChosen(t, but)) : this.terms,
			direction: direction === 'total' ? 'both' : direction,
			time: this.time
		};
	}

	/** The chosen values of a field, for the chart that dims the others. */
	picked(field: string): string[] {
		return this.terms.filter((t) => isChosen(t, field)).flatMap((t) => t.values);
	}

	/** What a page keeps in its address beside the selection, such as "split" for two charts. */
	option(name: string): string | null {
		return page.url.searchParams.get(name);
	}

	/** null takes it away. A choice of how to draw is no step to undo. */
	setOption(name: string, value: string | null): void {
		const others = Object.entries(this.options()).filter(([k]) => k !== name);
		const options = value === null ? others : [...others, [name, value]];
		this.#go(this.view, Object.fromEntries(options) as Record<string, string>, true);
	}

	options(): Record<string, string> {
		return Object.fromEntries([...page.url.searchParams.entries()].filter(([k]) => !OWN.has(k)));
	}

	#go(view: View, options: Record<string, string>, quiet: boolean): void {
		const to = page.url.pathname + tail(view, options);
		if (to === page.url.pathname + page.url.search) return;
		void goto(to, {
			replace: quiet,
			reset: false,
			state: { steps: this.steps + (quiet ? 0 : 1) },
			persistState: true
		});
	}

	/**
	 * Each change is a step that Back undoes. `quiet` takes the place of the last one, as while dragging. False: the selection
	 * is full, and the person was told.
	 */
	set(change: Partial<View>, quiet = false): boolean {
		if ((change.choices?.length ?? 0) > MOST_TERMS) {
			notices.say(`A selection has ${MOST_TERMS} terms at most. Take one away first.`, {
				bad: true
			});
			return false;
		}
		// A chart by server has a row for the traffic without one, and the API cannot select that.
		if (
			change.choices?.some((c) => plain(c.term.field) === 'server' && c.term.values.includes('0'))
		) {
			notices.say('Traffic without a server cannot be chosen.');
			return false;
		}
		this.#go({ ...this.view, ...change }, this.options(), quiet);
		return true;
	}

	/** A click on one value: only this one, or none when it was the only one. `add` keeps the others too. */
	toggle(field: string, id: string, name?: string, add = false): void {
		if (name) learn(field, id, name);
		const was = this.picked(field);
		const values = add
			? was.includes(id)
				? was.filter((v) => v !== id)
				: [...was, id]
			: was.length === 1 && was[0] === id
				? []
				: [id];
		this.choose(field, values);
	}

	/** Exactly these values of a field. None: the field is not a part of the selection. */
	choose(field: string, values: string[]): void {
		const at = this.view.choices.findIndex((c) => isChosen(c.term, field));
		const rest = this.view.choices.filter((c) => !isChosen(c.term, field));
		const term: Choice[] = values.length > 0 ? [{ term: { field, op: 'is', values } }] : [];
		this.set({ choices: rest.toSpliced(at < 0 ? rest.length : at, 0, ...term) });
	}

	/** Adds what the search box understood. False: there is no room. */
	add(choices: Choice[]): boolean {
		for (const { term, label } of choices) learnFrom(term, label);
		const fresh = choices.filter((c) => !this.terms.some((t) => sameTerm(t, c.term)));
		return this.set({ choices: [...this.view.choices, ...fresh] });
	}

	remove(term: Term): void {
		this.set({ choices: this.view.choices.filter((c) => !sameTerm(c.term, term)) });
	}

	/** Takes the key of private terms that this tab does not have out of the address. */
	forget(): void {
		const { choices, direction, whole, part } = this.view;
		this.#go({ choices, direction, whole, part }, this.options(), true);
	}

	/** Undoes the last step of this page. */
	back(): void {
		if (this.steps > 0) history.back();
	}

	clear(): void {
		const { direction, whole } = this.view;
		this.#go({ choices: [], direction, whole, part: null }, this.options(), false);
	}

	setDirection(direction: Direction): void {
		this.set({ direction });
	}

	/** A new whole period. A zoom ends with it. */
	setWhole(whole: TimeRange): void {
		this.set({ whole, part: null });
	}

	/** Shows a part of the whole period, or all of it with null. */
	zoom(part: Part | null, quiet = false): void {
		this.set({ part }, quiet);
	}

	moved(by: 'earlier' | 'later' | 'in' | 'out', now: Part, windows: move.Windows): void {
		this.set(
			by === 'in'
				? move.zoomIn(now, windows)
				: by === 'out'
					? move.zoomOut(now, windows)
					: move.shift(now, by === 'later' ? 1 : -1, windows)
		);
	}

	/** The address of another page with this selection. `path` is the one inside flo. */
	href(path: string, options: Record<string, string> = {}): string {
		return rooted(path) + tail(this.view, options);
	}

	/** The address that shows a stored view, such as that of a share or an investigation. */
	hrefOf(path: string, stored: Schema['Focus'], more: Stored = {}): string {
		return (
			rooted(path) +
			tail(
				{
					choices: [...(stored.selection ?? []).map((term) => ({ term })), ...(more.extra ?? [])],
					direction: more.total ? 'total' : (stored.direction ?? 'both'),
					whole: stored.time,
					part: null
				},
				more.options ?? {}
			)
		);
	}
}

export const focus = new Focus();
