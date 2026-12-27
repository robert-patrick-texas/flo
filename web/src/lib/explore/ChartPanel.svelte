<script lang="ts" generics="T">
	/**
	 * A panel of Explore. Its answer can know less than the page does. Then the panel says it, and it says "no traffic" only when
	 * nothing is missing.
	 */
	import type { ComponentProps } from 'svelte';
	import type { Schema } from '../api/client.ts';
	import { useAnswer } from '../ask/ask.ts';
	import Panel from '../frame/Panel.svelte';
	import Said from '../frame/Said.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { hasSize } from '../state/terms.ts';
	import { byApp } from './choices.ts';
	import { reachOf } from './reach.ts';

	type Props = ComponentProps<typeof Panel<T>> & {
		/** Of the answer, where the data of the panel is something else. */
		info?: Schema['Info'] | undefined;
	};
	let {
		ask,
		info: own,
		note,
		empty,
		height,
		step = $bindable(0),
		children: picture,
		...rest
	}: Props = $props();
	const SHOWN = 2;
	const info = $derived(own ?? (ask.data as { info?: Schema['Info'] } | undefined)?.info);
	/** The headline asks the same. A question with a size has no headline. */
	const sized = $derived(hasSize(focus.terms));
	const headline = useAnswer(() => (sized ? null : byApp()));
	const known = $derived(
		sized || headline.error || (headline.data !== undefined && !headline.isPlaceholderData)
	);
	const reach = $derived(
		known && !ask.isPlaceholderData
			? reachOf(info, sized || headline.error ? undefined : headline.data?.info)
			: { since: '', lines: [] }
	);
	const whole = $derived(!info || info.coverage.status === 'complete');
	const words = $derived([reach.since, note].filter(Boolean).join('. '));
</script>

<Panel
	{...rest}
	{ask}
	note={words || undefined}
	{...height ? { height } : {}}
	bind:step
	empty={(data) => whole && (empty?.(data) ?? false)}
>
	{#snippet children(data)}
		{#if reach.since || reach.lines.length > 0}
			<div class={['less', { whole: whole && !reach.since }]}>
				<p>
					{#if reach.since}<b>{reach.since}.</b>{/if}
					{reach.lines.slice(0, SHOWN).join(' ')}
				</p>
				{#if reach.lines.length > SHOWN}
					<details>
						<summary>{reach.lines.length - SHOWN} more</summary>
						<ul>
							{#each reach.lines.slice(SHOWN) as line, i (i)}<li>{line}</li>{/each}
						</ul>
					</details>
				{/if}
			</div>
		{/if}
		{#if empty?.(data)}
			<Said
				nothing={info?.coverage.status === 'none'
					? 'Nothing is known of this period.'
					: 'No traffic in the part of the period that is known.'}
				{height}
			/>
		{:else}{@render picture(data)}{/if}
	{/snippet}
</Panel>

<style>
	.less {
		margin-bottom: 8px;
		color: var(--ink-attention);
		font-size: 12.5px;
		line-height: 18px;
	}
	.whole {
		color: var(--ink-secondary);
	}
	p,
	ul {
		margin: 0;
	}
	ul {
		padding-left: 18px;
	}
	summary {
		min-height: max(20px, var(--touch));
		cursor: pointer;
	}
</style>
