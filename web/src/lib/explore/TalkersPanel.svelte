<script lang="ts">
	/** One of the eight lists of Top talkers. All of them come with one answer (contract/openapi/query.yaml). */
	import type { Schema } from '../api/client.ts';
	import type { Asked } from '../ask/ask.ts';
	import { shorter } from '../charts/graph/draw.ts';
	import RankBars from '../charts/RankBars.svelte';
	import { slotOf, type Ranked } from '../charts/series.ts';
	import { pageAt, toHost } from '../entity/open.ts';
	import { percent, type Measure } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { nothing } from '../frame/states.ts';
	import { focus } from '../state/focus.svelte.ts';
	import type { Numbers } from '../table/numbers.ts';
	import ChartPanel from './ChartPanel.svelte';
	import type { FieldOf } from './fields.ts';
	import { pickOf } from './pick.ts';

	type Talkers = Schema['TopTalkers'];
	type Row = Schema['TalkerRow'];
	interface Props {
		title: string;
		note: string;
		list: Exclude<keyof Talkers, 'info' | 'before' | 'both_ends'>;
		measure: Measure;
		ask: Asked<Talkers>;
		/** What a row is. */
		by: FieldOf;
		/** Whether the list shows all rows that came, and not only the first ten. */
		all: boolean;
		ontoggle: () => void;
	}
	let { title, note, list, measure, ask, by, all, ontoggle }: Props = $props();
	const FIRST = 10;
	const HEIGHT = 270;
	const isHost = $derived(by.id === 'near.host');
	const shown = (t: Talkers): Row[] => t[list].rows.slice(0, all ? undefined : FIRST);
	/** What grew is ranked by how much more it is now, so that is its figure. */
	const figure = (r: Row): number => (list === 'grew' ? r.value - (r.before ?? 0) : r.value);
	const detail = ({ key, before, server }: Row): string =>
		[server?.name, key.detail, list === 'grew' && before === 0 ? 'new' : '']
			.filter(Boolean)
			.join(', ');
	const bars = (t: Talkers): Ranked[] =>
		shown(t).map((r) => ({
			id: r.key.id,
			name: isHost ? shorter(r.key.name) : r.key.name,
			detail: detail(r),
			...(by.id === 'app' ? { slot: slotOf(r.key) } : {}),
			in: figure(r),
			out: undefined
		}));
	const table = (t: Talkers): Numbers => {
		const servers = isHost && t[list].rows.some((r) => r.server);
		return {
			columns: [
				{ name: by.name },
				{ name: 'Detail' },
				...(servers ? [{ name: 'Server' }] : []),
				{ name: title, measure },
				...(list === 'grew' ? [{ name: 'Before', measure }] : [])
			],
			rows: shown(t).map((r) => ({
				href: isHost ? undefined : pageAt(by.id, r.key.id),
				cells: [
					r.key.name,
					r.key.detail ?? '',
					...(servers ? [r.server?.name ?? ''] : []),
					r.value,
					...(list === 'grew' ? [r.before ?? null] : [])
				]
			}))
		};
	};
	/** An empty list can be all there is to say: a server that only answers contacts nobody. */
	const NONE: Partial<Record<Props['list'], string>> = {
		clients: 'Nobody is known to have begun a connection here.',
		destinations: 'No host here is known to have begun a connection.',
		grew: 'Nothing grew.'
	};
	const none = (t: Talkers): string =>
		(t.volume.rows.length > 0 && NONE[list]) || nothing(focus.terms, t.info);
	/** What a person must know of the numbers, a sentence each. */
	const words = ({ note: lacks, about, unstarted }: Schema['TalkerList']): string =>
		[
			lacks,
			about ? 'These numbers are estimates: there are too many records to count one by one.' : '',
			unstarted ? `Nobody knows who began ${percent(unstarted)} of the traffic.` : ''
		]
			.filter(Boolean)
			.join(' ');
</script>

<ChartPanel {title} {note} height={HEIGHT} {ask} {table}>
	{#snippet tools()}
		{#if (ask.data?.[list].rows.length ?? 0) > FIRST}
			<button class="control small" aria-label="All: {title}" aria-pressed={all} onclick={ontoggle}>
				All
			</button>
		{/if}
	{/snippet}
	{#snippet children(t)}
		{const said = $derived(words(t[list]))}
		{#if t[list].rows.length === 0}<Said nothing={t[list].note ?? none(t)} height={HEIGHT} />{:else}
			<RankBars
				rows={bars(t)}
				{measure}
				single
				picked={focus.picked(by.id)}
				onpick={pickOf(by.id)}
				href={(id) => (isHost ? undefined : pageAt(by.id, id))}
				onopen={isHost ? toHost : undefined}
			/>
			{#if said}<p>{said}</p>{/if}
		{/if}
	{/snippet}
</ChartPanel>

<style>
	.small {
		height: max(28px, var(--touch));
		font-size: 13px;
	}
	.small[aria-pressed='true'] {
		background: var(--fill-selected);
		font-weight: 600;
	}
	p {
		margin: 8px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
</style>
