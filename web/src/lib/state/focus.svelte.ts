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
import { learn } from './names.svelte.ts';
import * as own from './own.ts';
import * as move from './window.ts';
import {
	exact,
	isAbout,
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

class Focus {
	/** What the address says now. */
	readonly view: View = $derived(read(page.url.searchParams, own.find));
	readonly terms: Term[] = $derived(this.view.choices.map((c) => c.term));
	/** The period of the charts: a part of the whole one after a zoom. */
	readonly time: TimeRange = $derived(this.view.part ? exact(this.view.part) : this.view.whole);
	readonly steps: number = $derived(page.state.steps ?? 0);
	readonly empty: boolean = $derived(this.terms.length === 0);

	/** The selection for a question. `but` leaves out the terms of the field that the chart itself is about. */
	ask(but?: string): Schema['Focus'] {
		const { direction } = this.view;
		return {
			selection: but ? this.terms.filter((t) => !isAbout(t, but)) : this.terms,
			direction: direction === 'total' ? 'both' : direction,
			time: this.time
		};
	}

	/** The chosen values of a field, for the chart that dims the others. */
	picked(field: string): string[] {
		return this.terms
			.filter((t) => (t.op ?? 'is') === 'is' && isAbout(t, field))
			.flatMap((t) => t.values);
	}

	/** Each change is a step that Back undoes. `quiet` takes the place of the last one, as while dragging. */
	set(change: Partial<View>, quiet = false): void {
		const query = write({ ...this.view, ...change }, own.keep).toString();
		if (query === write(this.view, own.keep).toString()) return;
		void goto(page.url.pathname + (query ? '?' + query : ''), {
			replace: quiet,
			reset: false,
			state: { steps: this.steps + (quiet ? 0 : 1) },
			persistState: true
		});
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
		const at = this.view.choices.findIndex(
			(c) => (c.term.op ?? 'is') === 'is' && isAbout(c.term, field)
		);
		const rest = this.view.choices.filter(
			(c) => !((c.term.op ?? 'is') === 'is' && isAbout(c.term, field))
		);
		const term: Choice[] = values.length > 0 ? [{ term: { field, op: 'is', values } }] : [];
		this.set({ choices: rest.toSpliced(at < 0 ? rest.length : at, 0, ...term) });
	}

	/** Adds what the search box understood. */
	add(choices: Choice[]): void {
		const fresh = choices.filter((c) => !this.terms.some((t) => sameTerm(t, c.term)));
		this.set({ choices: [...this.view.choices, ...fresh] });
	}

	remove(term: Term): void {
		this.set({ choices: this.view.choices.filter((c) => !sameTerm(c.term, term)) });
	}

	/** Undoes the last step of this page. */
	back(): void {
		if (this.steps > 0) history.back();
	}

	clear(): void {
		const { direction, whole } = this.view;
		const query = write({ choices: [], direction, whole, part: null }, own.keep).toString();
		void goto(page.url.pathname + (query ? '?' + query : ''), {
			reset: false,
			state: { steps: this.steps + 1 },
			persistState: true
		});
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

	/** The address of another page with this selection. */
	href(path: string): string {
		const query = write(this.view, own.keep).toString();
		return path + (query ? '?' + query : '');
	}

	/** The address that shows a stored view, such as that of a share or an investigation. */
	hrefOf(path: string, stored: Schema['Focus'], extra: Choice[] = [], total = false): string {
		const view: View = {
			choices: [...(stored.selection ?? []).map((term) => ({ term })), ...extra],
			direction: total ? 'total' : (stored.direction ?? 'both'),
			whole: stored.time,
			part: null
		};
		const query = write(view, own.keep).toString();
		return path + (query ? '?' + query : '');
	}
}

export const focus = new Focus();
