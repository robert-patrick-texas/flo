<script lang="ts">
	/** A state in one or two words. A sign goes with the color. */
	import type { Tone } from './words.ts';
	let { tone, text }: { tone: Tone; text: string } = $props();
	const SIGN: Record<Tone, string> = { good: '●', attention: '◆', error: '▲', neutral: '○' };
</script>

<span class="t-badge t-{tone}"><span aria-hidden="true">{SIGN[tone]}</span> {text}</span>

<style>
	.t-badge {
		display: inline-block;
		padding: 1px 8px;
		white-space: nowrap;
	}
</style>
