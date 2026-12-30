/** The order of a list that the server sorts: a column of the contract, with - in front for the largest first. */
export class Order<O extends string> {
	#now = $state.raw<O | ''>('');
	readonly #changes: (was: O | '', to: O | '') => void;

	/** `changes` runs before each change. */
	constructor(first: O | '', changes: (was: O | '', to: O | '') => void) {
		this.#now = first;
		this.#changes = changes;
	}
	get now(): O | '' {
		return this.#now;
	}
	set now(to: O | '') {
		if (to === this.#now) return;
		this.#changes(this.#now, to);
		this.#now = to;
	}
}
