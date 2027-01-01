<script lang="ts">
	/** All interfaces, the busiest first. */
	import InterfaceAsked from '#lib/admin/InterfaceAsked.svelte';
	import InterfaceList from '#lib/admin/InterfaceList.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { rooted } from '#lib/root.ts';
</script>

<Title
	title="Interfaces"
	lead="Traffic counts once, by the role of the interface where it enters. An interface without a role is in no total."
>
	<a class="control" href={rooted('/admin/imports?kind=interfaces')}>Import a file</a>
</Title>
<InterfaceAsked />
<InterfaceList />
