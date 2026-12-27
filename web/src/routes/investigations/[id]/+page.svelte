<script lang="ts">
	/** One investigation: its notes, and its charts with the numbers of the time when each was pinned. */
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiProblem, type Schema } from '#lib/api/client.ts';
	import { copyText } from '#lib/copy.ts';
	import { idIn } from '#lib/dashboards/boards.svelte.ts';
	import Sure from '#lib/dashboards/Sure.svelte';
	import { plural } from '#lib/format.ts';
	import Icon from '#lib/frame/Icon.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { at } from '#lib/time.ts';
	import CaseForm from '../CaseForm.svelte';
	import PinCard from '../PinCard.svelte';
	import PinForm from '../PinForm.svelte';
	import { changeOf, moved, type Investigation, type Pin } from '../pins.ts';
	import { change, inputOf, remove, useOne } from '../store.svelte.ts';

	const id = $derived(idIn(page.params['id']));
	const one = useOne(() => id);
	const x = $derived(one.data);
	const may = $derived(session.may('operator'));
	let editing = $state(false);
	/** The form begins with the words that were there, and saves only while they still are. */
	let words = $state.raw<{ pin: Pin; of: Investigation }>();
	let gone = $state.raw<Pin>();
	let deleting = $state(false);
	let busy = $state(false);
	/** A click that changes something at once. A second one waits for it. */
	async function now(what: Partial<Schema['InvestigationInput']>, said?: string): Promise<void> {
		if (busy || !x) return;
		busy = true;
		try {
			await change(x, inputOf(x, what));
			if (said) notices.say(said);
		} catch (e) {
			if (!(e instanceof ApiProblem)) throw e;
			notices.say(e.message, { bad: true });
		} finally {
			busy = false;
		}
	}
	async function link(): Promise<void> {
		const url = new URL(page.url.pathname, location.href).href;
		notices.say(
			(await copyText(url))
				? 'The link is on the clipboard. People need an account on flo to open it.'
				: `Copy this link: ${url}`
		);
	}
</script>

