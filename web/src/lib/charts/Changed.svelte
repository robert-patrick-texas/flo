<script lang="ts">
	/** What changed: less to the left, more to the right, the largest change first. */
	import { percent, signed, whole, words, type Measure } from '../format.ts';
	import Open from './Open.svelte';
	import { fill, type Ranked } from './series.ts';

	interface Props {
		/** With `before`: from a question with compare. */
		rows: readonly Ranked[];
		measure?: Measure;
		picked?: readonly string[];
		/** What is not complete in either period. A change is sure only when nothing is missing. */
		unsure?: string;
		most?: number;
		size?: number;
		onpick?: (id: string, name: string, add: boolean) => void;
		href?: (id: string) => string | undefined;
	}
	let {
		rows,
		measure = 'bits_per_second',
		picked = [],
		unsure,
		most = 7,
		size = 1,
		onpick,
		href
	}: Props = $props();

	/** null: one of the two is not known, so nobody can say how much it changed. */
	function change(r: Ranked): number | null {
		const [now, was] = [whole(r), r.before ? whole(r.before) : null];
		return now === null || was === null ? null : now - was;
	}
	const list = $derived(
		rows
			.map((r) => ({ r, d: change(r) }))
			.sort((a, b) => Math.abs(b.d ?? 0) - Math.abs(a.d ?? 0))
			.slice(0, most)
	);
	const top = $derived(Math.max(1e-9, ...list.map((x) => Math.abs(x.d ?? 0))));
	function share(r: Ranked, d: number): string {
		const was = (r.before && whole(r.before)) ?? 0;
		if (d === 0) return 'no change';
		return was === 0 ? 'new' : `${d < 0 ? '↓' : '↑'} ${percent(Math.abs(d) / was)}`;
	}
</script>

{#if unsure}<p class="unsure"><b aria-hidden="true">▲</b> Not sure: {unsure}</p>{/if}
<ol style:--s={size}>
	{#each list as { r, d } (r.id)}
		{const color = $derived(r.slot === undefined ? 'var(--flow-in)' : fill(r.slot))}
		<li>
			<svelte:element
				this={onpick ? 'button' : 'div'}
				role={onpick ? undefined : 'group'}
				class={['row', { off: picked.length > 0 && !picked.includes(r.id) }]}
				title="{words(whole(r.before ?? { in: null, out: null }), measure)} before, {words(
					whole(r),
					measure
				)} now"
				aria-pressed={onpick ? picked.includes(r.id) : undefined}
				onclick={(e: MouseEvent) => onpick?.(r.id, r.name, e.shiftKey || e.ctrlKey || e.metaKey)}
			>
				<span class="name">
					{#if r.slot !== undefined}<i style:background={color}
						></i>{/if}{r.name}{#if r.detail}&nbsp;<small>{r.detail}</small>{/if}
				</span>
				{#if d === null}
					<span class="figure"><small>not known</small></span>
				{:else}
					{const [n, u] = $derived(signed(d, measure).split(' '))}
					<span class="figure">{n}<small>&nbsp;{u}</small></span>
					<span class="track">
						<em
							class={{ less: d < 0 }}
							style:background={color}
							style:width="{(Math.abs(d) / top) * 50}%"
						></em>
					</span>
					<span class="share">{share(r, d)}</span>
				{/if}
			</svelte:element>
			<Open href={href?.(r.id)} name={r.name} />
		</li>
	{/each}
</ol>

<style>
	ol {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	li {
		position: relative;
	}
	li + li {
		border-top: 1px solid var(--border);
	}
	.unsure {
		margin: 0 0 8px;
		color: var(--ink-warning);
		font-size: 12.5px;
		line-height: 18px;
	}
	.row {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: 0 12px;
		width: calc(100% + 12px);
		margin: 0 -6px;
		padding: calc(7px * var(--s)) 6px calc(6px * var(--s));
		border: 0;
		border-radius: 4px;
		background: none;
		text-align: left;
		color: var(--ink);
		font-size: calc(13px * var(--s));
	}
	button:hover {
		background: var(--surface-alt);
	}
	button[aria-pressed='true'] {
		background: var(--fill-selected);
	}
	.off,
	.off .share {
		color: var(--ink-muted);
	}
	.off :is(.track, .name i) {
		opacity: 0.4;
	}
	.name i {
		display: inline-block;
		width: 0.7em;
		height: 0.7em;
		border-radius: 2px;
		margin-right: 7px;
	}
	.figure,
	.share {
		text-align: right;
		font-variant-numeric: tabular-nums;
	}
	.figure {
		font-weight: 600;
	}
	small {
		font-weight: 400;
		color: var(--ink-muted);
		font-size: 0.92em;
	}
	.share {
		color: var(--ink-secondary);
		font-size: 0.92em;
		min-width: calc(48px * var(--s));
	}
	.track {
		position: relative;
		height: calc(8px * var(--s));
		align-self: center;
		background: linear-gradient(var(--edge-control), var(--edge-control)) 50% / 1px 100% no-repeat;
	}
	em {
		position: absolute;
		left: 50%;
		top: 0;
		bottom: 0;
		border-radius: 0 2px 2px 0;
		transition: width 220ms var(--ease);
	}
	em.less {
		left: auto;
		right: 50%;
		border-radius: 2px 0 0 2px;
	}
</style>
