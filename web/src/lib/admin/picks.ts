/** The rows of a list that a person chose. */
import { SvelteSet } from 'svelte/reactivity';

export class Picks extends SvelteSet<number> {
	toggle(id: number): void {
		if (!this.delete(id)) this.add(id);
	}
	only(ids: readonly number[]): void {
		this.clear();
		for (const id of ids) this.add(id);
	}
}
