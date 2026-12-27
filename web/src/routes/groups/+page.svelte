<script lang="ts">
	/** Who is at the other end: what each traffic group includes and leaves out, with its share now. */
	import type { Schema } from '#lib/api/client.ts';
	import { useAnswer, useGet } from '#lib/ask/ask.ts';
	import RankBars from '#lib/charts/RankBars.svelte';
	import { ranked } from '#lib/charts/series.ts';
	import Chips from '#lib/define/Chips.svelte';
	import { pastDay } from '#lib/define/day.ts';
	import Define from '#lib/define/Define.svelte';
	import { memberWords } from '#lib/define/facts.ts';
	import { GROUP } from '#lib/define/kinds.ts';
	import Members from '#lib/define/Members.svelte';
	import Named from '#lib/define/Named.svelte';
	import { useNames } from '#lib/define/names.svelte.ts';
	import Show from '#lib/define/Show.svelte';
	import Title from '#lib/define/Title.svelte';
	import { holders } from '#lib/define/tree.ts';
	import { percent } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { linkOf } from '#lib/links.ts';
	import { ofRanking } from '#lib/table/numbers.ts';
	import type { Col } from '#lib/table/DataTable.svelte';

	type Group = Schema['Group'];
	const names = useNames();
	const all = useGet(() => [GROUP.path], GROUP.list);
	const question = pastDay('group');
	const share = useAnswer(() => question);
	const circle = $derived((of: Group | undefined) => {
		const inside = of ? holders(all.data?.items ?? [], of.id) : new Set<number>();
		return (id: number): string | undefined =>
			id === of?.id ? 'this group' : inside.has(id) ? 'holds this group' : undefined;
	});
	const cols: Col<Group>[] = [
		{ id: 'name', name: 'Group', cell: title },
		{ id: 'in', name: 'Includes', cell: includes },
		{ id: 'out', name: 'Leaves out', cell: excludes, minor: true },
		{
			id: 'share',
			name: 'Share, past day',
			text: (g) => (g.share_day === null ? 'no data' : percent(g.share_day)),
			sort: (g) => g.share_day,
			right: true
		},
		{ id: 'do', name: '', cell: show, minor: true }
	];
</script>

{#snippet title(g: Group)}
	<Title
		thing={g}
		term="group:{g.slug}"
		more={g.rest ? 'Worked out from the others' : g.builtin ? 'Comes with flo' : undefined}
	/>
{/snippet}
{#snippet includes(g: Group)}
	<Chips
		items={g.rest ? ['All traffic'] : memberWords(g.includes, names.of)}
		none="Nothing"
		what="members"
	/>
{/snippet}
{#snippet excludes(g: Group)}
	<Chips items={memberWords(g.excludes, names.of)} none="Nothing" what="members" />
{/snippet}
{#snippet show(g: Group)}
	{#if g.enabled}<Show field="group" id={String(g.id)} name={g.name} />{/if}
{/snippet}

<Define
	kind={GROUP}
	title="Groups"
	word="group"
	lead="A traffic group says who is at the other end of a conversation, such as Internet business. Build it from sites, labels, provider lists, address ranges and other groups."
	look="Find a group"
	{cols}
	matches={(g, text) =>
		`${g.name} ${g.slug} ${memberWords(g.includes, names.of).join(' ')}`
			.toLowerCase()
			.includes(text.toLowerCase())}
	name={names.of}
>
	{#snippet found()}<Partial info={share.data?.info} />{/snippet}
	{#snippet form(draft, wrong, group)}
		<Named bind:name={draft.name} bind:note={draft.note} {wrong} />
		{#if names.failed}<p role="alert">
				Some lists did not come, so there is less to choose from. Open the page again.
			</p>{/if}
		{#each [['includes', 'Includes'], ['excludes', 'Leaves out']] as const as [field, label] (field)}
			<Members
				{label}
				{field}
				{names}
				{wrong}
				members={draft[field]}
				set={(change) => Object.assign(draft[field], change)}
				circle={circle(group)}
			/>
		{/each}
	{/snippet}
	{#snippet side()}
		<Panel
			title="Each conversation in one group"
			note="Past day"
			ask={share}
			{question}
			empty={(a) => a.rows.length === 0}
			table={(a) => ofRanking(a, 'Group')}
		>
			{#snippet children(a)}
				<RankBars rows={ranked(a)} measure="bytes" href={(id) => linkOf('group', id)} />
				<p>
					A conversation in several groups shows in the first one of the list. So these add up to
					all traffic, and a group can be larger in the list than here.
				</p>
			{/snippet}
		</Panel>
	{/snippet}
</Define>

<style>
	p {
		margin: 10px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
</style>
