<script lang="ts">
	/** The sites on a map as large as its place allows, and beside it the busiest ones, where there is room. */
	import { useAnswer, type Answered, type Asked } from '../ask/ask.ts';
	import { LAND } from '../charts/albers.ts';
	import { mapSites } from '../charts/map.ts';
	import RankBars from '../charts/RankBars.svelte';
	import { ranked, restWords } from '../charts/series.ts';
	import SiteMap from '../charts/SiteMap.svelte';
	import { useTyped } from '../dashboards/open.svelte.ts';
	import { noteOf, questionOf } from '../dashboards/panels.ts';
	import { plural, whole } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { useWallSites, type WallSite } from './data.ts';
	import type { Box } from './layout.ts';

	let { box }: { box: Box } = $props();
	/** The title and the edges of a panel, and the key below the map. */
	const AROUND = 92;
	const LIST = 290;
	const ROW = 27;
	const typed = useTyped(() => box.panel.query?.search ?? '');
	const answer = useAnswer(
		() => typed.terms && questionOf(box.panel, focus.ask(), { height: box.h, typed: typed.terms })
	);
	const places = useWallSites();
	const high = $derived(box.h - AROUND);
	const width = $derived(Math.min(box.w - 32, (high * LAND.width) / LAND.height));
	const list = $derived(box.w - 32 - width >= LIST);
	/** So many rows fit beside the map. */
	const fit = $derived(Math.max(1, Math.floor(high / ROW)));

	/** Both are here, or the panel says what is wrong. */
	const ask = $derived.by(
		(): Asked<{ a: Answered; places: WallSite[]; info: Answered['info'] }> => {
			const failed = [typed.failed, answer, places].find((x) => x?.error);
			const [a, p] = [answer.data, places.data];
			return {
				data: a && p && { a, places: p.sites, info: a.info },
				error: failed?.error ?? null,
				isFetching: answer.isFetching || places.isFetching,
				isPlaceholderData: answer.isPlaceholderData,
				refetch: () => void failed?.refetch()
			};
		}
	);
	/** A site without a row sent nothing. That is only known when no row was cut and no data is missing. */
	const without = (a: Answered): 0 | null =>
		a.rest.count === 0 && a.info.coverage.status === 'complete' ? 0 : null;
	const onMap = (a: Answered, sites: readonly WallSite[]) => {
		const amounts = new Map(a.rows.map((r) => [r.key[0]?.id ?? '', whole(r, a.measure)]));
		return mapSites(sites, (id) => {
			const amount = amounts.get(String(id));
			return amount === undefined ? without(a) : amount;
		});
	};
</script>

<Panel title={box.panel.title} note={noteOf(box.panel, answer.data?.info)} {ask} height={high}>
	{#snippet children({ a, places })}
		<div class="both">
			<div class="map" style:width="{width}px">
				<SiteMap
					sites={onMap(a, places)}
					measure={a.measure}
					names={Math.round(width / 40)}
					picked={focus.picked('site')}
				/>
			</div>
			{#if list}
				<div class="list">
					<RankBars
						rows={ranked(a).slice(0, fit)}
						measure={a.measure}
						rest={a.rows.length > fit
							? `${plural(a.rows.length - fit + a.rest.count, 'site')} more`
							: restWords(a)}
						picked={focus.picked('site')}
					/>
				</div>
			{/if}
		</div>
	{/snippet}
</Panel>

<style>
	.both {
		display: flex;
		flex: 1;
		gap: 24px;
		justify-content: center;
		min-height: 0;
	}
	.list {
		flex: 1;
		min-width: 0;
	}
</style>
