<script lang="ts">
	import { ICONS, type IconName } from './icons.ts';
	let { name, size = 18 }: { name: IconName; size?: number } = $props();
</script>

<svg
	class={{ more: name === 'more' }}
	width={size}
	height={size}
	viewBox="0 0 24 24"
	aria-hidden="true"
>
	<path d={ICONS[name]} />
</svg>

<style>
	svg {
		fill: none;
		stroke: currentColor;
		stroke-width: 1.7;
		stroke-linecap: round;
		stroke-linejoin: round;
		flex: none;
		display: block;
	}
	.more {
		stroke-width: 2.6;
	}
</style>
