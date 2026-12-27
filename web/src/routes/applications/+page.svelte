<script lang="ts">
	/** What the traffic is: the applications in the order in which flo tries their rules, and the lists of the providers. */
	import { tick } from 'svelte';
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '#lib/api/client.ts';
	import { useAnswer, useGet } from '#lib/ask/ask.ts';
	import RankBars from '#lib/charts/RankBars.svelte';
	import { fill, ranked, slotOf } from '#lib/charts/series.ts';
	import Checked from '#lib/define/Checked.svelte';
	import Chips from '#lib/define/Chips.svelte';
	import { pastDay, shareOf, shareWords } from '#lib/define/day.ts';
	import Define, { type Which } from '#lib/define/Define.svelte';
	import { CATEGORY } from '#lib/define/kinds.ts';
	import Named from '#lib/define/Named.svelte';
	import { useNames } from '#lib/define/names.svelte.ts';
	import { inOrder, kept, moved } from '#lib/define/order.ts';
	import Providers from '#lib/define/Providers.svelte';
	import Rules from '#lib/define/Rules.svelte';
	import { FEW, ruleWords } from '#lib/define/rules.ts';
	import Shipped from '#lib/define/Shipped.svelte';
	import Show from '#lib/define/Show.svelte';
	import Slots from '#lib/define/Slots.svelte';
	import Title from '#lib/define/Title.svelte';
	import { percent } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { linkOf } from '#lib/links.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { ofRanking } from '#lib/table/numbers.ts';

	type Category = Schema['Category'];
	const UNCLASSIFIED = '1';
	const client = useQueryClient();
	const names = useNames();
	const all = useGet(() => [CATEGORY.path], CATEGORY.list);
	const items = $derived([...(all.data?.items ?? [])].sort((a, b) => a.place - b.place));
	const question = pastDay('app');
	const share = useAnswer(() => question);
	const none = $derived(shareOf(share.data, UNCLASSIFIED));
	let find = $state('');
	let which = $state<Which>('All');

	/** The order that a person made, until it is saved. */
	let order = $state.raw<number[] | null>(null);
	let said = $state('');
	const stored = $derived(items.map((c) => c.id));
	/** Applications can come and go meanwhile, and the API takes the whole order only. */
	const ids = $derived(order ? kept(order, stored) : stored);
	const changed = $derived(ids.join() !== stored.join());
	/** A list that shows only some of them cannot be put in order. */
	const mayMove = $derived(
		session.may('operator') && find.trim() === '' && which === 'All' && !all.data?.cut
	);
	async function move(c: Category, by: 1 | -1): Promise<void> {
		order = moved(ids, c.id, by);
		// Back where it was is no order of this person, and another one can change it meanwhile.
		if (!changed) order = null;
		said = `${c.name} is number ${ids.indexOf(c.id) + 1} of ${ids.length} now.`;
		// The row moves in the page, and the browser then drops the focus.
		await tick();
		document.getElementById(`move-${c.id}-${by}`)?.focus();
	}
	const send = (dry: { dry_run?: true }) =>
		answer(api.PUT('/category-order', { params: { query: dry }, body: { ids } }));
	async function keep(): Promise<void> {
		await send({});
		notices.say('The new order is saved.');
		await client.invalidateQueries();
		order = null;
	}
	async function newest(): Promise<void> {
		const { error } = await all.refetch();
		if (error) throw error;
	}
	const cols = $derived<Col<Category>[]>([
		{ id: 'place', name: 'Order', cell: place },
		{ id: 'name', name: 'Application', cell: title },
		{ id: 'rules', name: 'Matches any of', cell: rules, minor: true },
		{
			id: 'share',
			name: 'Share, past day',
			text: (c) => shareWords(c.share_day),
			right: true
		},
		{ id: 'do', name: '', cell: show, minor: true }
	]);
</script>

