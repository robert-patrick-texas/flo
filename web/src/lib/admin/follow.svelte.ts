/** Runs when a value that was there becomes another one. The first value is no change. */
export function onChange<T>(value: () => T | undefined, then: () => void): void {
	let before: T | undefined;
	$effect(() => {
		const now = value();
		if (now === undefined) return;
		const other = before !== undefined && now !== before;
		before = now;
		if (other) then();
	});
}
