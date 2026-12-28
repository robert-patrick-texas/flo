/** Before the first page is drawn. A page that is loaded again, or that Back opens, has a state and keeps its address. */
import { pathIn, rooted } from '#lib/root.ts';
import { begun } from '#lib/state/period.ts';

export function init(): void {
	const at = { pathname: pathIn(location.pathname), search: location.search };
	const to = history.state === null ? begun(at) : null;
	if (to) history.replaceState(null, '', rooted(to));
}
