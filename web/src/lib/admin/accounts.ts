/** What each role may do, in the words of a form. */
import type { Schema } from '../api/client.ts';

export const ACCOUNT_ROLES: readonly { value: Schema['AccountRole']; name: string }[] = [
	{ value: 'read-only', name: 'Read-only: looks, shares and exports' },
	{ value: 'operator', name: 'Operator: also changes definitions, dashboards and alert rules' },
	{ value: 'admin', name: 'Admin: everything' }
];
export const ROLE_NAME: Record<Schema['AccountRole'], string> = {
	'read-only': 'Read-only',
	operator: 'Operator',
	admin: 'Admin'
};
