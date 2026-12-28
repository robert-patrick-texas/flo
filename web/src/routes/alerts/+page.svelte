<script lang="ts">
	/** What is wrong now, what was, the rules, and for admins where the messages go. The bell of the header leads here. */
	import { api } from '#lib/api/client.ts';
	import { useGet, useStatus } from '#lib/ask/ask.ts';
	import {
		at,
		headline,
		RULELESS,
		ruleless,
		UNCHECKED,
		unchecked,
		type Looks
	} from '#lib/alerts/alerts.ts';
	import Earlier from '#lib/alerts/Earlier.svelte';
	import Now from '#lib/alerts/Now.svelte';
	import Rules from '#lib/alerts/Rules.svelte';
	import Ways from '#lib/alerts/Ways.svelte';
	import { plural } from '#lib/format.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { MINUTE } from '#lib/time.ts';

	const VIEWS = [
		{ id: 'now', name: 'Now', role: 'read-only' },
		{ id: 'earlier', name: 'Earlier', role: 'read-only' },
		{ id: 'rules', name: 'Rules', role: 'read-only' },
		{ id: 'messages', name: 'Messages', role: 'admin' }
	] as const;
	const views = $derived(VIEWS.filter((v) => session.may(v.role)));
	const view = $derived(views.find((v) => v.id === focus.option('view'))?.id ?? 'now');

	/** An alert opens within a minute, also when the live updates are cut. */
	let now = $state(Date.now());
	$effect(() => {
		const timer = setInterval(() => {
			now = Date.now();
			if (document.hidden) return;
			void open.refetch();
			void rules.refetch();
		}, MINUTE);
		return () => clearInterval(timer);
	});
	const open = useGet(
		() => ['alerts', 'open'],
		(signal) => api.GET('/alerts', { params: { query: { state: 'open', limit: 200 } }, signal })
	);
	const rules = useGet(
		() => ['alerts', 'rules', 'on'],
		(signal) => api.GET('/alert-rules', { params: { query: { state: 'on', limit: 1000 } }, signal })
	);
	const status = useStatus();
	const oldest = $derived(open.data?.items.map((a) => a.opened_at).sort()[0]);
	/** A rule that cannot be judged must not look like calm, and neither must an answer that did not come. */
	const known = $derived<Looks>(
		rules.data && !rules.error
			? { on: rules.data.total, blind: rules.data.items.filter((r) => r.problem).length }
			: undefined
	);
	const blind = $derived(known?.blind ?? 0);
	/** Why it says nothing that no alert is open. The status can be older than the first rule. */
	const nobody = $derived(
		unchecked(status.data) ? UNCHECKED : ruleless(status.data) && !known?.on ? RULELESS : ''
	);
</script>

<svelte:head><title>Alerts · flo</title></svelte:head>
<main>
	<div class="hero">
		<div>
			<h1>
				{open.data?.total === 0 && nobody
					? nobody
					: open.data
						? headline(open.data.items, open.data.total, known, session.may('operator'))
						: 'Alerts'}
			</h1>
			<p class="lead">
				{#if oldest}The oldest is from {at(oldest, now)}.{/if}
				{#if known?.on}{`${plural(known.on, 'rule')} ${known.on === 1 ? 'is' : 'are'} on${blind === 0 ? ', and flo looks each minute' : ''}.`}{/if}
				{#if blind > 0}<b>
						<span aria-hidden="true">▲</span>
						{blind === 1 ? 'One rule cannot' : `${blind} rules cannot`} be judged now: look under Rules.
					</b>{/if}
			</p>
		</div>
		<div class="seg" role="group" aria-label="What to show">
			{#each views as v (v.id)}
				<button
					aria-pressed={view === v.id}
					onclick={() => focus.setOption('view', v.id === 'now' ? null : v.id)}
				>
					{v.name}{v.id === 'now' && open.data && open.data.total > 0 ? ` ${open.data.total}` : ''}
				</button>
			{/each}
		</div>
	</div>
	{#if view === 'now'}
		<Now ask={open} {now} called={focus.option('alert')} rules={known} />
	{:else if view === 'earlier'}<Earlier {now} />
	{:else if view === 'rules'}<Rules />
	{:else}<Ways />{/if}
</main>

<style>
	b {
		color: var(--ink-attention);
		font-weight: 600;
	}
</style>
