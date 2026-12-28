<script lang="ts">
	/** One dashboard. The selection of the page drives every panel, and a click in one of them narrows the others. */
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiProblem } from '#lib/api/client.ts';
	import { chart, useAnswer } from '#lib/ask/ask.ts';
	import Actions from '#lib/dashboards/Actions.svelte';
	import Board from '#lib/dashboards/Board.svelte';
	import {
		Changes,
		idIn,
		useDashboard,
		useVersions,
		versionOf,
		type Dashboard
	} from '#lib/dashboards/boards.svelte.ts';
	import { AS_NOW, ownAddress, useOpening, useTyped } from '#lib/dashboards/open.svelte.ts';
	import { heightOf, resolved, sameFocus, type Content } from '#lib/dashboards/panels.ts';
	import PanelView from '#lib/dashboards/PanelView.svelte';
	import Versions from '#lib/dashboards/Versions.svelte';
	import { plural } from '#lib/format.ts';
	import Partial from '#lib/frame/Partial.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { pathIn } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import { session, WHO } from '#lib/state/session.svelte.ts';
	import { at } from '#lib/time.ts';

	const id = $derived(idIn(page.params['id']));
	const path = $derived(pathIn(page.url.pathname));
	const board = useDashboard(() => id);
	const changes = new Changes();
	const d = $derived(board.data && changes.latest(board.data));
	let versions = $state(false);
	const may = $derived(session.may('operator'));

	/** An earlier version stands on the page before anyone puts it back. */
	const wanted = $derived(Number(focus.option('version') ?? 0));
	const history = useVersions(
		() => id ?? 0,
		() => id !== null && wanted > 0 && may
	);
	const old = $derived(wanted === d?.revision ? null : versionOf(history.data?.items, wanted));
	const shown = $derived(old ? old.input.content : d?.content);
	const alone = $derived(shown?.panels.find((p) => p.id === focus.option('panel')));
	let tall = $state(900);

	const opening = useOpening(() => (d?.id === id ? d?.content.focus : undefined));
	const settled = $derived(opening.settled);
	const typed = useTyped(() => shown?.focus.search ?? '');
	const own = $derived(
		!shown ||
			!typed.terms ||
			sameFocus(resolved(shown.focus, typed.terms), { ...focus.ask(), time: focus.view.whole })
	);
	async function open(stored: Content['focus'], options = focus.options()): Promise<void> {
		const from = path;
		try {
			const to = await ownAddress(from, stored, options);
			if (path === from) await goto(to);
		} catch (e) {
			if (!(e instanceof ApiProblem)) throw e;
			notices.say(e.message, { bad: true });
		}
	}

	/** The same question as that of the note above, so it costs nothing. */
	const all = useAnswer(() => (settled ? chart({ kind: 'series', direction: 'both' }) : null));

	/** Another version opens with its own selection, unless the person has chosen another one here. */
	function show(version: string | null, { focus: stored }: Content): void {
		if (!own) return focus.setOption('version', version);
		const others = Object.entries(focus.options()).filter(([k]) => k !== 'version');
		void open(stored, Object.fromEntries(version ? [...others, ['version', version]] : others));
	}
	async function putBack(): Promise<void> {
		if (!d || !old) return;
		// Who can open it is no part of what it looked like.
		const { name, content } = old.input;
		if (await changes.make(d, { name, content }, `Version ${old.saved.revision} is in use again.`))
			focus.setOption('version', null);
	}
	const enable = (of: Dashboard): Promise<boolean> =>
		changes.make(of, { enabled: true }, `${of.name} is enabled again.`);
</script>

