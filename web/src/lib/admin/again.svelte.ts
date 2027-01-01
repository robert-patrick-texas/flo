/** Whether a change counts stored flows again, and from when. CountAgain.svelte asks for it. */
import { plural } from '../format.ts';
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

/** What counting the past again would change. The number is that of the chosen interfaces alone: others come along, and nobody has counted those. */
export const recounts = (records: number): string =>
	`${plural(records, 'stored record')} of these interfaces would count in another way. Counting the past again also corrects the other routers of the site. It can also correct earlier changes elsewhere that nobody counted.`;
