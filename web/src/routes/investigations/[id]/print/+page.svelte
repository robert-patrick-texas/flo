<script lang="ts">
	/**
	 * An investigation as a document: for a printer, or as a PDF. It is as wide as a sheet from the start, so that each chart is
	 * drawn once, and stands on the paper as it stands here.
	 */
	import { page } from '$app/state';
	import { idIn } from '#lib/dashboards/boards.svelte.ts';
	import Mark from '#lib/frame/Mark.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { missing, troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { need } from '#lib/state/names.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import NumbersTable from '#lib/table/NumbersTable.svelte';
	import { full, at } from '#lib/time.ts';
	import { captionOf, focusOf, infoOf, lookOfPin } from '../../pins.ts';
	import PinPicture from '../../PinPicture.svelte';
	import { useOne } from '../../store.svelte.ts';
	import { tableOf } from '../../tables.ts';

	const id = $derived(idIn(page.params['id']));
	const one = useOne(() => id);
	const x = $derived(one.data);
	const opened = Date.now();
	$effect(() => need(x?.pins.flatMap((p) => focusOf(p).selection ?? []) ?? []));
</script>

<svelte:head><title>{x?.title ?? 'Investigation'} · flo</title></svelte:head>
<main>
	{#if id === null}
		<Said height={320} nothing="There is no such investigation. The list has all of them." />
	{:else if one.error}
		<Said trouble={troubleOf(one.error)} height={320} again={() => void one.refetch()} />
	{:else if !x}<Waiting height={320} />
	{:else}
		<nav class="screen" aria-label="This page">
			<a class="control" href={focus.href(`/investigations/${x.id}`)}>Back</a>
			<button class="main t-primary" onclick={() => print()}>Print, or save as PDF</button>
		</nav>
		<header>
			<p class="mark"><Mark size={16} />flo, investigation {x.id}</p>
			<h1>{x.title}</h1>
			<dl>
				{#if x.ticket}<div>
						<dt>Ticket</dt>
						<dd>{x.ticket}</dd>
					</div>{/if}
				<div>
					<dt>State</dt>
					<dd>{x.open ? 'Open' : 'Closed'}</dd>
				</div>
				<div>
					<dt>Began</dt>
					<dd>{at(x.created_at)}, {x.owner}</dd>
				</div>
				<div>
					<dt>Last change</dt>
					<dd>{at(x.updated_at)}{x.updated_by ? `, ${x.updated_by}` : ''}</dd>
				</div>
				<div>
					<dt>Printed</dt>
					<dd>{full(opened)}, {session.me?.name}</dd>
				</div>
			</dl>
		</header>
		{#if x.note}<p class="note">{x.note}</p>{/if}
		{#each x.pins as p, i (p.id)}
			{const look = $derived(lookOfPin(p))}
			{const lacks = $derived(missing(infoOf(p)))}
			<section class={{ long: !look || look.id === 'table' }} aria-labelledby="pin-{p.id}">
				<h2 id="pin-{p.id}">{i + 1}. {p.title}</h2>
				<p class="about">{captionOf(p)}</p>
				{#if lacks.length > 0}<p class="about">{lacks.join(' ')}</p>{/if}
				{#if look}<PinPicture pin={p} {look} />
				{:else}<NumbersTable numbers={tableOf(p)} caption={p.title} />{/if}
				{#if p.note}<p class="note">{p.note}</p>{/if}
				<p class="about">
					Pinned by {p.by}, {at(p.at)}.{p.cut ? ' Only the largest rows were kept.' : ''}{p.expired
						? ' The detail behind it has expired since.'
						: ''}
				</p>
			</section>
		{:else}<p>No chart is pinned here.</p>{/each}
	{/if}
</main>

<style>
	/* A4 and Letter both have room for this between their margins. */
	main {
		width: min(740px, 100%);
		min-height: 100vh;
		margin: 0 auto;
		padding: 24px 28px 56px;
		background: var(--surface);
	}
	.screen {
		display: flex;
		justify-content: space-between;
		gap: 8px;
		margin-bottom: 28px;
	}
	.screen a {
		text-decoration: none;
	}
	.main {
		height: max(32px, var(--touch));
		padding: 0 14px;
		border: 0;
		border-radius: var(--corner);
		font-weight: 600;
	}
	header {
		padding-bottom: 14px;
		border-bottom: 2px solid var(--ink);
	}
	.mark {
		display: flex;
		align-items: center;
		gap: 7px;
		margin: 0 0 8px;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	h1 {
		min-height: 0;
		font-size: 28px;
		line-height: 34px;
	}
	dl {
		display: flex;
		flex-wrap: wrap;
		gap: 8px 28px;
		margin: 12px 0 0;
		font-size: 12.5px;
		line-height: 17px;
	}
	dt {
		color: var(--ink-muted);
	}
	dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.note {
		margin: 14px 0;
		font-size: 14.5px;
		line-height: 21px;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
	section {
		margin-top: 26px;
	}
	h2 {
		margin: 0;
		font: 600 17px/22px var(--font-body);
		letter-spacing: 0;
	}
	.about {
		margin: 2px 0 8px;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 17px;
		white-space: pre-wrap;
	}
	@page {
		margin: 14mm;
	}
	@media print {
		main {
			width: auto;
			min-height: 0;
			padding: 0;
			background: none;
			print-color-adjust: exact;
			-webkit-print-color-adjust: exact;
		}
		.screen {
			display: none;
		}
		section {
			break-inside: avoid;
		}
		h2,
		h2 + .about {
			break-after: avoid;
		}
		section > p:last-child {
			break-before: avoid;
		}
		/* Paper does not scroll: a long table goes on over the pages. */
		.long {
			break-inside: auto;
		}
		.long :global(.scroll) {
			max-height: none !important;
			overflow: visible;
		}
		.long :global(tr) {
			break-inside: avoid;
		}
		/* The browser would repeat the head on each page without its words, which are buttons. */
		.long :global(thead) {
			display: table-row-group;
		}
		/* A table that is wider than the paper would make all of it smaller. */
		.long :global(:is(th, td)) {
			position: static;
			white-space: normal;
		}
	}
</style>
