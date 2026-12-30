<script lang="ts">
	/** Forgets looked-up names, all or those of a range. First it says how many go. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { tick } from 'svelte';
	import { answer, api } from '#lib/api/client.ts';
	import Buttons from '#lib/forms/Buttons.svelte';
	import Dialog from '#lib/forms/Dialog.svelte';
	import Field from '#lib/forms/Field.svelte';
	import { once } from '#lib/forms/once.ts';
	import { Wrong } from '#lib/forms/wrong.svelte.ts';
	import { count, plural } from '#lib/format.ts';
	import { notices } from '#lib/state/notices.svelte.ts';

	let { onclose }: { onclose: () => void } = $props();
	const client = useQueryClient();
	const wrong = new Wrong();
	let typed = $state('');
	const range = $derived(typed.trim());
	/** How many go, and of which range. Another range asks again. */
	let checked = $state.raw<{ range: string; names: number } | null>(null);
	const would = $derived(checked?.range === range ? checked.names : null);
	let said = $state<HTMLElement>();

	async function clear(of: string, dry_run: boolean): Promise<number> {
		const query = { params: { query: { dry_run } }, body: of ? { range: of } : {} };
		return (await answer(api.POST('/host-names/clear', query))).names;
	}
	async function submit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		const of = range;
		if (would === null) {
			await wrong.during(async () => void (checked = { range: of, names: await clear(of, true) }));
			// A second Enter in the field would clear what nobody has read.
			await tick();
			said?.focus();
			return;
		}
		let gone = 0;
		const done = await wrong.during(async () => void (gone = await clear(of, false)));
		if (!done) return void (checked = null);
		void client.invalidateQueries();
		notices.say(`${plural(gone, 'looked-up name is', 'looked-up names are')} cleared.`);
		onclose();
	}
</script>

<Dialog title="Clear looked-up names?" {onclose}>
	<form onsubmit={submit} {...once}>
		<Field
			label="Only in this range"
			maxlength={50}
			bind:value={typed}
			error={wrong.of('range')}
			help="Such as 192.0.2.0/24. Empty: all of them."
		/>
		<div role="status" tabindex="-1" bind:this={said}>
			{#if would === 0}
				No looked-up name is there. While lookups are on, you can clear all the same: flo then asks
				again where a name server had no name. Else it waits up to a day.
			{:else if would !== null}
				<b>{plural(would, 'looked-up name goes', 'looked-up names go')}.</b> Given names stay. While lookups
				are on, flo asks again for hosts with traffic.
			{/if}
		</div>
		<Buttons
			main={would === null ? 'Check' : would === 0 ? 'Clear' : `Clear ${count(would)}`}
			working={would === null ? 'Checking' : 'Clearing'}
			{wrong}
			danger={would !== null}
			oncancel={onclose}
		/>
	</form>
</Dialog>

<style>
	form {
		display: grid;
		gap: 16px;
	}
	div:empty {
		display: none;
	}
</style>
