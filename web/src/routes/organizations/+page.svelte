<script lang="ts">
	/** Which organization uses the network: the list as a tree, its ranges and traffic, and the share that nobody has. */
	import type { Schema } from '#lib/api/client.ts';
	import { useAnswer, useGet } from '#lib/ask/ask.ts';
	import RankBars from '#lib/charts/RankBars.svelte';
	import { UNKNOWN, elsewhere, pastDay, shareOf, shareWords, shownWith } from '#lib/define/day.ts';
	import Assign from '#lib/define/Assign.svelte';
	import Define from '#lib/define/Define.svelte';
	import Files from '#lib/define/Files.svelte';
	import Import from '#lib/define/Import.svelte';
	import { ORGANIZATION } from '#lib/define/kinds.ts';
	import Owned from '#lib/define/Owned.svelte';
	import Show from '#lib/define/Show.svelte';
	import Title from '#lib/define/Title.svelte';
	import { below, tree } from '#lib/define/tree.ts';
	import Field from '#lib/forms/Field.svelte';
	import { count, percent, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import { linkOf } from '#lib/links.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { ofRanking } from '#lib/table/numbers.ts';

	type Organization = Schema['Organization'];
	const NONE = '0';
	const all = useGet(() => [ORGANIZATION.path], ORGANIZATION.list);
	const items = $derived(all.data?.items ?? []);
	const question = pastDay('organization');
	const share = useAnswer(() => question);
	const none = $derived(shareOf(share.data, NONE));
	let order = $state('');
	const EXAMPLE = 'code,name,parent\nops,Operations,\nops-field,Field operations,ops';
	let importing = $state(false);
	let assign = $state.raw<{ to?: number } | null>(null);
	const depth = $derived(new Map(tree(items).map((t) => [t.of.id, t.depth])));
	const nameOf = (_: string, id: number): string =>
		items.find((o) => o.id === id)?.name ?? `organization number ${id}`;
	const parents = $derived((of: Organization | undefined) => {
		const not = of ? below(items, of.id) : new Set<number>();
		return [
			{ value: '', name: 'Nothing: it is at the top' },
			...items
				.filter((o) => !not.has(o.id))
				.map((o) => ({ value: String(o.id), name: `${o.name} (${o.code})` }))
		];
	});
	const cols: Col<Organization>[] = [
		{ id: 'name', name: 'Organization', cell: title, sort: (o) => o.name },
		{ id: 'code', name: 'Code', text: (o) => o.code, sort: (o) => o.code },
		{
			id: 'ranges',
			name: 'Ranges',
			text: (o) => count(o.ranges),
			sort: (o) => o.ranges,
			right: true
		},
		{
			id: 'bytes',
			name: 'Traffic, past day',
			text: (o) => words(o.bytes_day, 'bytes'),
			sort: (o) => o.bytes_day,
			right: true
		},
		{
			id: 'share',
			name: 'Share',
			text: (o) => shareWords(o.share_day),
			sort: (o) => o.share_day,
			right: true,
			minor: true
		},
		{ id: 'do', name: '', cell: show, minor: true }
	];
</script>

{#snippet title(o: Organization)}
	<div class="node" style:--depth={order === '' ? (depth.get(o.id) ?? 0) : 0}>
		<Title thing={o} more={o.parent_id ? `In ${nameOf('', o.parent_id)}` : undefined} />
	</div>
{/snippet}
{#snippet show(o: Organization)}
	{#if o.enabled}<Show field="organization" id={String(o.id)} name={o.name} />{/if}
{/snippet}

<Define
	kind={ORGANIZATION}
	title="Organizations"
	headline={none === null ? undefined : `${percent(none)} of the traffic has none`}
	word="organization"
	lead="An organization is a business unit, a tenant or a partner that uses the network. Address ranges name it, and the smallest range decides."
	look="Find an organization by name or code"
	{cols}
	matches={(o, text) => `${o.name} ${o.code}`.toLowerCase().includes(text.toLowerCase())}
	name={nameOf}
	arrange={(list) => tree(list).map((t) => t.of)}
	bind:order
>
	{#snippet actions()}
		{#if session.may('admin')}
			<button class="control" onclick={() => (assign = {})}>Assign ranges</button>
		{/if}
		<Files
			kind="organizations"
			onimport={session.may('admin') ? () => (importing = true) : undefined}
		/>
	{/snippet}
	{#snippet found()}<Partial info={share.data?.info} />{/snippet}
	{#snippet foot()}
		<p>
			The traffic of an organization includes those below it. Traffic between two of them is in
			both, so the shares can add up to more than 100%.
			{#if items.some((o) => o.bytes_day === null)}{UNKNOWN}{/if}
		</p>
	{/snippet}
	{#snippet form(draft, wrong, organization)}
		<Field
			label="Name"
			required
			maxlength={120}
			autocomplete="off"
			bind:value={draft.name}
			error={wrong.of('name')}
			help="A unit or a company, and no name of a person"
		/>
		<Field
			label="Code"
			required
			maxlength={64}
			autocomplete="off"
			spellcheck={false}
			bind:value={draft.code}
			error={wrong.of('code')}
			help={organization
				? 'Its ranges get the new code too'
				: 'Short, such as ops-field. CSV files use it'}
		/>
		<Field
			label="Belongs to"
			options={parents(organization)}
			error={wrong.of('parent_id')}
			bind:value={
				() => String(draft.parent_id ?? ''),
				(id) => (draft.parent_id = id === '' ? null : Number(id))
			}
		/>
	{/snippet}
	{#snippet about(o)}
		<Owned
			title="Its ranges"
			organization={o.id}
			onassign={session.may('admin') && o.enabled ? () => (assign = { to: o.id }) : undefined}
		/>
	{/snippet}
	{#snippet side()}
		<Panel
			title="Who uses the network"
			note="Past day"
			ask={share}
			{question}
			empty={(a) => a.rows.length === 0}
			table={(a) => ofRanking(a, 'Organization')}
		>
			{#snippet tools()}
				<Show
					field="near.organization"
					id={NONE}
					name="no organization"
					text="Show what has none"
				/>
			{/snippet}
			{#snippet children(a)}
				<RankBars
					rows={shownWith(a, NONE)}
					measure="bytes"
					href={(id) => linkOf('organization', id)}
				/>
				{const away = $derived(elsewhere(a, items))}
				<p>Each has its own ranges only, so they add up to all traffic.</p>
				{#if away.length > 0}<p>
						Each conversation stands once, at one of its two ends. Not here, because always at the
						other end: {away.slice(0, 5).join(', ')}{away.length > 5
							? ` and ${away.length - 5} more`
							: ''}.
					</p>{/if}
			{/snippet}
		</Panel>
		<section class="t-panel gap">
			<Owned title="Ranges without an organization" organization={0} />
		</section>
	{/snippet}
</Define>
{#if assign}
	<Assign organizations={items} to={assign.to} onclose={() => (assign = null)} />
{/if}
{#if importing}
	<Import
		kind="organizations"
		title="Import organizations"
		columns="code,name,parent"
		example={EXAMPLE}
		removes="Organizations that are not in the file go away."
		onclose={() => (importing = false)}
	/>
{/if}

<style>
	.node {
		padding-left: calc(var(--depth) * 20px);
	}
	p {
		margin: 10px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.gap {
		padding: 12px 16px 14px;
		border-radius: min(var(--radius-small), 8px);
	}
</style>
