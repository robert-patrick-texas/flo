<script lang="ts">
	/** One open alert: what is wrong, why flo says so, the chart, and who looks at it. */
	import { answer, api } from '../api/client.ts';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import { at, chartOf, lasted, pageOf, type Alert } from './alerts.ts';
	import Severity from './Severity.svelte';

	interface Props {
		alert: Alert;
		now: number;
		/** The link of a message leads to this one. */
		called?: boolean;
		onseen: () => void;
	}
	let { alert, now, called = false, onseen }: Props = $props();
	const share = $derived(alert.value && alert.limit ? alert.value / alert.limit : null);
	let busy = $state(false);

	function show(node: HTMLElement): void {
		if (called) node.scrollIntoView({ block: 'center' });
	}
	async function seen(): Promise<void> {
		if (busy) return;
		busy = true;
		try {
			await answer(api.POST('/alerts/{id}/seen', { params: { path: { id: alert.id } } }));
			onseen();
		} catch (e) {
			notices.say(e instanceof Error ? e.message : 'It was not saved.', { bad: true });
		} finally {
			busy = false;
		}
	}
</script>

<article
	class={['t-panel', alert.severity, { called }]}
	aria-labelledby="alert-{alert.id}"
	{@attach show}
>
	<header>
		<Severity of={alert.severity} />
		<h2 id="alert-{alert.id}">{alert.title}</h2>
		<p class="since">
			since <time datetime={alert.opened_at}>{at(alert.opened_at, now)}</time>, {lasted(alert, now)}
		</p>
	</header>
	<p class="why">{alert.why}</p>
	{#if share !== null && share >= 1}
		<!-- The limit stands in the middle, so that twice the limit fills the bar. -->
		<div class="bar" aria-hidden="true">
			<i style:width="{Math.min(100, share * 50)}%"></i><b></b>
		</div>
	{/if}
	<footer>
		<a class="control main" href={chartOf(alert, now)}>Open the chart</a>
		{#each alert.about as ref (ref.kind + ref.id)}
			{const page = $derived(pageOf(ref))}
			{#if page}<a class="quiet" href={page}>{ref.name}</a>{:else}<span class="thing">
					{ref.name}
				</span>{/if}
		{/each}
		<span class="rule">
			Rule: {alert.rule.name}{alert.restricted ? '. Only operators and admins see this' : ''}
		</span>
		{#if alert.seen_at}
			<span class="seen">
				✓ {alert.seen_by || 'Someone'} looks at it since {at(alert.seen_at, now)}
			</span>
		{:else if session.may('operator')}
			<button class="control" aria-disabled={busy} onclick={() => void seen()}>I look at it</button>
		{/if}
	</footer>
</article>

<style>
	article {
		display: grid;
		gap: 10px;
		min-width: 0;
		padding: 14px 18px 14px;
		border-left: 5px solid var(--edge-attention);
		border-radius: min(var(--radius-small), 8px);
	}
	.critical {
		border-left-color: var(--edge-error);
	}
	.called {
		outline: 2px solid var(--action);
		outline-offset: 2px;
	}
	header {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 12px;
	}
	h2 {
		flex: 1 1 260px;
		min-width: 0;
		margin: 0;
		font: 600 18px/24px var(--font-body);
		letter-spacing: 0;
		overflow-wrap: anywhere;
	}
	.since {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.why {
		max-width: 90ch;
		margin: 0;
		font-size: 14.5px;
		line-height: 21px;
		overflow-wrap: anywhere;
	}
	.bar {
		position: relative;
		max-width: 420px;
		height: 8px;
		border-radius: 4px;
		background: var(--tint);
		overflow: hidden;
	}
	.bar i {
		position: absolute;
		inset: 0 auto 0 0;
		background: var(--edge-attention);
	}
	.critical .bar i {
		background: var(--edge-error);
	}
	.bar b {
		position: absolute;
		inset: 0 auto 0 50%;
		width: 2px;
		background: var(--ink);
	}
	footer {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px 10px;
	}
	.main {
		font-weight: 600;
		text-decoration: none;
	}
	.quiet {
		text-decoration: none;
	}
	.thing {
		padding: 0 6px;
		font-size: 13px;
	}
	.rule {
		margin-left: auto;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	.seen {
		color: var(--ink-secondary);
		font-size: 13px;
	}
</style>