<svelte:window bind:innerHeight={tall} />
<svelte:head><title>{d?.name ?? 'Dashboard'} · flo</title></svelte:head>
<main>
	{#if id === null}
		<Said height={320} nothing="There is no such dashboard. The list has all that you can open." />
	{:else if board.error && !d}
		<Said trouble={troubleOf(board.error)} height={320} again={() => void board.refetch()} />
	{:else if opening.failed}
		<Said trouble={troubleOf(opening.failed)} height={320} />
	{:else if !d || !settled || !shown}<Waiting height={320} />
	{:else}
		<div class="top">
			<div class="name">
				<a href={focus.href('/dashboards')}>Dashboards</a>
				<h1>{old ? old.input.name : d.name}</h1>
			</div>
			<div class="end">
				{#if !own}
					<button class="quiet" onclick={() => open(shown.focus)}>Use its own selection</button>
				{/if}
				{#if may && !d.builtin}
					<a class="control" href={focus.href(`/dashboards/${d.id}/edit`, AS_NOW)}>Change</a>
				{/if}
				{#if may}
					<a
						class="control"
						href={focus.href('/dashboards/new', {
							copy: String(d.id),
							...(old ? { version: String(old.saved.revision) } : {}),
							...AS_NOW
						})}
					>
						Make a copy
					</a>
				{/if}
				{#if !old && d.enabled}
					<a
						class="control"
						href={focus.href(`/wall/${d.id}`, { ...(alone ? { panel: alone.id } : {}), ...AS_NOW })}
					>
						Fill the window
					</a>
				{/if}
				<Actions
					of={d}
					onpage
					{changes}
					shown={old?.input}
					onversions={() => (versions = true)}
					ongone={() => void goto(focus.href('/dashboards'))}
				/>
			</div>
		</div>
		{#if !d.enabled}
			<div class="t-attention bar" role="status">
				<p>
					<b>Disabled{d.disabled_by ? ` by ${d.disabled_by}` : ''}.</b> Read-only accounts do not see
					it.
				</p>
				{#if may}<button class="control" onclick={() => enable(d)}>Enable</button>{/if}
			</div>
		{/if}
		{#if wanted > 0 && wanted !== d.revision}
			<div class="t-attention bar" role="status">
				{#if old}
					<p>
						<b>Version {old.saved.revision},</b> saved {at(old.saved.at)} by {old.saved.by}. It is
						not in use.
					</p>
					<button class="control" onclick={putBack}>Put it back</button>
				{:else if !may}
					<p>
						<b>Not version {wanted}.</b> This is the one in use. Only {WHO.operator} can see another one.
					</p>
				{:else if history.isFetching}<p>Looking for version {wanted}</p>
				{:else}<p><b>Version {wanted} is not here any more.</b> This is the one in use.</p>{/if}
				<button class="control" onclick={() => show(null, d.content)}> Show the one in use </button>
			</div>
		{/if}
		<Partial info={all.data?.info} />
		{#if alone}
			<p class="alone">
				<button class="control" onclick={() => focus.setOption('panel', null)}>
					Show all {plural(shown.panels.length, 'panel')}
				</button>
			</p>
			<div class="one" style:height="{Math.max(heightOf(6), tall - 120)}px">
				<PanelView panel={alone} height={Math.max(heightOf(6), tall - 120)} />
			</div>
		{:else if shown.panels.length === 0}
			<Said
				height={320}
				nothing={may
					? 'This dashboard has no panels. Add one under "Change".'
					: 'This dashboard has no panels yet.'}
			/>
		{:else}
			<Board
				panels={shown.panels}
				full={(panel) => focus.href(path, { ...focus.options(), panel })}
			/>
		{/if}
	{/if}
</main>
{#if versions && d}
	<Versions
		id={d.id}
		revision={d.revision}
		onlook={(revision, input) => ((versions = false), show(String(revision), input.content))}
		onclose={() => (versions = false)}
	/>
{/if}

<style>
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: 8px 20px;
		margin-bottom: 16px;
	}
	.name {
		min-width: 0;
	}
	.name a {
		color: var(--ink-secondary);
		font-size: 13px;
	}
	h1 {
		min-height: 0;
		font-size: 28px;
		line-height: 36px;
	}
	.end {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
		margin-left: auto;
	}
	a.control {
		text-decoration: none;
	}
	.bar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px 12px;
		margin-bottom: 16px;
		padding: 8px 14px;
		border: 1px solid var(--edge-attention);
		border-radius: min(var(--radius-small), 8px);
		background: var(--fill-attention);
		color: var(--ink-attention);
	}
	.bar p {
		flex: 1 1 300px;
		margin: 0;
	}
	.alone {
		margin: 0 0 12px;
	}
	.one {
		display: grid;
		grid-template-rows: minmax(0, 1fr);
	}
	.one > :global(.panel) {
		grid-column: 1;
		min-height: 0;
	}
	.one > :global(.panel > .body) {
		min-height: 0;
		overflow: hidden auto;
	}
</style>
