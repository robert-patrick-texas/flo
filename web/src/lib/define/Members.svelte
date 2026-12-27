<script lang="ts">
	/** What a group includes, or what it leaves out. Everything in it adds up. */
	import type { Schema } from '../api/client.ts';
	import Check from '../forms/Check.svelte';
	import type { Wrong } from '../forms/wrong.svelte.ts';
	import Choose from './Choose.svelte';
	import { className } from './facts.ts';
	import Listed from './Listed.svelte';
	import type { Names, Option } from './names.svelte.ts';
	import { readRanges } from './ranges.ts';

	interface Props {
		label: string;
		/** "includes" or "excludes" */
		field: string;
		members: Schema['GroupMembers'];
		set: (change: Partial<Schema['GroupMembers']>) => void;
		names: Names;
		wrong: Wrong;
		/** Why another group cannot be in this one. */
		circle: (id: number) => string | undefined;
	}
	let { label, field, members, set, names, wrong, circle }: Props = $props();
	/** threat and watched are not here: everyone sees a group, and the API refuses them. */
	const CLASSES = ['extranet', 'internal', 'internet'];
	const groups = $derived(
		names.options('group').map((o): Option => {
			const not = circle(o.id);
			return not ? { ...o, not } : o;
		})
	);
	const sections = $derived([
		...(
			[
				['Group', 'groups', 'group', groups],
				['Label', 'labels', 'label', names.options('label')],
				['Provider', 'providers', 'provider', names.options('provider')],
				['Site', 'sites', 'site', names.options('site')]
			] as const
		).map(([name, key, kind, options]) => ({
			name,
			options,
			chosen: members[key] ?? [],
			set: (ids: number[]) => set({ [key]: ids }),
			of: (id: number) => names.of(kind, id)
		})),
		{
			name: 'Class',
			options: CLASSES.map((c, id) => ({ id, name: className(c) })),
			chosen: (members.classes ?? []).map((c) => CLASSES.indexOf(c)),
			set: (ids: number[]) => set({ classes: ids.map((i) => CLASSES[i] ?? '') }),
			of: (id: number) => className(CLASSES[id] ?? '')
		}
	]);
	const parts = ['groups', 'labels', 'providers', 'sites', 'classes'];
	const error = $derived(parts.map((p) => wrong.of(`${field}.${p}`)).find(Boolean));
</script>

<fieldset>
	<legend>{label}</legend>
	<Check
		label="Enterprise addresses"
		help="Every address that is not outside"
		bind:checked={() => members.enterprise ?? false, (enterprise) => set({ enterprise })}
	/>
	<Choose label="Groups, labels, providers, sites, classes" {sections} {error} />
	<Listed
		label="Address ranges"
		rows={2}
		read={readRanges}
		error={wrong.of(`${field}.prefixes`)}
		bind:value={() => members.prefixes, (prefixes) => set({ prefixes: prefixes ?? [] })}
	/>
</fieldset>

<style>
	fieldset {
		display: grid;
		gap: 12px;
		min-width: 0;
		margin: 0;
		padding: 10px 14px 14px;
		border: 1px solid var(--border);
		border-radius: var(--corner);
	}
	legend {
		padding: 0 6px;
		font-size: 13px;
		font-weight: 600;
	}
</style>
