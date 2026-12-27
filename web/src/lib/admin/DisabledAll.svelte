<script lang="ts">
	/** Enables or deletes all that the list shows. First it says what it would do, and what stays because something uses it. */
	import { onMount } from 'svelte';
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '../api/client.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Dialog from '../forms/Dialog.svelte';
	import Field from '../forms/Field.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import { plural } from '../format.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { notices } from '../state/notices.svelte.ts';

	interface Props {
		action: 'enable' | 'delete';
		filter: Pick<Schema['DisabledAction'], 'kind' | 'older_than_days'>;
		onclose: () => void;
	}
	let { action, filter, onclose }: Props = $props();
	const client = useQueryClient();
	const wrong = new Wrong();
	let would = $state.raw<Schema['DisabledResult'] | null>(null);
	let reason = $state('');
	const body = $derived<Schema['DisabledAction']>({
		action,
		...filter,
		...(reason.trim() ? { reason: reason.trim() } : {})
	});
	const gone = $derived(action === 'delete');

	const look = (): Promise<boolean> =>
		wrong.during(async () => {
			would = await answer(api.POST('/disabled', { params: { query: { dry_run: true } }, body }));
		});
	// Once. An effect would run again with each change of its own state.
	onMount(() => void look());

	async function go(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!would) return void (await look());
		// What the list above shows, and nothing that someone disabled since.
		const things = [...would.done, ...would.kept].map(({ kind, id }) => ({ kind, id }));
		let did: Schema['DisabledResult'] | undefined;
		const done = await wrong.during(async () => {
			did = await answer(api.POST('/disabled', { body: { ...body, things } }));
		});
		if (!done || !did) return;
		void client.invalidateQueries();
		notices.say(
			`${plural(did.done.length, 'object')} ${gone ? 'deleted' : 'enabled'}.` +
				(did.kept.length > 0 ? ` ${did.kept.length} stayed: something uses them.` : '')
		);
		onclose();
	}
</script>

{#snippet names(list: readonly Schema['Disabled'][])}
	<ul>
		{#each list as d (`${d.kind} ${d.id}`)}<li>
				{d.name}
				<small>
					{d.kind}{d.used_by.length > 0
						? `, used by ${d.used_by.map((r) => r.name).join(', ')}`
						: ''}
				</small>
			</li>{/each}
	</ul>
{/snippet}

<Dialog title={gone ? 'Delete all in this list?' : 'Enable all in this list?'} {onclose}>
	<form onsubmit={go}>
		{#if would}
			<b>{plural(would.done.length, 'object')} would be {gone ? 'deleted' : 'enabled'}</b>
			{@render names(would.done)}
			{#if would.kept.length > 0}
				<b>{plural(would.kept.length, 'object')} would stay, because something uses them</b>
				{@render names(would.kept)}
			{/if}
			{#if gone}<Field
					label="Reason"
					required
					maxlength={500}
					bind:value={reason}
					error={wrong.of('reason')}
					help="It stands in the audit. What is deleted cannot come back."
				/>{/if}
		{:else if wrong.busy}<Waiting rows={4} />{/if}
		<Buttons
			main={!would
				? 'Try again'
				: gone
					? `Delete ${would.done.length}`
					: `Enable ${would.done.length}`}
			working={!would ? 'Looking' : gone ? 'Deleting' : 'Enabling'}
			{wrong}
			danger={gone}
			disabled={would?.done.length === 0}
			oncancel={onclose}
		/>
	</form>
</Dialog>

<style>
	form {
		display: grid;
		gap: 12px;
	}
	ul {
		max-height: 220px;
		margin: 0;
		padding-left: 18px;
		overflow: auto;
	}
	small {
		color: var(--ink-muted);
	}
</style>
