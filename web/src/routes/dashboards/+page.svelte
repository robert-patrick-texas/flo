<script lang="ts">
	/** All dashboards that the person can open: those of flo, shared ones and their own. */
	import { goto } from '$app/navigation';
	import { api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Actions from '#lib/dashboards/Actions.svelte';
	import { handed, turns, type Dashboard } from '#lib/dashboards/boards.svelte.ts';
	import { fromFile, MOST_BYTES, NotADashboard } from '#lib/dashboards/file.ts';
	import Card from '#lib/dashboards/Card.svelte';
	import Cards from '#lib/dashboards/Cards.svelte';
	import { count, plural } from '#lib/format.ts';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { day } from '#lib/time.ts';

	const PAGE = 60;
	/** The API gives no more at once. */
	const MOST = 1000;
	const OF = [
		['', 'All'],
		['me', 'Mine'],
		['shared', 'Shared']
	] as const;
	let of = $state<(typeof OF)[number][0]>('');
	let off = $state(false);
	let find = $state('');
	let most = $state(PAGE);
	let input: HTMLInputElement;
	const make = $derived(session.may('operator'));
	const query = $derived({
		limit: most,
		state: off ? ('disabled' as const) : ('on' as const),
		...(of ? { of } : {}),
		...(find.trim() ? { find: find.trim() } : {})
	});
	const boards = useGet(
		() => ['dashboards', 'list', query, turns()],
		(signal) => api.GET('/dashboards', { params: { query }, signal })
	);
	const items = $derived(boards.data?.items ?? []);

	/** "Yours, shared, 6 panels, changed Dec 20" */
	const about = (d: Dashboard): string =>
		[
			d.builtin ? 'Comes with flo' : d.mine ? 'Yours' : d.owner,
			...(d.builtin ? [] : [d.shared ? 'shared' : 'personal']),
			plural(d.content.panels.length, 'panel'),
			...(d.builtin ? [] : [`changed ${day(Date.parse(d.updated_at))}`])
		].join(', ');

	async function read(): Promise<void> {
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		try {
			if (file.size > MOST_BYTES) throw new NotADashboard('It is larger than 1 MB.');
			handed.file = fromFile(await file.text());
		} catch (e) {
			if (!(e instanceof NotADashboard)) throw e;
			notices.say(`${file.name} is no dashboard of flo. ${e.message}`, { bad: true });
			return;
		}
		await goto(focus.href('/dashboards/new', { from: 'file' }));
	}
</script>

<svelte:head><title>Dashboards · flo</title></svelte:head>
<main>
	<div class="top">
		<h1>Dashboards</h1>
		<input
			type="search"
			aria-label="Find a dashboard"
			placeholder="Find by name"
			maxlength={200}
			bind:value={find}
		/>
		<div class="seg" role="group" aria-label="Which ones">
			{#each OF as [id, name] (id)}
				<button aria-pressed={of === id} onclick={() => (of = id)}>{name}</button>
			{/each}
		</div>
		{#if make}
			<button class="control" aria-pressed={off} onclick={() => (off = !off)}>Disabled ones</button>
			<div class="end">
				<button class="control" onclick={() => input.click()}>Open a file</button>
				<a class="main t-primary" href={focus.href('/dashboards/new')}>New dashboard</a>
			</div>
		{/if}
		<input
			class="file"
			type="file"
			accept=".json,application/json"
			tabindex="-1"
			aria-label="File of a dashboard"
			bind:this={input}
			onchange={read}
		/>
	</div>
	{#if boards.error}
		<Said trouble={troubleOf(boards.error)} height={320} again={() => void boards.refetch()} />
	{:else if !boards.data}<Waiting height={320} />
	{:else if items.length === 0}
		<Said
			height={320}
			nothing={find.trim()
				? `No dashboard has "${find.trim()}" in its name.`
				: off
					? 'No dashboard is disabled.'
					: make
						? 'No dashboard here yet. Make one under "New dashboard".'
						: 'No dashboard here yet. An operator can make one.'}
		/>
	{:else}
		<Cards old={boards.isPlaceholderData}>
			{#each items as d (d.id)}
				<Card href={focus.href(`/dashboards/${d.id}`)} name={d.name} panels={d.content.panels}>
					<p>{about(d)}</p>
					{#if !d.enabled}<p class="off">
							Disabled{d.disabled_by ? ` by ${d.disabled_by}` : ''}
						</p>{/if}
					{#if !d.shared && !d.mine && !d.builtin}<p>flo logs that you open it.</p>{/if}
					{#snippet menu()}<Actions of={d} />{/snippet}
				</Card>
			{/each}
		</Cards>
		{#if boards.data.next && most === MOST}
			<p class="more">
				These are {count(items.length)} of {count(boards.data.total)}. Find the others by name.
			</p>
		{:else if boards.data.next}
			<button class="control more" onclick={() => (most = Math.min(MOST, most + PAGE))}>
				Show more: {count(items.length)} of {count(boards.data.total)}
			</button>
		{/if}
	{/if}
</main>

<style>
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 10px 12px;
		margin-bottom: 20px;
	}
	h1 {
		min-height: 0;
		margin-right: 12px;
		font-size: 28px;
		line-height: 36px;
	}
	input[type='search'] {
		width: 220px;
		height: max(32px, var(--touch));
		padding: 0 10px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
	}
	.file {
		display: none;
	}
	.control[aria-pressed='true'] {
		border-color: var(--edge-control);
		background: var(--tint);
		font-weight: 600;
	}
	.end {
		display: flex;
		gap: 8px;
		margin-left: auto;
	}
	.main {
		display: inline-flex;
		align-items: center;
		height: max(32px, var(--touch));
		padding: 0 14px;
		border-radius: var(--corner);
		font-weight: 600;
		text-decoration: none;
	}
	.off {
		color: var(--ink-warning);
	}
	.more {
		width: fit-content;
		margin: 20px auto 0;
	}
</style>
