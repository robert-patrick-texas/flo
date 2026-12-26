/**
 * What is wrong in a form, as the API said it: beside its field where it names one, and above the buttons else.
 *
 *     const wrong = new Wrong();
 *     await wrong.during(async () => { await answer(api.PUT(...)); close(); });
 */
import { ApiProblem } from '../api/client.ts';

export class Wrong {
	/** True while the server works on it: the button waits. */
	busy = $state(false);
	#problem = $state.raw<ApiProblem | null>(null);
	// eslint-disable-next-line svelte/prefer-svelte-reactivity -- filled while the form is drawn
	#shown = new Set<string>();

	/** The mistake of a field. "rules" also gets those of "rules.0.ports". */
	of(field: string): string | undefined {
		this.#shown.add(field);
		const all = this.#problem?.problem.fields ?? [];
		return all.find((f) => f.field === field || f.field.startsWith(field + '.'))?.message;
	}

	/** What no field of the form shows. */
	get rest(): string | undefined {
		if (!this.#problem) return undefined;
		const { fields = [], title, next } = this.#problem.problem;
		const placed = (name: string): boolean =>
			[...this.#shown].some((s) => name === s || name.startsWith(s + '.'));
		const left = fields.filter((f) => !placed(f.field)).map((f) => f.message);
		if (fields.length > 0 && left.length === 0) return undefined;
		return left.length > 0 ? left.join(' ') : `${title} ${next}`;
	}

	/** Runs a change. Gives true when it worked. */
	async during(change: () => Promise<void>): Promise<boolean> {
		if (this.busy) return false;
		this.busy = true;
		this.#problem = null;
		try {
			await change();
			return true;
		} catch (e) {
			if (!(e instanceof ApiProblem)) throw e;
			this.#problem = e;
			return false;
		} finally {
			this.busy = false;
		}
	}
}
