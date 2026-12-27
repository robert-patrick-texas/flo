<script lang="ts">
	/** Names for address ranges: look up an address, and change which range has which label. */
	import { useGet } from '#lib/ask/ask.ts';
	import Chips from '#lib/define/Chips.svelte';
	import { UNKNOWN } from '#lib/define/day.ts';
	import Define from '#lib/define/Define.svelte';
	import Files from '#lib/define/Files.svelte';
	import Import from '#lib/define/Import.svelte';
	import { LABEL } from '#lib/define/kinds.ts';
	import Listed from '#lib/define/Listed.svelte';
	import Lookup from '#lib/define/Lookup.svelte';
	import Overlaps from '#lib/define/Overlaps.svelte';
	import Named from '#lib/define/Named.svelte';
	import { counted, meet, readRanges, span } from '#lib/define/ranges.ts';
	import Show from '#lib/define/Show.svelte';
	import Title from '#lib/define/Title.svelte';
	import type { Schema } from '#lib/api/client.ts';
	import { words } from '#lib/format.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';

	type Label = Schema['Label'];
	let find = $state('');
	const EXAMPLE = 'label,range\nContractors,192.0.2.128/26\nContractors,2001:db8:42:7::/64';
	let importing = $state(false);
	const all = useGet(() => [LABEL.path], LABEL.list);
	/** undefined: it is not known which label holds what, because the list did not come, or a part of it only. */
	const labels = $derived(all.data?.cut ? undefined : all.data?.items);
	const of = (l: Label, six: boolean): string[] => l.ranges.filter((r) => r.includes(':') === six);

	/** An address or a range finds the labels that hold it or lie in it, and any other text a name. */
	function matches(l: Label, text: string): boolean {
		const typed = span(text);
		if (!typed)
			return `${l.name} ${l.slug} ${l.note ?? ''}`.toLowerCase().includes(text.toLowerCase());
		return l.ranges.some((r) => {
			const at = span(r);
			return at !== null && meet(at, typed);
		});
	}
	const cols: Col<Label>[] = [
		{ id: 'name', name: 'Label', cell: title, sort: (l) => l.name },
		{ id: 'four', name: 'IPv4 ranges', cell: four, sort: (l) => of(l, false).length },
		{ id: 'six', name: 'IPv6 ranges', cell: six, sort: (l) => of(l, true).length, minor: true },
		{
			id: 'bytes',
			name: 'Traffic, past day',
			text: (l) => words(l.bytes_day, 'bytes'),
			sort: (l) => l.bytes_day,
			right: true
		},
		{ id: 'do', name: '', cell: show, minor: true }
	];
</script>

{#snippet title(l: Label)}<Title thing={l} term="label:{l.slug}" />{/snippet}
{#snippet four(l: Label)}<Chips plain items={of(l, false)} what="IPv4 ranges" />{/snippet}
{#snippet six(l: Label)}<Chips plain items={of(l, true)} what="IPv6 ranges" />{/snippet}
{#snippet show(l: Label)}
	{#if l.enabled}<Show field="label" id={String(l.id)} name={l.name} />{/if}
{/snippet}

<Define
	kind={LABEL}
	title="Labels"
	word="label"
	lead="A label names one or more IPv4 and IPv6 ranges, such as Contractors. Use it in a search like a site. Where ranges overlap, the smallest one decides."
	look="Look up an address, a range or a label"
	{cols}
	{matches}
	name={(kind, id) => `${kind} number ${id}`}
	order="name"
	bind:find
>
	{#snippet actions()}
		<Files
			kind="labels"
			onimport={session.may('operator') ? () => (importing = true) : undefined}
		/>
	{/snippet}
	{#snippet found()}<Lookup text={find} {labels} />{/snippet}
	{#snippet foot(labels)}
		{#if labels.some((l) => l.bytes_day === null)}<p>{UNKNOWN}</p>{/if}
	{/snippet}
	{#snippet form(draft, wrong, label)}
		<Named bind:name={draft.name} bind:note={draft.note} {wrong} />
		<Listed
			label="Ranges, one on each line"
			rows={9}
			required
			read={readRanges}
			help={draft.ranges.length > 0
				? `${counted(draft.ranges)}. A range belongs to one label`
				: 'IPv4 and IPv6. A range belongs to one label'}
			error={wrong.of('ranges')}
			bind:value={draft.ranges}
		/>
		<Overlaps ranges={draft.ranges} {labels} own={label?.id} />
	{/snippet}
</Define>
{#if importing}
	<Import
		kind="labels"
		title="Import labels"
		columns="label,range"
		example={EXAMPLE}
		removes="Labels and ranges that are not in the file go away."
		onclose={() => (importing = false)}
	/>
{/if}
