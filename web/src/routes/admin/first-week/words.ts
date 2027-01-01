/** The words of First week. */
import type { Schema } from '#lib/api/client.ts';

type Check = Schema['RouterCheck'];
type Row = Schema['RouterChecks'];
/** In the order of the columns. */
export const CHECKS: readonly { id: Check['id']; name: string }[] = [
	{ id: 'sends', name: 'Sends' },
	{ id: 'fields', name: 'Fields' },
	{ id: 'timeouts', name: 'Timeouts' },
	{ id: 'clock', name: 'Clock' },
	{ id: 'loss', name: 'Loss' },
	{ id: 'roles', name: 'Roles and direction' },
	{ id: 'counted-once', name: 'Counted once' },
	{ id: 'bytes', name: 'Bytes' }
];
export const nameOf = (id: Check['id']): string => CHECKS.find((c) => c.id === id)?.name ?? id;
export const STATES: Record<Check['state'], { mark: string; name: string }> = {
	good: { mark: '✓', name: 'Good' },
	fix: { mark: '▲', name: 'Fix' },
	unknown: { mark: '', name: 'Not known' }
};
export const toFix = (r: Row): Check[] => r.checks.filter((c) => c.state === 'fix');

/**
 * Good needs no more words, but for what flo cannot know of the loss: that is the second sentence. A number that a limit judged has its limits
 * beside it, in each state.
 */
export function says(c: Check): string {
	if (c.id === 'bytes') return c.text;
	const [first = '', second = ''] = c.text.split('. ');
	if (c.state !== 'good') return first;
	return c.id === 'loss' ? second : '';
}

/** The headline: how many need a fix. news: only new routers are shown. */
export function headline(list: Schema['RouterChecksList'], news: boolean): string {
	const routers = `${news ? 'new ' : ''}router${list.total === 1 ? '' : 's'}`;
	if (list.total === 0) return `No ${news ? 'new ' : ''}router`;
	if (list.fix === 0) return `No ${news ? 'new ' : ''}router needs a fix`;
	return `${list.fix} of ${list.total} ${routers} ${list.fix === 1 ? 'needs' : 'need'} a fix`;
}
/** What is to fix at a router. */
export function fixes(r: Row): string {
	const n = toFix(r).length;
	return `${r.router.name}: ${n === 0 ? 'nothing' : n === 1 ? '1 thing' : `${n} things`} to fix`;
}
