/** What a wall screen asks beside the questions of its dashboard. */
import { api, type Schema } from '../api/client.ts';
import { useGet } from '../ask/ask.ts';

export type WallSite = Schema['WallSite'];

/** Every site with its place. A display token may not read the list of sites, so the wall has a route of its own. */
export const useWallSites = () =>
	useGet(
		() => ['sites', 'wall'],
		(signal) => api.GET('/wall/sites', { signal })
	);
/** The key begins like that of every list of alerts, so a new alert is here at once. */
export const useNeedsALook = () =>
	useGet(
		() => ['alerts', 'wall'],
		(signal) => api.GET('/wall/today', { signal })
	);

/** The names in the selections of a dashboard. A person looks each one up, and a display token may not. */
export const useWallNames = (dashboard: () => number, when: () => boolean) =>
	useGet(
		() => ['wall-names', dashboard()],
		(signal) => api.GET('/wall/names', { params: { query: { dashboard: dashboard() } }, signal }),
		when
	);
