<script lang="ts">
	/** Gives several interfaces one role, for new flows or also for those that are stored. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import { plural } from '../format.ts';
	import { DAY, fromInput, toInput } from '../time.ts';
	import Editor from './Editor.svelte';
	import { roleChoices } from './words.ts';

	interface Props {
		rows: readonly Schema['Interface'][];
		role: Schema['InterfaceRole'];
		onclose: () => void;
		onsaved: () => void;
	}
	let { rows, role: first, onclose, onsaved }: Props = $props();
	let role = $state<string>(untrack(() => first));
	let again = $state(false);
	let from = $state(toInput(Date.now() - DAY));
	const since = $derived(fromInput(from));
	const stop = $derived(again && since === null);
	/** The first few by name: a list of 300 says nothing. */
	const NAMED = 4;
	const names = $derived(
		rows
			.slice(0, NAMED)
			.map((r) => `${r.router.name} ${r.name}`)
			.join(', ') + (rows.length > NAMED ? ` and ${rows.length - NAMED} more` : '')
	);
</script>

<Editor
	title="Give {plural(rows.length, 'interface')} a role"
	said="{plural(rows.length, 'interface')} changed."
	{onclose}
	{onsaved}
	{stop}
	send={(dry_run) =>
		api.POST('/interfaces/roles', {
			params: { query: { dry_run } },
			body: {
				interfaces: rows.map((r) => r.id),
				role: role as Schema['InterfaceRole'],
				...(again && since !== null ? { rebuild_from: new Date(since).toISOString() } : {})
			}
		})}
>
	{#snippet children(wrong)}
		<p>{names}</p>
		<Field
			label="On the far side is"
			bind:value={role}
			options={roleChoices}
			error={wrong.of('role')}
			help="The role decides whether the traffic that arrives counts. A wrong one counts it twice, or not at all."
		/>
		<Check
			label="Count stored flows again too"
			bind:checked={again}
			help="Without it only new flows change, and older totals stay as they are."
		/>
		{#if again}<Field
				label="From"
				type="datetime-local"
				required
				bind:value={from}
				error={stop ? 'Give a day and a time.' : wrong.of('rebuild_from')}
			/>{/if}
	{/snippet}
</Editor>

<style>
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
</style>
