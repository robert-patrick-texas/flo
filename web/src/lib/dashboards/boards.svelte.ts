/** Reading and changing dashboards. Every page that shows one asks again after a change. */
import { answer, api, type Schema } from '../api/client.ts';
import { useGet } from '../ask/ask.ts';
import type { Input } from './file.ts';

export type Dashboard = Schema['Dashboard'];

const turn = $state({ n: 0 });
/** Something was saved, so what the pages hold is old. */
export const changed = (): void => void turn.n++;
/** A part of the key of each question about dashboards. */
export const turns = (): number => turn.n;

export const useDashboard = (id: () => number | null) =>
	useGet(
		() => ['dashboards', id(), turn.n],
		(signal) => api.GET('/dashboards/{id}', { params: { path: { id: id() ?? 0 } }, signal }),
		() => id() !== null
	);
export const useTemplates = () =>
	useGet(
		() => ['dashboard-templates'],
		(signal) => api.GET('/dashboard-templates', { signal })
	);
export const useVersions = (id: () => number, when: () => boolean) =>
	useGet(
		() => ['history', 'dashboard', id(), turn.n],
		(signal) =>
			api.GET('/history/{kind}/{id}', {
				params: { path: { kind: 'dashboard', id: id() } },
				signal
			}),
		when
	);

/** The number in the address of the page. null: it is none. */
export const idIn = (text: string | undefined): number | null =>
	/^[1-9]\d{0,14}$/.test(text ?? '') ? Number(text) : null;

export const asInput = (d: Dashboard, change: Partial<Input> = {}): Input => ({
	name: d.name,
	shared: d.shared,
	content: d.content,
	enabled: d.enabled,
	...change
});

export async function store(id: number | null, revision: number, body: Input): Promise<Dashboard> {
	const saved = await answer(
		id === null
			? api.POST('/dashboards', { body })
			: api.PUT('/dashboards/{id}', { params: { path: { id }, query: { revision } }, body })
	);
	changed();
	return saved as Dashboard;
}
export async function removeBoard(d: Dashboard): Promise<void> {
	await answer(
		api.DELETE('/dashboards/{id}', {
			params: { path: { id: d.id }, query: { revision: d.revision } }
		})
	);
	changed();
}

/** A file that a person chose, on its way from the list to the editor. */
export const handed: { file: Pick<Input, 'name' | 'content'> | null } = { file: null };
