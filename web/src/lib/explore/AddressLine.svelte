<script lang="ts">
	/** What one address is, in a line: its name, its place and its range. The page of the address has the rest. */
	import { page } from '$app/state';
	import { focus } from '../state/focus.svelte.ts';
	import { explore } from './choices.ts';
	import { useAddress } from './address.ts';

	interface Props {
		address: string;
		/** An In stands before this line, and it is that of the address, not of your network. */
		owns: boolean;
	}
	let { address, owns }: Props = $props();
	/** A site that is not known says nothing (contract/query.md). */
	const UNKNOWN = '2';
	const known = useAddress(() => address);
	const words = $derived.by(() => {
		const a = known.data;
		if (!a) return '';
		const owner = a.organization?.name ?? a.label?.name ?? a.provider?.name ?? a.as_name;
		return [a.name, a.site.id === UNKNOWN ? '' : a.site.name, a.range.name, owner]
			.filter((w) => w)
			.join(', ');
	});
	/** A host can have several addresses, such as IPv4 and IPv6. The selection has one of them, and the traffic of the others is not here. */
	const also = $derived(known.data?.also ?? []);
	const all = $derived({
		...focus.ask(),
		selection: focus.terms.map((t) =>
			t.values.length === 1 && t.values[0] === address ? { ...t, values: [address, ...also] } : t
		)
	});
</script>

{#if owns && known.data?.scope === 'internet'}In is what this address received from you.{/if}
{#if words}{words}.{/if}
{#if also.length > 0}
	The same name has {also.length === 1 ? also[0] : `${also.length} more addresses`} too. This page shows
	{address} alone.
	<a href={focus.hrefOf('/explore', all)}>
		Show {also.length === 1 ? 'both' : `all ${also.length + 1}`} in Explore
	</a>.
{/if}
{#if !page.url.pathname.endsWith('/address')}
	<a href={explore('/address')}>What is this address?</a>
{/if}
