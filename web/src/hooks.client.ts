/** Before the first page is drawn. A page that is loaded again, or that Back opens, has a state and keeps its address. */
import { begun } from '#lib/state/period.ts';

export function init(): void {
	const to = history.state === null ? begun(location) : null;
	if (to) history.replaceState(null, '', to);
}
