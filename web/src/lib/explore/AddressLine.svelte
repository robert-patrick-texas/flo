<script lang="ts">
	/** What one address is, in a line: its name, its place and its range. The page of the address has the rest. */
	import { page } from '$app/state';
	import { explore } from './choices.ts';
	import { useAddress } from './address.ts';

	let { address }: { address: string } = $props();
	const known = useAddress(() => address);
	const words = $derived.by(() => {
		const a = known.data;
		if (!a) return '';
		const owner = a.organization?.name ?? a.label?.name ?? a.provider?.name ?? a.as_name;
		return [a.name, a.site.name, a.range.name, owner].filter((w) => w).join(', ');
	});
</script>

{#if words}{words}.{/if}
{#if !page.url.pathname.endsWith('/address')}
	<a href={explore('/address')}>What is this address?</a>
{/if}
