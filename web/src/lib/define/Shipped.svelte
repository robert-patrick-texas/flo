<script lang="ts">
	/** Back to the rules that came with flo. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '../api/client.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Dialog from '../forms/Dialog.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import { notices } from '../state/notices.svelte.ts';
	let { category }: { category: Schema['Category'] } = $props();
	const client = useQueryClient();
	const wrong = new Wrong();
	let open = $state(false);
	async function reset(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		const ok = await wrong.during(async () => {
			await answer(api.POST('/categories/{id}/reset', { params: { path: { id: category.id } } }));
		});
		if (!ok) return;
		notices.say(`${category.name} has the rules that came with flo again.`);
		open = false;
		void client.invalidateQueries();
	}
</script>

<p>
	Its rules are not those that came with flo.
	<button type="button" class="quiet" onclick={() => (open = true)}>Take the shipped rules</button>
</p>
{#if open}
	<Dialog title="Take the shipped rules of {category.name}?" onclose={() => (open = false)}>
		<form onsubmit={reset}>
			<p>
				The current rules stay under Versions, so you can restore them. New flows follow the shipped
				rules at once.
			</p>
			<Buttons main="Take them" {wrong} oncancel={() => (open = false)} />
		</form>
	</Dialog>
{/if}

<style>
	p {
		margin: 0;
	}
	form {
		display: grid;
		gap: 14px;
	}
</style>
