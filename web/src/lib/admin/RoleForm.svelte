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
		/** The one that a person chose these interfaces by. Without it the form begins with what they have. */
		role: Schema['InterfaceRole'] | undefined;
		onclose: () => void;
		onsaved: () => void;
	}
	let { rows, role: first, onclose, onsaved }: Props = $props();
	/** Empty where the interfaces differ: then each one stays as it is. */
	const common = (of: (r: Schema['Interface']) => string): string =>
		rows.every((r) => of(r) === of(rows[0] ?? r)) && rows[0] ? of(rows[0]) : '';
	let role = $state<string>(untrack(() => first ?? common((r) => r.role)));
	let measured = $state<string>(untrack(() => common((r) => r.measured)));
	const stays = [{ value: '', name: 'Not changed' }];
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
	stop={again.wrong !== undefined || (role === '' && measured === '')}
	send={(dry_run) =>
		api.POST('/interfaces/roles', {
			params: { query: { dry_run } },
			body: {
				interfaces: rows.map((r) => r.id),
				...(role === '' ? {} : { role: role as Schema['InterfaceRole'] }),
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
			options={[...stays, ...roleChoices]}
			error={wrong.of('role')}
			help="The role decides whether the traffic that arrives counts. A wrong one counts it twice, or not at all."
		/>
		<Field
			label="What arrives there is measured"
			bind:value={measured}
			options={[...stays, ...MEASURED]}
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
