<script module lang="ts">
	import type { Tone } from './words.ts';
	export interface Tile {
		name: string;
		value: string;
		note?: string | undefined;
		tone?: Tone | undefined;
		href?: string | undefined;
	}
</script>

<script lang="ts">
	/** Figures side by side. One that needs a look has a sign, and not only a color. */
	let { tiles }: { tiles: readonly Tile[] } = $props();
	/** One row where they fit, else two that are as long as each other. */
	const across = $derived(
		tiles.length > 8 ? Math.ceil(tiles.length / 2) : Math.max(1, tiles.length)
	);
</script>

<dl style:--across={across}>
	{#each tiles as t (t.name)}
		<div class={['t-panel', t.tone]}>
			<dt>{t.name}</dt>
			<dd>
				<b>
					{#if t.tone === 'error' || t.tone === 'attention'}<span aria-hidden="true">
							{t.tone === 'error' ? '▲' : '◆'}
						</span>{/if}
					{#if t.href}<a href={t.href}>{t.value}</a>{:else}{t.value}{/if}
				</b>
				{#if t.note}<small>{t.note}</small>{/if}
			</dd>
		</div>
	{/each}
</dl>

<style>
	dl {
		display: grid;
		grid-template-columns: repeat(
			auto-fill,
			minmax(max(148px, (100% - (var(--across) - 1) * 12px) / var(--across)), 1fr)
		);
		gap: 12px;
		margin: 0;
	}
	div {
		min-width: 0;
		padding: 10px 14px 11px;
		border-radius: min(var(--radius-small), 8px);
	}
	dt {
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	dd {
		margin: 2px 0 0;
	}
	b {
		display: block;
		font-size: 21px;
		font-weight: 650;
		line-height: 28px;
		letter-spacing: -0.01em;
		font-variant-numeric: tabular-nums;
	}
	b span {
		font-size: 13px;
		vertical-align: 2px;
	}
	.error b span {
		color: var(--ink-error);
	}
	.attention b span {
		color: var(--ink-attention);
	}
	a {
		color: inherit;
		text-decoration-color: var(--ink-muted);
		text-underline-offset: 3px;
	}
	small {
		display: block;
		color: var(--ink-muted);
		font-size: 12px;
		line-height: 17px;
	}
	@media (max-width: 760px) {
		dl {
			grid-template-columns: repeat(2, minmax(0, 1fr));
			gap: 8px;
		}
		b {
			font-size: 18px;
		}
	}
</style>
