<script lang="ts">
	/** Who talks to what. Its left side opens the next level down when a region or a site is chosen. */
	import { api } from '../api/client.ts';
	import { chart, useAnswer, useGet } from '../ask/ask.ts';
	import Sankey from '../charts/Sankey.svelte';
	import { flowsOf } from '../charts/sankey.ts';
	import { grid, idOf } from '../charts/series.ts';
	import { WITH_SERVERS } from '../entity/byserver.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { ofGrid } from '../table/numbers.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { measure } from './choices.ts';
	import type { FieldOf } from './fields.ts';
	import { byNetwork, cut, endOf, NETWORK, pickedEnds, SITE } from './networks.ts';
	import { together, useNetworks } from './pages.svelte.ts';
	import { narrow, termField } from './pick.ts';
	import { phone } from './screen.ts';
	import { levelOf } from './level.ts';

	interface Props {
		span?: number;
		height?: number;
		full?: string;
		/** Chosen columns. Without them the left one follows the selection. */
		left?: FieldOf | null;
		middle?: FieldOf;
		/** "network" is each site, and each provider in the place of "Outside". */
		right?: FieldOf;
		start?: number;
	}
	let {
		span = 8,
		height = 492,
		full,
		left,
		middle = { id: 'app', name: 'Application' },
		right: far = NETWORK,
		start = 8
	}: Props = $props();
	const LIMIT = 30;
	/** `start` is only the number of rows to begin with. */
	// svelte-ignore state_referenced_locally
	let most = $state(start);
	const regions = useGet(
		() => ['regions', 'count'],
		(signal) => api.GET('/regions', { params: { query: { limit: 1 } }, signal }),
		() => left === undefined
	);
	const near = $derived(left === undefined ? levelOf(focus.terms, regions.data?.total ?? 2) : left);
	const mid = $derived(middle.id);
	const splits = $derived(far.id === NETWORK.id);
	const question = $derived.by(() => {
		const part = { kind: 'cross', limit: LIMIT, measure: measure() } as const;
		return splits
			? byNetwork({ ...part, group_by: [mid, SITE] })
			: chart({ ...part, group_by: [mid, far.id] }, far.id);
	});
	const two = useNetworks(
		() => question,
		() => splits
	);
	/**
	 * Both halves are about the same traffic, or their streams would have other sizes. So the left one leaves out what the right
	 * one does: the choice of an other end.
	 */
	const nearQuestion = $derived(
		near && !phone.current
			? {
					...chart({ kind: 'cross', group_by: [near.id, mid], limit: LIMIT, measure: measure() }),
					...(question.selection ? { selection: question.selection } : {})
				}
			: null
	);
	const one = useAnswer(() => nearQuestion);
	const halves = together(two, one);
	/** The near end of the picture, which can be one level above that of the next one. */
	const drawn = $derived(WITH_SERVERS.find((f) => f.id === one.data?.asked.group_by?.[0]));
	const right = $derived(two.data ? grid(cut(cut(two.data, 1, most), 0, most)) : null);
	const flows = $derived.by(() => {
		if (!right) return null;
		if (!nearQuestion || !one.data) return flowsOf([right], 0);
		// The middle of both tables has the same values, or a stream would end in the air.
		const kept = new Set(right.rows.map(idOf));
		const rows = cut(one.data, 0, most).rows.map((r) => {
			const key = r.key[1];
			return key && !kept.has(idOf(key))
				? { ...r, key: [r.key[0] ?? key, { id: '', name: 'All others', rest: true }] }
				: r;
		});
		return flowsOf([grid({ ...one.data, rows }), right], 1);
	});
	const first = $derived(flows && flows.cols.length > 2 ? 1 : 0);
	const heads = $derived([
		...(first ? [drawn?.name ?? ''] : []),
		middle.name,
		far.name.replace(/: .*/, '')
	]);
	const picked = $derived([
		...(first && drawn ? focus.picked(drawn.id).map((id) => `0:${id}`) : []),
		...focus.picked(mid).map((id) => `${first}:${id}`),
		...(splits ? pickedEnds() : focus.picked(far.id)).map((id) => `${first + 1}:${id}`)
	]);
	function pick(ids: string[]): void {
		narrow(
			ids.map((full) => {
				const col = Number(full.slice(0, 1));
				const id = full.slice(2);
				const name = flows?.cols[col]?.find((i) => i.key === id)?.name ?? '';
				if (col > first) return splits ? { ...endOf(id), name } : { field: far.id, id, name };
				return { field: col === first ? mid : termField(drawn?.id ?? ''), id, name };
			})
		);
	}
</script>

<ChartPanel
	title="Who talks to what"
	{span}
	height={phone.current ? 440 : height}
	ask={nearQuestion ? halves : two}
	{question}
	steps={[4, 6, 8, 12, 20, 30]}
	bind:step={most}
	empty={(a) => a.rows.length === 0}
	table={(a) => ofGrid(grid(cut(a, 1, most)), middle.name, a.measure)}
	{...full ? { full } : {}}
>
	{#snippet children(a)}
		{#if flows}
			<Sankey
				{flows}
				label="Who talks to what"
				{heads}
				height={phone.current ? 440 : height}
				measure={a.measure}
				{picked}
				onpick={pick}
			/>
		{/if}
	{/snippet}
</ChartPanel>