<svelte:head><title>{x?.title ?? 'Investigation'} · flo</title></svelte:head>
<main>
	{#if id === null}
		<Said height={320} nothing="There is no such investigation. The list has all of them." />
	{:else if one.error && x?.id !== id}
		<Said trouble={troubleOf(one.error)} height={320} again={() => void one.refetch()} />
	{:else if !x || x.id !== id}<Waiting height={320} />
	{:else}
		<div class="top">
			<div class="name">
				<a href={focus.href('/investigations')}>Investigations</a>
				<h1>{x.title}</h1>
				<p>
					{#if x.ticket}<span class="tag">{x.ticket}</span>{/if}
					<span class={['tag', { open: x.open }]}>{x.open ? 'Open' : 'Closed'}</span>
					{x.owner} began it {at(x.created_at)}.
					{#if x.updated_by}Last change {at(x.updated_at)}, by {x.updated_by}.{/if}
				</p>
			</div>
			<div class="acts">
				{#if may}
					<button class="control" onclick={() => (editing = true)}>Change</button>
					<button
						class="control"
						onclick={() =>
							void now({ open: !x.open }, x.open ? 'It is closed.' : 'It is open again.')}
					>
						{x.open ? 'Close it' : 'Open it again'}
					</button>
				{/if}
				<button class="control" onclick={link}><Icon name="share" size={16} />Copy the link</button>
				<a class="control" href={focus.href(`/investigations/${x.id}/print`)}>Print</a>
				{#if session.may('admin')}
					<button class="control" onclick={() => (deleting = true)}>Delete</button>
				{/if}
			</div>
		</div>
		{#if x.expired_pins}
			<p class="t-attention bar" role="status">
				<b>
					The detail behind {x.expired_pins === x.pins.length
						? 'these charts'
						: plural(x.expired_pins, 'chart')} has expired.
				</b>
				The charts show the numbers that were kept. "Open this view" finds less now, or nothing.
			</p>
		{:else if x.expired_pins === null}
			<p class="t-attention bar" role="status">
				<b>The flow database does not answer.</b>
				The charts show what was kept. It is not known whether the detail behind them is still there.
			</p>
		{/if}
		<div class={{ sides: x.note }}>
			{#if x.note}
				<aside class="t-panel" aria-label="Notes">
					<h2>Notes</h2>
					<p>{x.note}</p>
				</aside>
			{/if}
			<div class="pins">
				{#each x.pins as p, i (p.id)}
					<PinCard pin={p}>
						{#if may}
							{#each [-1, 1] as const as by (by)}
								<button
									class="quiet"
									aria-label="{by < 0 ? 'Up' : 'Down'}: {p.title}"
									aria-disabled={busy || (by < 0 ? i === 0 : i === x.pins.length - 1)}
									onclick={() =>
										x.pins[i + by] && void now({ keep_pins: moved(x.pins, i, by).map(changeOf) })}
								>
									{by < 0 ? 'Up' : 'Down'}
								</button>
							{/each}
							<button
								class="quiet"
								aria-label="Change: {p.title}"
								onclick={() => (words = { pin: p, of: x })}
							>
								Change
							</button>
							<button class="quiet" aria-label="Take away: {p.title}" onclick={() => (gone = p)}>
								Take away
							</button>
						{/if}
					</PinCard>
				{:else}
					<Said
						height={240}
						nothing={may
							? 'No chart is pinned here yet. Open the menu of any chart, and choose "Pin to an investigation".'
							: 'No chart is pinned here yet.'}
					/>
				{/each}
			</div>
		</div>
	{/if}
</main>
{#if editing && x}<CaseForm of={x} onclose={() => (editing = false)} />{/if}
{#if words}
	{const { pin, of } = $derived(words)}
	<PinForm
		{pin}
		save={async (to) => {
			const keep_pins = of.pins.map((p) => changeOf(p.id === pin.id ? { ...p, ...to } : p));
			await change(of, inputOf(of, { keep_pins }));
		}}
		onclose={() => (words = undefined)}
	/>
{/if}
{#if gone && x}
	<Sure
		title="Take away {gone.title}?"
		main="Take away"
		danger
		run={async () => {
			const keep_pins = x.pins.filter((p) => p.id !== gone?.id).map(changeOf);
			await change(x, inputOf(x, { keep_pins }));
		}}
		onclose={() => (gone = undefined)}
	>
		<p>
			Its note and its numbers go with it. When the flows have expired, nobody can pin it again.
		</p>
	</Sure>
{/if}
{#if deleting && x}
	<Sure
		title="Delete {x.title}?"
		main="Delete"
		danger
		run={async () => {
			await remove(x);
			notices.say(`${x.title} is deleted.`);
			await goto(focus.href('/investigations'));
		}}
		onclose={() => (deleting = false)}
	>
		<p>No page of flo brings it back. Close it instead if someone may still need it.</p>
	</Sure>
{/if}

<style>
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: 12px 20px;
		margin-bottom: 20px;
	}
	.name {
		flex: 1 1 420px;
		min-width: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.name a {
		color: inherit;
	}
	h1 {
		min-height: 0;
		color: var(--ink);
		font-size: 28px;
		line-height: 36px;
	}
	.name p {
		margin: 6px 0 0;
	}
	.tag {
		display: inline-block;
		margin-right: 6px;
		padding: 0 7px;
		border: 1px solid var(--border);
		border-radius: 4px;
		color: var(--ink);
		overflow-wrap: anywhere;
	}
	.tag.open {
		border-color: var(--edge-control);
		background: var(--tint);
		font-weight: 600;
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	a.control {
		text-decoration: none;
	}
	.bar {
		margin: 0 0 16px;
		padding: 9px 14px;
		border: 1px solid var(--edge-attention);
		border-radius: min(var(--radius-small), 8px);
		background: var(--fill-attention);
		color: var(--ink-attention);
		font-size: 13.5px;
	}
	.pins {
		display: grid;
		gap: 16px;
		min-width: 0;
	}
	/* The notes stay in sight while the charts go by. */
	.sides {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(260px, 340px);
		align-items: start;
		gap: 16px;
	}
	aside {
		position: sticky;
		top: 16px;
		grid-column: 2;
		grid-row: 1;
		max-height: calc(100vh - 32px);
		padding: 14px 16px;
		overflow: auto;
		border-radius: min(var(--radius-small), 8px);
	}
	h2 {
		margin: 0 0 6px;
		font: 600 15px/20px var(--font-body);
		letter-spacing: 0;
	}
	aside p {
		margin: 0;
		line-height: 21px;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
	@media (max-width: 1080px) {
		.sides {
			grid-template-columns: minmax(0, 1fr);
		}
		aside {
			position: static;
			grid-column: 1;
			max-height: none;
		}
	}
</style>
