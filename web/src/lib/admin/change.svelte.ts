/** A change that the API can refuse because something still uses the thing: then it says what does. */
import { ApiProblem, type Schema } from '../api/client.ts';
import { Wrong } from '../forms/wrong.svelte.ts';

export class Change extends Wrong {
	usedBy = $state.raw<Schema['Ref'][]>([]);

	override async during(change: () => Promise<void>): Promise<boolean> {
		return super.during(async () => {
			this.usedBy = [];
			try {
				await change();
			} catch (e) {
				if (e instanceof ApiProblem) this.usedBy = e.problem.used_by ?? [];
				throw e;
			}
		});
	}
}
