<script lang="ts">
	/** Begins a dashboard: empty, from a template, as a copy, or from a file. */
	import '#lib/dashboards/add.ts';
	import { api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import {
		handed,
		idIn,
		turns,
		useDashboard,
		useTemplates,
		useVersions,
		versionOf
	} from '#lib/dashboards/boards.svelte.ts';
	import Editor from '#lib/dashboards/Editor.svelte';
	import { copyName, hasNumbers, type Input } from '#lib/dashboards/file.ts';
	import { useOpening } from '#lib/dashboards/open.svelte.ts';
	import type { Panel } from '#lib/dashboards/looks.ts';
	import Card from '#lib/dashboards/Card.svelte';
	import Cards from '#lib/dashboards/Cards.svelte';
	import { ROLE_NEEDED } from '#lib/dashboards/words.ts';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';

	const may = $derived(session.may('operator'));
	const from = $derived(focus.option('from'));
	const copied = $derived(idIn(focus.option('copy') ?? undefined));
	const templates = useTemplates();
	const source = useDashboard(() => (may ? copied : null));
	/** The copy can be one of an earlier version. */
	const wanted = $derived(copied === null ? 0 : Number(focus.option('version') ?? 0));
	const history = useVersions(
		() => copied ?? 0,
		() => may && wanted > 0
	);
	const shipped = useGet(
		() => ['dashboards', 'shipped', turns()],
		(signal) => api.GET('/dashboards', { params: { query: { of: 'shared', limit: 1000 } }, signal })
	);
	/** The file is only in this tab. After loading the page again it has to be chosen once more. */
	const file = handed.file;
	const template = $derived(templates.data?.items.find((t) => t.key === from));

	const start = $derived.by((): Pick<Input, 'name' | 'shared' | 'content'> | null => {
		if (copied !== null) {
			const of =
				wanted > 0
					? versionOf(history.data?.items, wanted)?.input
					: source.data?.id === copied
						? source.data
						: null;
			return of ? { name: copyName(of.name), shared: false, content: of.content } : null;
		}
		if (from === 'empty')
			return { name: '', shared: false, content: { focus: focus.ask(), panels: [] } };
		if (from === 'file') return file && { ...file, shared: false };
		return template ? { name: template.name, shared: false, content: template.content } : null;
	});
	const waits = $derived(
		wanted > 0 ? history : copied !== null ? source : from && from !== 'file' ? templates : null
	);
	const opening = useOpening(() => (from === 'empty' ? undefined : start?.content.focus));
</script>

{#snippet card(name: string, note: string, href: string, panels: readonly Panel[])}
	<Card {name} {href} {panels}><p>{note}</p></Card>
{/snippet}

<svelte:head><title>New dashboard · flo</title></svelte:head>
<main>
	{#if !may}<Said trouble={ROLE_NEEDED} height={320} />
	{:else if opening.failed}<Said trouble={troubleOf(opening.failed)} height={320} />
	{:else if start && from !== 'empty' && !opening.settled}<Waiting height={320} />
	{:else if start}
		{#if from === 'file' && hasNumbers(start.content)}
			<p class="t-attention check" role="status">
				<b>Look at each selection before you save.</b> The file names sites, applications and other things
				by number, and in another flo the same number is another thing.
			</p>
		{/if}
		{#key `${from} ${copied}`}<Editor from={start} />{/key}
	{:else if from === 'file'}
		<Said
			height={320}
			nothing="The file is not here any more. Choose it again in the list of dashboards."
		/>
	{:else if waits?.error}
		<Said trouble={troubleOf(waits.error)} height={320} again={() => void waits.refetch()} />
	{:else if waits && !waits.data}<Waiting height={320} />
	{:else}
		<h1>New dashboard</h1>
		{#if waits}<p class="lead">
				{copied === null ? 'There is no such template.' : 'This version is not here any more.'} Choose
				one of these.
			</p>{/if}
		<h2>Begin with a template</h2>
		{#if templates.error}
			<Said trouble={troubleOf(templates.error)} again={() => void templates.refetch()} />
		{/if}
		<Cards>
			{@render card(
				'Empty',
				'You add each panel',
				focus.href('/dashboards/new', { from: 'empty' }),
				[]
			)}
			{#each templates.data?.items ?? [] as t (t.key)}
				{@render card(
					t.name,
					t.note,
					focus.href('/dashboards/new', { from: t.key }),
					t.content.panels
				)}
			{/each}
		</Cards>
		{const builtin = $derived((shipped.data?.items ?? []).filter((d) => d.builtin))}
		{#if builtin.length > 0}
			<h2>Or with a copy of one that comes with flo</h2>
			<Cards>
				{#each builtin as d (d.id)}
					{@render card(
						d.name,
						'Copy it, and change the copy',
						focus.href('/dashboards/new', { copy: String(d.id) }),
						d.content.panels
					)}
				{/each}
			</Cards>
		{/if}
	{/if}
</main>

<style>
	h1 {
		min-height: 0;
		font-size: 28px;
		line-height: 36px;
	}
	h2 {
		margin: 20px 0 10px;
		font: 600 15px/20px var(--font-body);
		letter-spacing: 0;
	}
	.check {
		margin: 0 0 16px;
		padding: 9px 14px;
		border: 1px solid var(--edge-attention);
		border-radius: min(var(--radius-small), 8px);
		background: var(--fill-attention);
		color: var(--ink-attention);
	}
</style>
