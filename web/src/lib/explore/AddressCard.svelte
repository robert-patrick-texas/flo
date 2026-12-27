<script lang="ts">
	/** What an address is, and which source says so. */
	import type { Schema } from '../api/client.ts';
	import { count } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { linkTo } from '../links.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { full } from '../time.ts';
	import { useAddress } from './address.ts';

	let { address, span = 4 }: { address: string; span?: number } = $props();
	const known = useAddress(() => address);
	type Known = Schema['AddressExplained'];
	type Fact = Schema['Fact'];
	interface Line {
		name: string;
		text: string;
		href?: string | undefined;
	}
	const SCOPES: Record<string, string> = { private: 'Private', internet: 'Internet' };
	/** Only what is known: an address outside has no site, and one inside no provider. */
	const lines = $derived((a: Known): Line[] => {
		const ref = (name: string, r: Schema['Ref'] | undefined): Line[] =>
			r?.name ? [{ name, text: r.name, href: linkTo(r) }] : [];
		const text = (name: string, value: string | undefined): Line[] =>
			value ? [{ name, text: value }] : [];
		return [
			...text('Name', a.name),
			...ref('Site', a.site),
			...ref('Range', a.range),
			...ref('Organization', a.organization),
			...ref('Label', a.label),
			...ref('Provider', a.provider),
			...text('AS', a.as_number ? `AS${a.as_number} ${a.as_name}`.trim() : ''),
			...text('Scope', SCOPES[a.scope] ?? a.scope),
			...text('Class', a.class),
			...text('Groups', a.groups.map((g) => g.name).join(', ')),
			...text('First seen', a.first_seen && full(Date.parse(a.first_seen))),
			...text('Last seen', a.last_seen && full(Date.parse(a.last_seen)))
		];
	});
	const cols: Col<Fact>[] = [
		{ id: 'field', name: 'Field', text: (f) => f.field },
		{ id: 'value', name: 'Says', text: (f) => f.value },
		{ id: 'source', name: 'Source', text: (f) => f.source },
		{ id: 'won', name: 'Used', text: (f) => (f.won ? 'yes' : 'no') },
		{ id: 'why', name: 'Why', text: (f) => f.why, minor: true }
	];
</script>

<Panel title={address} {span} height={220} ask={known}>
	{#snippet children(a)}
		<dl>
			{#each lines(a) as l (l.name)}
				<dt>{l.name}</dt>
				<dd>
					{#if l.href}<a href={l.href}>{l.text}</a>{:else}{l.text}{/if}
				</dd>
			{/each}
		</dl>
		{#each a.notes as note, i (i)}<p>{note}</p>{/each}
		{#if a.facts.length > 0}
			<details>
				<summary>Who says so: {count(a.facts.length)}</summary>
				<DataTable
					caption="What each source says about {address}"
					{cols}
					rows={a.facts}
					key={(f) => `${a.facts.indexOf(f)}`}
				/>
				{#if a.ranges.length > 0}<p>Inside: {a.ranges.join(', then ')}</p>{/if}
			</details>
		{/if}
	{/snippet}
</Panel>

<style>
	dl {
		display: grid;
		grid-template-columns: 92px minmax(0, 1fr);
		gap: 5px 12px;
		margin: 0;
		font-size: 13.5px;
	}
	dt {
		color: var(--ink-muted);
	}
	dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	details {
		margin-top: 10px;
		font-size: 13px;
	}
	summary {
		min-height: max(20px, var(--touch));
		color: var(--ink-link);
		cursor: pointer;
	}
	p {
		margin: 8px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
</style>
