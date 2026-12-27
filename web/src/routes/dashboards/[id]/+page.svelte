<script lang="ts">
	/** One dashboard. The selection of the page drives every panel, and a click in one of them narrows the others. */
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiProblem } from '#lib/api/client.ts';
	import { chart, useAnswer } from '#lib/ask/ask.ts';
	import Actions from '#lib/dashboards/Actions.svelte';
	import '#lib/dashboards/add.ts';
	import Board from '#lib/dashboards/Board.svelte';
	import {
		asInput,
		idIn,
		store,
		useDashboard,
		useVersions
	} from '#lib/dashboards/boards.svelte.ts';
	import { inputOf } from '#lib/dashboards/file.ts';
	import { firstAddress, OPEN, ownAddress } from '#lib/dashboards/open.ts';
	import { heightOf, sameFocus } from '#lib/dashboards/panels.ts';
	import PanelView from '#lib/dashboards/PanelView.svelte';
	import Versions from '#lib/dashboards/Versions.svelte';
	import { plural } from '#lib/format.ts';
	import Partial from '#lib/frame/Partial.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { full } from '#lib/time.ts';

	const id = $derived(idIn(page.params['id']));
	const path = $derived(page.url.pathname);
	const board = useDashboard(() => id);
	const d = $derived(board.data);
	let versions = $state(false);
	let failed = $state.raw<Error | null>(null);

	/** The first time, its own selection goes into the address. The panels wait for that, so that they ask once. */
	const settled = $derived(focus.option(OPEN) !== null);
	$effect(() => {
		if (!d || settled || d.id !== id) return;
		failed = null;
		firstAddress(path, d.content.focus).then(
			(to) => (to === null ? undefined : goto(to, { replace: true })),
			(e: Error) => (failed = e)
		);
	});
	const own = $derived(
		d ? sameFocus(d.content.focus, { ...focus.ask(), time: focus.view.whole }) : true
	);
	const reset = async (): Promise<void> => {
		if (d) await goto(await ownAddress(path, d.content.focus, focus.options()));
	};

	/** The same question as that of the note above, so it costs nothing. */
	const all = useAnswer(() => (settled ? chart({ kind: 'series', direction: 'both' }) : null));

	/** An earlier version stands on the page before anyone puts it back. */
	const wanted = $derived(Number(focus.option('version') ?? 0));
	const history = useVersions(
		() => id ?? 0,
		() => id !== null && wanted > 0 && session.may('operator')
	);
	const old = $derived.by(() => {
		const saved = history.data?.items.find((s) => s.revision === wanted);
		if (!saved || wanted === d?.revision) return null;
		try {
			return { saved, input: inputOf(saved.content) };
		} catch {
			return null;
		}
	});
	const shown = $derived(old ? old.input.content : d?.content);
	const alone = $derived(shown?.panels.find((p) => p.id === focus.option('panel')));
	let tall = $state(900);
	const may = $derived(session.may('operator'));

	async function putBack(): Promise<void> {
		if (!d || !old) return;
		try {
			// Who can open it is no part of what it looked like.
			await store(
				d.id,
				d.revision,
				asInput(d, { name: old.input.name, content: old.input.content })
			);
			notices.say(`Version ${old.saved.revision} is in use again.`);
			focus.setOption('version', null);
		} catch (e) {
			if (!(e instanceof ApiProblem)) throw e;
			notices.say(e.message, { bad: true });
		}
	}
	async function enable(): Promise<void> {
		if (!d) return;
		try {
			await store(d.id, d.revision, asInput(d, { enabled: true }));
			notices.say(`${d.name} is enabled again.`);
		} catch (e) {
			if (!(e instanceof ApiProblem)) throw e;
			notices.say(e.message, { bad: true });
		}
	}
</script>

<svelte:window bind:innerHeight={tall} />
<svelte:head><title>{d?.name ?? 'Dashboard'} · flo</title></svelte:head>
<main>
	{#if id === null}
		<Said height={320} nothing="There is no such dashboard. The list has all that you can open." />
	{:else if board.error && !d}
		<Said trouble={troubleOf(board.error)} height={320} again={() => void board.refetch()} />
	{:else if failed}
		<Said trouble={troubleOf(failed)} height={320} />
	{:else if !d || !settled}<Waiting height={320} />
	{:else}
		<div class="top">
			<div class="name">
				<a href={focus.href('/dashboards')}>Dashboards</a>
				<h1>{old ? old.input.name : d.name}</h1>
			</div>
			<div class="end">
				{#if !own}<button class="quiet" onclick={reset}>Use its own selection</button>{/if}
				{#if may && !d.builtin}
					<a class="control" href={focus.href(`/dashboards/${d.id}/edit`)}>Change</a>
				{/if}
				{#if may}
					<a class="control" href={focus.href('/dashboards/new', { copy: String(d.id) })}>
						Make a copy
					</a>
				{/if}
				<Actions
					of={d}
					onpage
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
				{#if may}<button class="control" onclick={enable}>Enable</button>{/if}
			</div>
		{/if}
		{#if wanted > 0 && may && wanted !== d.revision}
			<div class="t-attention bar" role="status">
				{#if old}
					<p>
						<b>Version {old.saved.revision},</b> saved {full(Date.parse(old.saved.at))} by {old
							.saved.by}. It is not in use.
					</p>
					<button class="control" onclick={putBack}>Put it back</button>
				{:else if history.isFetching}<p>Looking for version {wanted}</p>
				{:else}<p><b>Version {wanted} is not here any more.</b> This is the one in use.</p>{/if}
				<button class="control" onclick={() => focus.setOption('version', null)}>
					Show the one in use
				</button>
			</div>
		{/if}
		<Partial info={all.data?.info} />
		{#if alone}
			<p class="alone">
				<button class="control" onclick={() => focus.setOption('panel', null)}>
					Show all {plural(shown?.panels.length ?? 0, 'panel')}
				</button>
			</p>
			<div class="one" style:height="{Math.max(heightOf(6), tall - 120)}px">
				<PanelView panel={alone} height={Math.max(heightOf(6), tall - 120)} />
			</div>
		{:else if shown?.panels.length === 0}
			<Said
				height={320}
				nothing={may
					? 'This dashboard has no panels. Add one under "Change".'
					: 'This dashboard has no panels yet.'}
			/>
		{:else if shown}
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
		onlook={(revision) => ((versions = false), focus.setOption('version', String(revision)))}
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
