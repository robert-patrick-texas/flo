<script lang="ts">
	/** Addresses that send flows and are not registered. flo counts what they send, and drops it until someone accepts them. */
	import { api, type Schema } from '../api/client.ts';
	import { count } from '../format.ts';
	import { notices } from '../state/notices.svelte.ts';
	import type { Col } from '../table/DataTable.svelte';
	import AcceptSender from './AcceptSender.svelte';
	import { Change } from './change.svelte.ts';
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer } from '../api/client.ts';
	import Listing from './Listing.svelte';
	import { usePages } from './lists.ts';
	import { ago, at } from './words.ts';

	type Row = Schema['Sender'];
	let ignored = $state(false);
	let accepting = $state.raw<Row | null>(null);
	const senders = usePages(
		() => ['senders', ignored],
		(_, signal) => api.GET('/senders', { params: { query: { ignored } }, signal })
	);
	const client = useQueryClient();
	const change = new Change();
	const FORMAT: Record<Row['format'], string> = {
		'netflow-v9': 'NetFlow 9',
		ipfix: 'IPFIX',
		'netflow-v5': 'NetFlow 5, not read by flo',
		other: 'Not a flow format that flo knows'
	};
	async function hide(r: Row): Promise<void> {
		const done = await change.during(async () => {
			await answer(
				api.POST('/senders/ignore', { body: { address: r.address, ignored: !r.ignored } })
			);
		});
		if (!done) return;
		await client.invalidateQueries({ queryKey: ['senders'] });
		notices.say(
			r.ignored ? `${r.address} waits again.` : `${r.address} is hidden. flo still drops it.`
		);
	}
	const cols: Col<Row>[] = [
		{ id: 'address', name: 'Address', cell: address, sort: (r) => r.address },
		{
			id: 'format',
			name: 'Sends',
			text: (r) => FORMAT[r.format],
			sort: (r) => r.format,
			minor: true
		},
		{
			id: 'rate',
			name: 'Dropped',
			text: (r) => `${count(r.packets_per_second)} packets a second`,
			sort: (r) => r.packets_per_second,
			right: true
		},
		{
			id: 'first',
			name: 'First seen',
			text: (r) => at(r.first),
			sort: (r) => r.first,
			minor: true
		},
		{ id: 'last', name: 'Last seen', text: (r) => ago(r.last, Date.now()), sort: (r) => r.last },
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet address(r: Row)}
	{r.address}
	{#if r.propose}<small>{r.propose.name} has this address in your inventory</small>{/if}
	{#if r.gone}<small>{r.gone.name} went silent when it began: perhaps the same router</small>{/if}
{/snippet}
{#snippet act(r: Row)}
	{#if !r.ignored}<button class="quiet" onclick={() => (accepting = r)}>
			Accept<span class="sr-only"> {r.address}</span>
		</button>{/if}
	<button class="quiet" onclick={() => void hide(r)}>
		{r.ignored ? 'Show again' : 'Ignore'}<span class="sr-only"> {r.address}</span>
	</button>
{/snippet}

<Listing
	title={ignored ? 'Ignored senders' : 'Senders that wait'}
	ask={senders}
	{cols}
	key={(r) => `${r.address} ${r.domain} ${r.format}`}
	order="-rate"
	height={300}
	nothing={ignored ? 'No sender is ignored.' : 'No unknown address sends to flo.'}
>
	{#snippet tools()}
		<button class="quiet" aria-pressed={ignored} onclick={() => (ignored = !ignored)}>
			{ignored ? 'Show those that wait' : 'Show ignored'}
		</button>
	{/snippet}
	{#snippet above()}{#if change.rest}<p class="wrong" role="alert">
				▲ {change.rest}
			</p>{/if}{/snippet}
</Listing>
{#if accepting}<AcceptSender sender={accepting} onclose={() => (accepting = null)} />{/if}

<style>
	small {
		display: block;
		color: var(--ink-secondary);
	}
	.wrong {
		margin: 0 0 8px;
		color: var(--ink-error);
	}
</style>
