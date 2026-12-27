<script lang="ts">
	/** Marks that rules write on flows when they arrive. */
	import type { Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Chips from '#lib/define/Chips.svelte';
	import Define from '#lib/define/Define.svelte';
	import { TAG } from '#lib/define/kinds.ts';
	import Named from '#lib/define/Named.svelte';
	import { useNames } from '#lib/define/names.svelte.ts';
	import Rules from '#lib/define/Rules.svelte';
	import { ruleWords } from '#lib/define/rules.ts';
	import Show from '#lib/define/Show.svelte';
	import Span from '#lib/define/Span.svelte';
	import Title from '#lib/define/Title.svelte';
	import { words } from '#lib/format.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { clock, day, DAY, toInput } from '#lib/time.ts';

	type Tag = Schema['Tag'];
	const names = useNames();
	const all = useGet(() => [TAG.path], TAG.list);
	const said = (text: string): string => `${day(Date.parse(text))}, ${clock(Date.parse(text))}`;
	const span = (t: Tag): string =>
		[t.from ? `from ${said(t.from)}` : '', t.to ? `to ${said(t.to)}` : ''].join(' ').trim();
	const slug = $derived(all.data?.items[0]?.slug ?? 'teams-unmarked');
	const dates = [2, 1].map((back) => toInput(Date.now() - back * DAY).slice(0, 10));
	const command = $derived(`flo tag rebuild ${slug} --from ${dates[0]} --to ${dates[1]}`);
	const cols: Col<Tag>[] = [
		{ id: 'name', name: 'Tag', cell: title, sort: (t) => t.name },
		{ id: 'rules', name: 'Marks a flow when', cell: rules, minor: true },
		{
			id: 'flows',
			name: 'Flows, past day',
			text: (t) => words(t.flows_day, 'flows'),
			sort: (t) => t.flows_day,
			right: true
		},
		{ id: 'do', name: '', cell: show, minor: true }
	];
</script>

{#snippet title(t: Tag)}<Title
		thing={t}
		term="tag:{t.slug}"
		more={span(t) || undefined}
	/>{/snippet}
{#snippet rules(t: Tag)}
	<Chips items={t.rules.map((r) => ruleWords(r, names.of))} none="No rule" what="rules" />
{/snippet}
{#snippet show(t: Tag)}
	{#if t.enabled}<Show field="tag" id={String(t.id)} name={t.name} />{/if}
{/snippet}

<Define
	kind={TAG}
	title="Tags"
	word="tag"
	lead="A tag is a mark that flo writes on a flow when it arrives. Use it to follow a case, or to find what a rule catches. A flow can have several."
	look="Find a tag"
	{cols}
	matches={(t, text) =>
		`${t.name} ${t.slug} ${t.rules.map((r) => ruleWords(r, names.of)).join(' ')}`
			.toLowerCase()
			.includes(text.toLowerCase())}
	name={names.of}
	order="name"
>
	{#snippet form(draft, wrong)}
		<Named bind:name={draft.name} bind:note={draft.note} {wrong} />
		<Rules bind:rules={draft.rules} groups {names} {wrong} />
		<Span bind:from={draft.from} bind:to={draft.to} {wrong} />
	{/snippet}
	{#snippet below()}
		{#if session.may('admin')}
			<section>
				<h2>Correct past flows</h2>
				<p>
					A change of a rule reaches new flows only. To mark stored flows too, use the command line
					of the server. The first command shows what would change, and the second one does it.
				</p>
				<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
				<pre tabindex="0">{command} --dry-run
{command} --reason "The rule was wrong"</pre>
			</section>
		{/if}
	{/snippet}
</Define>

<style>
	section {
		min-width: 0;
	}
	h2 {
		margin: 0 0 4px;
		font: 600 15px/20px var(--font-body);
		letter-spacing: 0;
	}
	p {
		max-width: 72ch;
		margin: 0 0 10px;
		color: var(--ink-secondary);
	}
	pre {
		overflow: auto;
		margin: 0;
		padding: 12px 14px;
		border: 1px solid var(--border);
		border-radius: var(--corner);
		background: var(--surface);
		font-size: 12.5px;
	}
</style>
