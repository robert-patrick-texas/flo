<script lang="ts">
	/** All that is disabled, oldest first: what it still does, and whether someone still wants it. */
	import { api, type Schema } from '#lib/api/client.ts';
	import DisabledAll from '#lib/admin/DisabledAll.svelte';
	import Filter from '#lib/admin/Filter.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { usePages } from '#lib/admin/lists.ts';
	import Title from '#lib/admin/Title.svelte';
	import UsedBy from '#lib/admin/UsedBy.svelte';
	import { ago, KINDS_OFF } from '#lib/admin/words.ts';
	import { count } from '#lib/format.ts';
	import { linkTo } from '#lib/links.ts';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';

	type Row = Schema['Disabled'];
	let doing = $state<'enable' | 'delete' | null>(null);
	const kind = $derived(focus.option('kind') ?? '');
	const days = $derived(Number(focus.option('older')) || 0);
	const filter = $derived({
		...(kind ? { kind } : {}),
		...(days ? { older_than_days: days } : {})
	});
	const disabled = usePages(
		() => ['disabled', kind, days],
		(_, signal) => api.GET('/disabled', { params: { query: filter }, signal })
	);
	const some = $derived((disabled.data?.total ?? 0) > 0);
	/** A router and a site have their form here. All else is enabled on its own page. */
	const OWN: Record<string, string> = {
		router: '/admin/routers?state=disabled',
		site: '/admin/places?state=disabled',
		region: '/admin/places?show=regions',
		location: '/admin/places?show=locations',
		circuit: '/admin/circuits?state=disabled',
		account: '/admin/users?state=disabled',
		source: '/admin/sources',
		snmp_credential: '/admin/snmp',
		alert_rule: '/alerts',
		watch: '/insight/security'
	};
	const cols: Col<Row>[] = [
		{
			id: 'name',
			name: 'Object',
			cell: name,
			sort: (r) => r.name
		},
		{ id: 'at', name: 'Disabled', cell: when, sort: (r) => r.at },
		{ id: 'still', name: 'What it still does', text: (r) => r.still, minor: true },
		{ id: 'used', name: 'Used by', cell: used },
		{
			id: 'uses',
			name: 'Wanted in 30 days',
			text: (r) => `${count(r.uses_30_days)} times`,
			sort: (r) => r.uses_30_days,
			right: true
		}
	];
</script>

{#snippet name(r: Row)}
	{const href = $derived(
		OWN[r.kind] ? rooted(OWN[r.kind] ?? '') : linkTo({ kind: r.kind, id: String(r.id) })
	)}
	{#if href}<a {href}>{r.name}</a>{:else}{r.name}{/if}
	<small class="second">{r.kind.replaceAll('_', ' ')}</small>
{/snippet}
{#snippet when(r: Row)}{ago(r.at, Date.now())}<small class="second">
		{at(r.at)}, by {r.by}
	</small>{/snippet}
{#snippet used(r: Row)}{#if r.used_by.length === 0}Nothing{:else}<UsedBy
			refs={r.used_by}
			title=""
		/>{/if}{/snippet}

<Title
	title="Disabled objects"
	lead="Disabling is the safe trial. When nobody misses a thing for a month, it can go."
>
	<button class="control" aria-disabled={!some} onclick={() => some && (doing = 'enable')}>
		Enable all in this list
	</button>
	<button class="control" aria-disabled={!some} onclick={() => some && (doing = 'delete')}>
		Delete all in this list
	</button>
</Title>
<Listing
	title="Disabled objects"
	ask={disabled}
	{cols}
	key={(r) => `${r.kind} ${r.id}`}
	nothing="Nothing is disabled."
>
	{#snippet filters()}
		<Filter label="Kind" name="kind" options={[{ value: '', name: 'All of them' }, ...KINDS_OFF]} />
		<Filter
			label="Disabled for"
			name="older"
			options={[
				{ value: '', name: 'Any time' },
				{ value: '7', name: '7 days or more' },
				{ value: '30', name: '30 days or more' },
				{ value: '90', name: '90 days or more' }
			]}
		/>
	{/snippet}
</Listing>
{#if doing}<DisabledAll action={doing} {filter} onclose={() => (doing = null)} />{/if}
