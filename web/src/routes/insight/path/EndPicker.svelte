<script lang="ts">
	/** One end of the path: a site, a data center, or all that is outside. A host comes from the search box. */
	import FindList from '#lib/frame/FindList.svelte';
	import { sites, type Option, type PickerOf } from '#lib/frame/pickers.ts';
	import Pop from '#lib/frame/Pop.svelte';

	interface Props {
		/** "From" */
		name: string;
		/** The end that is chosen now. */
		value: string | undefined;
		onchoose: (o: Option) => void;
	}
	let { name, value, onchoose }: Props = $props();
	const OUTSIDE: Option = { id: '1', name: 'Outside', detail: 'the Internet' };
	let text = $state('');
	const load: PickerOf['load'] = async (find, signal) => {
		const { options, total } = await sites(find, signal);
		return OUTSIDE.name.toLowerCase().startsWith(find.toLowerCase())
			? { options: [OUTSIDE, ...options], total: total + 1 }
			: { options, total };
	};
</script>

<Pop text="{name}: {value ?? 'choose'}">
	{#snippet children(close)}
		<FindList
			label={name}
			find="{name}: find a site"
			placeholder="Find a site"
			key="end"
			{load}
			onchoose={(o) => {
				close();
				text = '';
				onchoose(o);
			}}
			bind:text
		/>
	{/snippet}
</Pop>
