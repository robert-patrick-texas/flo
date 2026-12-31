<script lang="ts">
	/** What an address or a range is: its label and the range that decided it, and everything else that flo knows of it. */
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { count, plural, words } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { linkTo } from '../links.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { at as shown } from '../time.ts';
	import { PAGE } from './all.ts';
	import { around, sought } from './ranges.ts';
	import Refs from './Refs.svelte';
	import Show from './Show.svelte';

	interface Props {
		text: string;
		/** undefined: the list is not here, so nobody knows which label holds what. */
		labels: readonly Schema['Label'][] | undefined;
	}
	let { text, labels }: Props = $props();
	/** Asked when the typing rests, and not at each letter. */
	const REST = 300;
	let rested = $state('');
	$effect(() => {
		const now = text;
		const timer = setTimeout(() => (rested = now), sought(now) ? REST : 0);
		return () => clearTimeout(timer);
	});
	const asked = $derived(sought(rested));
	const at = $derived(asked && 'at' in asked ? asked : null);
	const typed = $derived(at?.text ?? '');
	const one = $derived(at?.one ?? false);
	const about = useGet(
		() => ['explain', typed],
		(signal) =>
			api.GET('/explain/address/{address}', { params: { path: { address: typed } }, signal }),
		() => one
	);
	const inside = useGet(
		() => ['ranges', 'within', typed],
		(signal) => api.GET('/ranges', { params: { query: { within: typed, limit: PAGE } }, signal }),
		() => typed !== '' && !one
	);
	/** A disabled label decides nothing: a larger one around it does. */
	const near = $derived.by(() => {
		const all = (labels ?? [])
			.filter((l) => l.enabled)
			.flatMap((l) => l.ranges.map((range) => ({ range, of: l })));
		return at ? around(at.at, all) : { holding: [], within: [] };
	});
	const decided = $derived((label: Schema['Ref'] | undefined) =>
		near.holding.find((h) => String(h.of.id) === label?.id)
	);
	const facts = $derived((a: Schema['AddressExplained']) =>
		(
			[
				['Server', a.server ? [a.server] : ''],
				['Site', [a.site]],
				['Range', a.range.name],
				['Organization', a.organization ? [a.organization] : 'None'],
				['Class', a.class],
				['Scope', a.scope],
				['Host name', a.name && `${a.name}, ${a.name_given ? 'given' : 'looked up'}`],
				['Provider', a.provider?.name ?? ''],
				['AS', a.as_number > 0 ? `${a.as_number} ${a.as_name}` : ''],
				['Groups', a.groups],
				['First seen', shown(a.first_seen, '')],
				['Last seen', shown(a.last_seen, '')]
			] as const
		).filter(([, v]) => v.length > 0)
	);
	type Fact = Schema['Fact'];
	const why: Col<Fact>[] = [
		{ id: 'field', name: 'What', text: (f) => f.field },
		{ id: 'value', name: 'Value', text: (f) => f.value },
		{ id: 'won', name: 'Used', text: (f) => (f.won ? 'Yes' : 'No') },
		{ id: 'prefix', name: 'Range', text: (f) => f.prefix },
		{ id: 'source', name: 'Source', text: (f) => f.source },
		{ id: 'why', name: 'Why', text: (f) => f.why, minor: true }
	];
	type Range = Schema['Range'];
	const cols: Col<Range>[] = [
		{ id: 'prefix', name: 'Range', text: (r) => r.prefix },
		...(['site', 'organization', 'label'] as const).map((k): Col<Range> => ({
			id: k,
			name: { site: 'Site', organization: 'Organization', label: 'Label' }[k],
			text: (r) => r[k]?.name ?? 'None',
			sort: (r) => r[k]?.name ?? '',
			href: (r) => (r[k] ? linkTo(r[k]) : undefined)
		})),
		{ id: 'scope', name: 'Scope', text: (r) => r.scope, minor: true },
		{
			id: 'bytes',
			name: 'Traffic, past day',
			text: (r) => words(r.bytes_day, 'bytes'),
			sort: (r) => r.bytes_day,
			right: true
		}
	];
