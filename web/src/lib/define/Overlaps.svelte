<script lang="ts">
	/** How the ranges of a label stand to those of the others, while they are typed. */
	import type { Schema } from '../api/client.ts';
	import { neighbors, net } from './ranges.ts';
	interface Props {
		ranges: readonly string[];
		/** undefined: the list is not here. */
		labels: readonly Schema['Label'][] | undefined;
		own?: number | undefined;
	}
	let { ranges, labels, own }: Props = $props();
	const MOST = 3;
	const others = $derived(
		(labels ?? [])
			.filter((l) => l.id !== own)
			.flatMap((l) =>
				l.ranges.flatMap((range) => {
					const at = net(range);
					return at ? [{ net: at, range, of: l.name }] : [];
				})
			)
	);
	const near = $derived(neighbors(ranges, others));
	const list = (names: readonly string[]): string =>
		names.slice(0, MOST).join(', ') +
		(names.length > MOST ? ` and ${names.length - MOST} more` : '');
</script>

{#if !labels && ranges.length > 0}
	<p>flo has not read the other labels, so this does not show which ranges overlap.</p>
{/if}
{#if near.taken.length > 0}
	<p class="bad">
		<span aria-hidden="true">▲</span>
		{list(near.taken.map((t) => `${t.range} belongs to ${t.of}`))}. Take it out there first.
	</p>
{/if}
{#if near.inside.length > 0}
	<p>Smaller ranges of {list(near.inside)} lie in these. They keep their own label.</p>
{/if}
{#if near.around.length > 0}
	<p>Larger ranges of {list(near.around)} lie around some of these. The smaller ones win.</p>
{/if}

<style>
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
	.bad {
		color: var(--ink-error);
	}
</style>
