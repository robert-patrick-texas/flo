<script lang="ts">
	/** The rule before and after: what came has a plus, and what went has a minus. */
	import type { Difference } from './facts.ts';
	let { differs, most = 8 }: { differs: readonly Difference[]; most?: number } = $props();
	const signs = [
		['added', '+', 'added'],
		['removed', '−', 'removed']
	] as const;
</script>

{#if differs.length > 0}
	<ul>
		{#each differs as d (d.name)}
			<li>
				<b>{d.name}</b>
				{#if d.after !== undefined}<span>{d.before} → {d.after}</span>{/if}
				{#each signs as [key, sign, word] (key)}
					{#each (d[key] ?? []).slice(0, most) as text, i (i)}
						<span class={key}>
							<i aria-hidden="true">{sign}</i><span class="sr-only">{word}:&nbsp;</span>{text}
						</span>
					{/each}
					{#if (d[key]?.length ?? 0) > most}
						<span>{(d[key]?.length ?? 0) - most} more {word}</span>
					{/if}
				{/each}
			</li>
		{/each}
	</ul>
{/if}

<style>
	ul,
	li {
		display: grid;
		gap: 2px;
		margin: 0;
		padding: 0;
		list-style: none;
		font-size: 13px;
		overflow-wrap: anywhere;
	}
	ul {
		gap: 8px;
	}
	b {
		color: var(--ink-secondary);
		font-weight: 400;
	}
	i {
		display: inline-block;
		width: 14px;
		font-style: normal;
		font-weight: 700;
	}
	.removed {
		color: var(--ink-secondary);
		text-decoration: line-through;
		text-decoration-color: var(--ink-muted);
	}
	.removed i {
		text-decoration: none;
	}
</style>
