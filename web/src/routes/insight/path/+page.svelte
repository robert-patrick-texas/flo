<script lang="ts">
	/** Which routers carried this traffic? Both ways between two ends. Without two ends: where the two directions differ. */
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { count, plural, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import type { Option } from '#lib/frame/pickers.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { learn, nameOf, need } from '#lib/state/names.svelte.ts';
	import type { Term } from '#lib/state/terms.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { HOUR, length, MINUTE, period, when } from '#lib/time.ts';
	import EndPicker from './EndPicker.svelte';
	import { endsOf, fit, wire } from './ends.ts';
	import { headline, names, ofChanges, ofDifferences, ofPath, passed } from './path.ts';
	import Way from './Way.svelte';

	type Difference = Schema['PathDifference'];
	type Change = Schema['PathChange'];
	const pair = $derived(endsOf(focus.terms));
	const cut = $derived(fit(focus.terms).length < focus.terms.length);
	/** Both questions are about both ways, whatever direction the other pages show. */
	const body = $derived(
		pair
			? {
					near: wire(pair.near),
					far: wire(pair.far),
					selection: fit(pair.rest),
					time: focus.time
				}
			: null
	);
	const wide = $derived(pair ? null : { selection: fit(focus.terms), time: focus.time });
	const path = useGet(
		() => ['path', body],
		(signal) =>
			api.POST('/path', { body: body ?? { near: '', far: '', time: focus.time }, signal }),
		() => body !== null
	);
	const differences = useGet(
		() => ['path', 'differences', wide],
		(signal) => api.POST('/path/differences', { body: wide ?? { time: focus.time }, signal }),
		() => wide !== null
	);
	$effect(() => {
		if (pair) need([pair.near, pair.far]);
	});
	const named = (t: Term | undefined): string | undefined =>
		t && nameOf(t.field, t.values[0] ?? '');
	const near = $derived(named(pair?.near) ?? '');
	const far = $derived(named(pair?.far) ?? '');
	/** An old answer stays while the next one loads. It must not stand under the names of the new ends. */
	const now = $derived(pair && !path.isPlaceholderData ? path.data : undefined);
	const list = $derived(!pair && !differences.isPlaceholderData ? differences.data : undefined);
	const info = $derived(pair ? now?.info : list?.info);
	/** Both answers compare all routers of the period. The last hour of a longer one can say something else. */
	const long = $derived.by(() => {
		if (!info || info.coverage.status === 'none' || (pair && now?.differ !== false)) return null;
		const [from, to] = [Date.parse(info.from), Date.parse(info.to)];
		return to - from > HOUR ? { from: to - HOUR, to } : null;
	});
	const whole = $derived(long ? ' over the period as a whole' : '');

	/** The end that stays, when only the other one is chosen anew. */
	const single = $derived(
		focus.terms.filter((t) => endsOf([t, { field: 'far.site', values: ['1'] }]))
	);
	function choose(end: 'near' | 'far', o: Option): void {
		learn('site', o.id, o.detail && o.id !== '1' ? `${o.name} ${o.detail}` : o.name);
		const was = {
			near: pair?.near ?? single[0],
			far: pair?.far ?? focus.terms.find((t) => t.field === 'far.site' && t.values.length === 1)
		};
		const mine = { field: end === 'near' ? 'site' : 'far.site', op: 'is' as const, values: [o.id] };
		const other = end === 'near' ? was.far : was.near;
		const gone = [was.near, was.far, ...focus.terms.filter((t) => pair && !pair.rest.includes(t))];
		const rest = focus.view.choices.filter((c) => !gone.includes(c.term));
		focus.set({ choices: [...rest, { term: mine }, ...(other ? [{ term: other }] : [])] });
	}
	function open(d: Difference): void {
		learn('site', d.near.id, d.near.name);
		learn('site', d.far.id, d.far.name);
		const rest = focus.view.choices.filter((c) => !/^((near|far)\.)?site$/.test(c.term.field));
		focus.set({
			choices: [
				...rest,
				{ term: { field: 'site', op: 'is', values: [d.near.id] } },
				{ term: { field: 'far.site', op: 'is', values: [d.far.id] } }
			]
		});
	}
	const AROUND = 15 * MINUTE;
	const closer = (c: Change): void =>
		focus.zoom({ from: Date.parse(c.at) - AROUND, to: Date.parse(c.at) + AROUND });

	const pairs: Col<Difference>[] = [
		{ id: 'pair', name: 'Between', cell: between, sort: (d) => d.near.name },
		{ id: 'out', name: '↓ Out', text: (d) => passed(d.out, d.out_little) },
		{ id: 'in', name: '↑ In', text: (d) => passed(d.in, d.in_little) },
		{
			id: 'bytes',
			name: 'Traffic',
			text: (d) => words(d.bytes, 'bytes'),
			sort: (d) => d.bytes,
			right: true,
			minor: true
		}
	];
	const times: Col<Change>[] = [
		{ id: 'at', name: 'When', text: (c) => when(Date.parse(c.at)) },
		{ id: 'way', name: 'Way', text: (c) => (c.direction === 'in' ? '↑ In' : '↓ Out') },
		{ id: 'from', name: 'Before', text: (c) => names(c.from) },
		{ id: 'to', name: 'After', text: (c) => names(c.to) },
		{ id: 'zoom', name: 'Look', cell: zoom }
	];
</script>

{#snippet between(d: Difference)}
	<button class="quiet" onclick={() => open(d)}>
		{d.near.name} and {d.far.name}<span class="sr-only">: show the path</span>
	</button>
{/snippet}
{#snippet zoom(c: Change)}
	<button class="quiet" onclick={() => closer(c)}>
		Closer<span class="sr-only">, around {when(Date.parse(c.at))}</span>
	</button>
{/snippet}

<svelte:head><title>Path · flo</title></svelte:head>
<main>
	<div class="hero">
		<div>
			<h1>
				{#if pair}
					<span class="of">{near} and {far}:</span>
					{now ? headline(now) + whole : 'path'}
				{:else if list}
					{list.info.coverage.status === 'none'
						? 'Nothing is known of this period'
						: list.items.length === 0
							? `No two sites are known to use different routers each way${whole}`
							: `${plural(list.items.length, 'pair')} of sites ${list.items.length === 1 ? 'uses' : 'use'} other routers for the way back${whole}`}
				{:else}Path{/if}
			</h1>
			<p class="lead">
				{#if info}{period(Date.parse(info.from), Date.parse(info.to))}.{/if}
				{#if long}
					flo compares all routers that each way used in this period. A route that changed in
					between can hide a difference.
					<button class="quiet" onclick={() => focus.zoom(long)}>Show the last hour</button>
				{/if}
				{#if cut}A path shows every router and all sizes, so that part of the selection is left out.{/if}
			</p>
		</div>
		<div class="pickers">
			<EndPicker name="From" value={near || undefined} onchoose={(o) => choose('near', o)} />
			<EndPicker name="To" value={far || undefined} onchoose={(o) => choose('far', o)} />
		</div>
	</div>
	<Partial {info} />
	<div class="grid">
		{#if pair}
			<Panel
				title="The way each direction took"
				note="What each router saw. Never add them up"
				ask={path}
				pin={{ source: 'getPath', ask: () => ({ ...body }) }}
				table={ofPath}
				height={320}
				empty={(p) => p.out.hops.length + p.in.hops.length === 0}
			>
				{#snippet children(p)}
					<Way way={p.out} from={near} to={far} />
					<Way way={p.in} from={far} to={near} back />
					<p class="more">
						<a href={focus.href('/explore/conversations')}>Conversations between the two</a>
					</p>
				{/snippet}
			</Panel>
			<Panel
				title="When a route changed"
				note={now ? count(now.changes.length) : undefined}
				ask={path}
				table={ofChanges}
				empty={(p) => p.info.coverage.status === 'none'}
			>
				{#snippet children(p)}
					<DataTable
						caption="Changes of the route"
						cols={times}
						rows={p.changes}
						key={(c) => `${c.at} ${c.direction}`}
						height={360}
						nothing="No change was seen in this period.{p.settles_seconds > 0
							? ` A new route counts once it has lasted ${length(p.settles_seconds)}.`
							: ''}"
					/>
				{/snippet}
			</Panel>
		{:else}
			<Panel
				title="Where the two directions differ"
				note="Choose one to see its path"
				ask={differences}
				pin={{ source: 'listPathDifferences', ask: () => ({ ...wide }) }}
				table={(d) => ofDifferences(d.items)}
				height={320}
				empty={(d) => d.info.coverage.status === 'none'}
			>
				{#snippet children(d)}
					<DataTable
						caption="Pairs of sites whose two directions use different routers"
						cols={pairs}
						rows={d.items}
						key={(x) => `${x.near.id} ${x.far.id}`}
						height={560}
						nothing={`None${whole || ' in this period'}.${long ? ' A shorter one can show more.' : ''} Choose two ends above to see any path.`}
					/>
				{/snippet}
			</Panel>
		{/if}
	</div>
</main>

<style>
	.pickers {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.more {
		margin: 16px 0 0;
		font-size: 13px;
	}
	@media (max-width: 760px) {
		.hero {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