{#snippet place(c: Category)}
	{const at = $derived(ids.indexOf(c.id))}
	<span class="place">
		{at + 1}
		{#if mayMove}
			{#each [[-1, '↑', 'up', at === 0], [1, '↓', 'down', at === ids.length - 1]] as const as [by, sign, word, end] (by)}
				<button
					id="move-{c.id}-{by}"
					class="icon-button"
					aria-disabled={end}
					onclick={() => void move(c, by)}
				>
					<span aria-hidden="true">{sign}</span><span class="sr-only">Move {c.name} {word}</span>
				</button>
			{/each}
		{/if}
	</span>
{/snippet}
{#snippet title(c: Category)}
	<Title
		thing={c}
		term="app:{c.slug}"
		more={c.shipped ? (c.changed ? 'Comes with flo, changed here' : 'Comes with flo') : undefined}
	>
		{#snippet before()}<i
				class="dot"
				style:background={fill(slotOf({ id: String(c.id), slot: c.slot }))}
			></i>{/snippet}
	</Title>
{/snippet}
{#snippet rules(c: Category)}
	<Chips items={c.rules.map((r) => ruleWords(r, names.of, FEW))} none="No rule" what="rules" />
{/snippet}
{#snippet show(c: Category)}
	{#if c.enabled}<Show field="app" id={String(c.id)} name={c.name} />{/if}
{/snippet}

<Define
	kind={CATEGORY}
	title="Applications"
	headline={none === null ? undefined : `${percent(none)} of the traffic is Unclassified`}
	word="application"
	lead="An application says what the traffic is. flo tries the rules from the top, and the first match wins, so each flow has exactly one."
	look="Find an application"
	{cols}
	matches={(c, text) =>
		`${c.name} ${c.slug} ${c.rules.map((r) => ruleWords(r, names.of)).join(' ')}`
			.toLowerCase()
			.includes(text.toLowerCase())}
	name={names.of}
	arrange={(list) => inOrder(list, ids)}
	pending={changed}
	bind:find
	bind:which
>
	{#snippet found()}
		<Partial info={share.data?.info} />
		<p class="sr-only" role="status">{said}</p>
		{#if changed}
			<section class="t-panel moved" aria-label="New order">
				<Checked
					text={ids.join()}
					check={() => send({ dry_run: true })}
					save={keep}
					onnewest={newest}
					main="Save the order"
					oncancel={() => (order = null)}
				>
					{#snippet fields()}
						<p>
							<b>The order is changed, and not saved.</b> It applies to new flows only. Put a narrow rule
							above a wide one, such as voice above web browsing.
						</p>
					{/snippet}
				</Checked>
			</section>
		{/if}
	{/snippet}
	{#snippet form(draft, wrong, category)}
		<Named bind:name={draft.name} bind:note={draft.note} {wrong} />
		<Slots bind:value={draft.slot} categories={items} own={category?.id} error={wrong.of('slot')} />
		<Rules bind:rules={draft.rules} {names} {wrong} />
	{/snippet}
	{#snippet about(c)}{#if c.changed && session.may('operator')}<Shipped
				category={c}
			/>{/if}{/snippet}
	{#snippet foot()}
		<p class="last">
			<i class="dot" style:background={fill(slotOf({ id: UNCLASSIFIED }))}></i>
			<b>Unclassified</b> is what no application matches{none === null
				? ''
				: `: ${percent(none)} of the past day`}.
		</p>
	{/snippet}
	{#snippet below()}<Providers />{/snippet}
	{#snippet side()}
		<Panel
			title="Traffic by application"
			note="Past day"
			ask={share}
			{question}
			empty={(a) => a.rows.length === 0}
			table={(a) => ofRanking(a, 'Application')}
		>
			{#snippet children(a)}
				<RankBars rows={ranked(a)} measure="bytes" href={(id) => linkOf('app', id)} />
			{/snippet}
		</Panel>
	{/snippet}
</Define>

<style>
	.place {
		display: flex;
		align-items: center;
		gap: 2px;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.dot {
		display: inline-block;
		width: 11px;
		height: 11px;
		margin-right: 7px;
		border-radius: 3px;
	}
	.moved {
		margin-bottom: 16px;
		padding: 14px 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	p {
		margin: 0;
		max-width: 80ch;
	}
	.last {
		color: var(--ink-secondary);
	}
</style>
