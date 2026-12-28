/**
 * Keeps the screen on while a page stands: no screensaver, no sleep. For dashboards, which people watch without a touch.
 * The browser takes the lock back when nobody can see the page. It gives none without HTTPS, or to save its battery: the
 * screen then sleeps as always, and the next try comes in a minute.
 */
const AGAIN = 60_000;

/** Use it as an effect: `$effect(keepAwake)`. What it gives back lets the screen sleep again. */
export function keepAwake(): () => void {
	let lock: WakeLockSentinel | undefined;
	let asking = false;
	let over = false;
	async function take(): Promise<void> {
		if (asking || document.hidden || !('wakeLock' in navigator) || lock?.released === false) return;
		asking = true;
		lock = await navigator.wakeLock.request('screen').catch(() => undefined);
		asking = false;
		if (over) void lock?.release();
	}
	const seen = (): void => void take();
	document.addEventListener('visibilitychange', seen);
	const timer = setInterval(seen, AGAIN);
	seen();
	return () => {
		over = true;
		clearInterval(timer);
		document.removeEventListener('visibilitychange', seen);
		void lock?.release();
	};
}
