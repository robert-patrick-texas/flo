/** The names behind the IDs that groups and rules hold, and what there is to choose from. */
import { useGet } from '../ask/ask.ts';
import { allProviders, allSites } from './all.ts';
import type { Named, NameOf } from './facts.ts';
import { GROUP, LABEL } from './kinds.ts';

export interface Option {
	id: number;
	name: string;
	detail?: string;
	/** Why it cannot be chosen. */
	not?: string;
}
export interface Names {
	of: NameOf;
	/** undefined: the list is not here. */
	options: (kind: Named) => Option[] | undefined;
	/** A list did not come, so names are missing and there is less to choose from. */
	readonly failed: boolean;
}

export function useNames(): Names {
	const labels = useGet(() => [LABEL.path], LABEL.list);
	const groups = useGet(() => [GROUP.path], GROUP.list);
	const providers = useGet(() => ['/providers'], allProviders);
	const sites = useGet(() => ['sites', 'all-states'], allSites);
	const off = (enabled: boolean): { detail?: string } => (enabled ? {} : { detail: 'disabled' });
	const lists = $derived<Record<Named, Option[] | undefined>>({
		label: labels.data?.items.map((l) => ({ id: l.id, name: l.name, ...off(l.enabled) })),
		group: groups.data?.items.map((g) => ({ id: g.id, name: g.name, ...off(g.enabled) })),
		provider: providers.data?.items.map((p) => ({ id: p.id, name: p.name })),
		site: sites.data?.items.map((s) => ({ id: s.id, name: s.code, detail: s.name })),
		organization: undefined
	});
	const names = $derived(
		// eslint-disable-next-line svelte/prefer-svelte-reactivity -- made anew with each list
		new Map(
			Object.entries(lists).flatMap(([k, all]) => (all ?? []).map((o) => [`${k}:${o.id}`, o.name]))
		)
	);
	return {
		of: (kind, id) => names.get(`${kind}:${id}`) ?? `${kind} number ${id}`,
		options: (kind) => lists[kind],
		get failed() {
			return [labels, groups, providers, sites].some((q) => q.error !== null);
		}
	};
}
