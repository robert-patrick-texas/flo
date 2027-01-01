<script lang="ts">
	/** What is to fix at one router, each thing with what to type or to press, and then what flo cannot judge. */
	import InterfaceProposals from '#lib/admin/InterfaceProposals.svelte';
	import type { Schema } from '#lib/api/client.ts';
	import type { Asked } from '#lib/ask/ask.ts';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import { rooted } from '#lib/root.ts';
	import Lines from './Lines.svelte';
	import { nameOf, toFix } from './words.ts';

	interface Props {
		row: Schema['RouterChecks'];
		/** Of all routers. */
		proposals: Asked<Schema['MeasuredProposalList']>;
	}
	let { row, proposals }: Props = $props();
	const fix = $derived(toFix(row));
	const unknown = $derived(row.checks.filter((c) => c.state === 'unknown'));
	const mine = $derived(proposals.data?.items.filter((p) => p.router.id === row.router.id) ?? []);
</script>

{#if fix.length === 0}<p>
		{unknown.length === 0 ? 'Every check is good.' : 'No check says Fix.'}
	</p>{/if}
<div class="things">
	{#each fix as c, i (c.id)}
		<section aria-labelledby="fix-{c.id}">
			<h3 id="fix-{c.id}">{i + 1}. {nameOf(c.id)}: {c.text}</h3>
			{#if c.next}<p>{c.next}</p>{/if}
			{#if c.lines}<Lines lines={c.lines} about={nameOf(c.id)} />{/if}
			{#if c.id === 'roles'}
				{#if proposals.error}
					<Said trouble={troubleOf(proposals.error)} again={() => void proposals.refetch()} />
				{:else}<InterfaceProposals proposals={mine} said />{/if}
				<p><a href={rooted(`/admin/interfaces?router=${row.router.id}`)}>All its interfaces</a></p>
			{:else if c.id === 'counted-once'}<p><a href={rooted('/quality')}>Data quality</a></p>{/if}
		</section>
	{/each}
</div>
{#if unknown.length > 0}
	<h3>Not known yet</h3>
	<dl>
		{#each unknown as c (c.id)}
			<div>
				<dt>{nameOf(c.id)}</dt>
				<dd>{c.text}. {c.next ?? ''}</dd>
			</div>
		{/each}
	</dl>
{/if}

<style>
	.things {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 420px), 1fr));
		gap: 16px 28px;
	}
	section {
		min-width: 0;
	}
	h3 {
		margin: 0 0 6px;
		font: 600 14px/20px var(--font-body);
	}
	p {
		margin: 0 0 10px;
		color: var(--ink-secondary);
	}
	p a {
		display: inline-block;
		padding: 3px 0;
	}
	.things + h3 {
		margin-top: 16px;
	}
	dl {
		display: grid;
		gap: 6px;
		margin: 0;
	}
	dl div {
		display: grid;
		grid-template-columns: 150px minmax(0, 1fr);
		gap: 0 12px;
	}
	dt,
	dd {
		margin: 0;
	}
	dd {
		color: var(--ink-secondary);
	}
	@media (max-width: 760px) {
		dl div {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
