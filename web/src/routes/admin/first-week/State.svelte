<script lang="ts">
	/** Good, Fix or Not known: a word and a mark, and never a color alone. Below it a few words where they help. */
	import type { Schema } from '#lib/api/client.ts';
	import { says, STATES } from './words.ts';
	let { check }: { check: Schema['RouterCheck'] } = $props();
	const s = $derived(STATES[check.state]);
	const text = $derived(says(check));
</script>

<span class={check.state}>
	{#if s.mark}<span aria-hidden="true">{s.mark}</span>{/if}
	{s.name}
</span>
{#if text}<small class="second">{text}</small>{/if}

<style>
	span {
		white-space: nowrap;
	}
	.good {
		color: var(--ink-good);
	}
	.fix {
		color: var(--ink-attention);
		font-weight: 600;
	}
	.unknown {
		color: var(--ink-secondary);
	}
</style>