</script>

{#if one}
	<div class="found">
		<Panel title={typed} ask={about} height={120}>
			{#snippet tools()}<Show field="address" id={typed} name={typed} />{/snippet}
			{#snippet children(a)}
				{const by = $derived(decided(a.label))}
				{const larger = $derived(near.holding.filter((h) => h !== by))}
				<p class="answer" role="status">
					{#if a.label}{a.address} has the label <b><Refs refs={[a.label]} /></b>{by
							? `, from ${by.range}`
							: ''}.{:else}{a.address} has no label.{/if}
					{#if by && larger.length > 0}
						It also lies in {larger.map((h) => `${h.range} (${h.of.name})`).join(', ')}, which
						{larger.length === 1 ? 'is' : 'are'} larger.
					{/if}
					{#if a.label && !labels}flo has not read the list of labels, so the range that decided is
						not here.{/if}
				</p>
				<dl>
					{#each facts(a) as [name, value] (name)}
						<div>
							<dt>{name}</dt>
							<dd>
								{#if typeof value === 'string'}{value}{:else}<Refs refs={value} />{/if}
							</dd>
						</div>
					{/each}
				</dl>
				{#each a.notes as note, i (i)}<p>{note}</p>{/each}
				{#if a.facts.length > 0}
					<details>
						<summary>Where each value comes from</summary>
						<DataTable
							caption="Where each value comes from"
							cols={why}
							rows={a.facts}
							key={(f) => `${f.field}:${f.prefix}:${f.source}:${f.value}`}
							chosen={(f) => f.won}
						/>
					</details>
				{/if}
			{/snippet}
		</Panel>
	</div>
{:else if typed !== ''}
	<div class="found">
		<Panel title="Known ranges in {typed}" ask={inside} height={120}>
			{#snippet tools()}<Show field="address" id={typed} name={typed} />{/snippet}
			{#snippet children(all)}
				<p class="answer" role="status">
					{#if !labels}
						flo has not read the list of labels, so it cannot say which label holds {typed}.
					{:else}
						{#if near.holding[0]}
							{const by = $derived(near.holding[0])}
							{typed}
							{by.range === typed ? 'has' : `lies in ${by.range}, which has`} the label
							<b><a href="#{by.of.id}">{by.of.name}</a></b>.
						{:else}No label holds all of {typed}.{/if}
						{plural(new Set(near.within.map((w) => w.of.id)).size, 'label has', 'labels have')} smaller
						ranges in it.
					{/if}
				</p>
				<DataTable
					caption="Ranges"
					{cols}
					rows={all.items}
					key={(r) => String(r.number)}
					height={280}
					nothing="flo knows no range in it."
				/>
				{#if all.total > all.items.length}<p>
						Only the first {count(all.items.length)} of {count(all.total)} are here.
					</p>{/if}
			{/snippet}
		</Panel>
	</div>
{:else if asked && 'says' in asked}
	<p class="says" role="status">{asked.says}</p>
{/if}

<style>
	.found {
		display: grid;
		margin-bottom: 16px;
	}
	.answer {
		margin: 0 0 12px;
		font-size: 16px;
		line-height: 24px;
	}
	p {
		margin: 8px 0 0;
		color: var(--ink-secondary);
	}
	.answer {
		color: var(--ink);
	}
	.says {
		margin: 0 0 16px;
	}
	dl {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
		gap: 10px 20px;
		margin: 0;
	}
	dt {
		color: var(--ink-muted);
		font-size: 12px;
	}
	dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	details {
		margin-top: 12px;
	}
	summary {
		min-height: var(--touch);
		color: var(--ink-link);
		font-size: 13px;
		cursor: pointer;
	}
</style>
