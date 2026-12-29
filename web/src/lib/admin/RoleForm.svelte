<script lang="ts">
	/** Gives several interfaces one role, and says where they are measured, for new flows or also for those that are stored. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import Field from '../forms/Field.svelte';
	import { plural } from '../format.ts';
	import { Again } from './again.svelte.ts';
	import CountAgain from './CountAgain.svelte';
	import Editor from './Editor.svelte';
	import { MEASURED, measuredHelp } from './measured.ts';
	import { roleChoices } from './words.ts';

	interface Props {
		rows: readonly Schema['Interface'][];
		role: Schema['InterfaceRole'];
		onclose: () => void;
		onsaved: () => void;
	}
	let { rows, role: first, onclose, onsaved }: Props = $props();
	let role = $state<string>(untrack(() => first));
	/** Empty where the interfaces differ: then each one stays as it is. */
	let measured = $state<string>(
		untrack(() =>
			rows.every((r) => r.measured === rows[0]?.measured) ? (rows[0]?.measured ?? '') : ''
		)
	);
	const again = new Again();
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
	stop={again.wrong !== undefined}
	send={(dry_run) =>
		api.POST('/interfaces/roles', {
			params: { query: { dry_run } },
			body: {
				interfaces: rows.map((r) => r.id),
				role: role as Schema['InterfaceRole'],
				...(measured === '' ? {} : { measured: measured as Schema['Measured'] }),
				...(again.since === undefined ? {} : { rebuild_from: again.since })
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
		<Field
			label="What arrives there is measured"
			bind:value={measured}
			options={measured === '' ? [{ value: '', name: 'Not changed' }, ...MEASURED] : MEASURED}
			error={wrong.of('measured')}
			help={measuredHelp}
		/>
		<CountAgain {again} error={wrong.of('rebuild_from')} />
	{/snippet}
</Editor>

<style>
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
</style>
