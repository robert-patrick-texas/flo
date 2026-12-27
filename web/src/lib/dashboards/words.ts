/** Words that several pages of the dashboards say. */
import type { Trouble } from '../frame/states.ts';
import { WHO } from '../state/session.svelte.ts';

export const ROLE_NEEDED: Trouble = {
	refused: true,
	title: `Only ${WHO.operator} can make and change dashboards.`,
	next: 'An admin can give you this role, under Admin, Users.'
};
