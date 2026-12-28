/** Whether a change counts stored flows again, and from when. CountAgain.svelte asks for it. */
import { DAY, toInput } from '../time.ts';
import { moment } from './words.ts';

export class Again {
	on = $state(false);
	from = $state(toInput(Date.now() - DAY));
	/** As the API takes it. undefined: only new flows change. */
	readonly since = $derived(this.on ? moment(this.from) : undefined);
	/** What is wrong with the time. */
	readonly wrong = $derived(
		this.on && this.since === undefined ? 'Give a day and a time.' : undefined
	);
}
