/** Which page is on show, and when the next one comes. */

/** docs/design/components.md, "Wall display". */
export const SECONDS = 20;
/** The next page is made so long before its turn, so that its charts are drawn when it comes. */
const AHEAD = 6;

export class Turns {
	paused = $state(false);
	/** It only grows, so that a page with several sheets shows another one each time. */
	turn = $state(0);
	#left = $state(SECONDS);
	readonly #count: () => number;
	constructor(count: () => number) {
		this.#count = count;
	}
	get count(): number {
		return this.#count();
	}
	get at(): number {
		return this.count === 0 ? 0 : this.turn % this.count;
	}
	/** The page that is made already, or -1. */
	get next(): number {
		return this.count > 1 && !this.paused && this.#left <= AHEAD ? (this.at + 1) % this.count : -1;
	}
	/** How often all pages were on show before this one. */
	get round(): number {
		return this.count === 0 ? 0 : Math.floor(this.turn / this.count);
	}
	go(by: 1 | -1): void {
		// A page before the first one is the last one, of a round that never was.
		this.turn = this.turn + by < 0 ? Math.max(0, this.count - 1) : this.turn + by;
		this.#left = SECONDS;
	}
	/** Once a second. */
	tick(): void {
		if (this.count < 2 || this.paused) return;
		this.#left--;
		if (this.#left <= 0) this.go(1);
	}
	pause(): void {
		this.paused = !this.paused;
		this.#left = SECONDS;
	}
}
