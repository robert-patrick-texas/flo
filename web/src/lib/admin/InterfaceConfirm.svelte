<script lang="ts">
	/** Confirms where some interfaces are measured, or turns the proposals down. First flo says what that would do. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import Check from '../forms/Check.svelte';
	import { plural } from '../format.ts';
	import Editor from './Editor.svelte';
	import { measuredName } from './measured.ts';

	interface Props {
		/** All with the same proposal, and not more than one request takes. */
		rows: readonly Schema['MeasuredProposal'][];
		dismiss: boolean;
		onclose: () => void;
		onsaved: () => void;
	}
	let { rows, dismiss, onclose, onsaved }: Props = $props();
	const measured = untrack(() => rows[0]?.propose ?? 'leaving');
	let again = $state(false);
	const what = $derived(plural(rows.length, 'interface'));
	const NAMED = 6;
	const names = $derived(
		rows
			.slice(0, NAMED)
			.map((p) => `${p.router.name} ${p.interface.name}`)
			.join(', ') + (rows.length > NAMED ? ` and ${rows.length - NAMED} more` : '')
	);
</script>

<Editor
	title={dismiss ? `Turn down ${plural(rows.length, 'proposal')}` : `Confirm for ${what}`}
	said={dismiss
		? 'Turned down. flo proposes it again when the role changes.'
		: `${what} changed: ${measuredName(measured)}.`}
	main={dismiss ? 'Turn down' : 'Confirm'}
	{onclose}
	{onsaved}
	send={(dry_run) =>
		api.POST('/interfaces/measured', {
			params: { query: { dry_run } },
			body: {
				interfaces: rows.map((p) => Number(p.interface.id)),
				measured,
				...(dismiss ? { dismiss } : { rebuild: again })
			}
		})}
>
	<p>{names}</p>
	{#if dismiss}
		<p>Nothing changes at these interfaces. flo proposes it again when one gets another role.</p>
	{:else}
		<p>What arrives there is then measured: <strong>{measuredName(measured)}</strong>.</p>
		<Check
			label="Count stored flows again too"
			bind:checked={again}
			help="As far back as flo keeps them. Without it only new flows change."
		/>
	{/if}
</Editor>

<style>
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
	strong {
		color: var(--ink);
	}
</style>
