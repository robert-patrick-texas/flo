<script module lang="ts">
	export interface Fact {
		text: string;
		href?: string | undefined;
	}
</script>

<script lang="ts">
	/** Above the headline: what kind of thing this page is about, its facts, and where to go on from here. */
	let {
		kind,
		facts,
		links = []
	}: { kind: string; facts: readonly Fact[]; links?: Fact[] } = $props();
</script>

<div class="thing">
	<p>
		<b>{kind}</b>
		{#each facts.filter((f) => f.text) as f, i (i)}
			<span>
				{#if f.href}<a href={f.href}>{f.text}</a>{:else}{f.text}{/if}
			</span>
		{/each}
	</p>
	<nav aria-label="More about it">
		{#each links as l (l.text)}<a class="control" href={l.href}>{l.text}</a>{/each}
	</nav>
</div>

<style>
	.thing {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px 20px;
		min-height: 32px;
		margin-bottom: 8px;
	}
	p {
		display: flex;
		flex: 1 1 320px;
		flex-wrap: wrap;
		gap: 2px 14px;
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13.5px;
	}
	b {
		color: var(--ink);
		font-weight: 600;
	}
	span + span {
		padding-left: 14px;
		border-left: 1px solid var(--border);
	}
	nav {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	nav a {
		text-decoration: none;
	}
</style>
