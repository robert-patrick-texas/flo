<script lang="ts">
	/** An admin confirms what mends a finding, and says whether stored flows count again too. flo changes nothing by itself. */
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { Again } from '#lib/admin/again.svelte.ts';
	import CountAgain from '#lib/admin/CountAgain.svelte';
	import Editor from '#lib/admin/Editor.svelte';
	import SitesPick from '#lib/admin/SitesPick.svelte';

	interface Props {
		finding: Schema['CountedOnceFinding'];
		mend: Schema['CountedOnceMend'];
		onclose: () => void;
	}
	let { finding, mend, onclose }: Props = $props();
	const only = $derived(mend.field === 'only_sites');
	const id = $derived(Number(only ? finding.interface.id : mend.site?.id));
	const name = $derived(
		only ? `${finding.router.name} ${finding.interface.name}` : (mend.site?.name ?? '')
	);
	const again = new Again();
	/** A site is saved whole, so its other fields come from here. */
	const site = useGet(
		() => ['sites', 'one', id],
		(signal) => api.GET('/sites/{id}', { params: { path: { id } }, signal }),
		() => !only
	);
	/** Whether the change only adds to the list. The look can be an hour old, and what somebody added since then stays. */
	const adds = $derived(finding.kind === 'nowhere');
	const port = useGet(
		() => ['interfaces', 'one', id],
		(signal) => api.GET('/interfaces/{id}', { params: { path: { id } }, signal }),
		() => only && adds
	);
	const now = $derived((only ? port.data?.only_sites : site.data?.behind_ids) ?? []);
	let chosen = $state.raw<number[]>();
	const sites = $derived(
		chosen ?? [...new Set([...(adds ? now : []), ...mend.sites.map((s) => Number(s.id))])]
	);
	const since = $derived(again.since === undefined ? {} : { rebuild_from: again.since });
	function send(
		dry_run: boolean
	): Promise<{ data?: unknown; error?: unknown; response: Response }> {
		if (only)
			return api.POST('/interfaces/roles', {
				params: { query: { dry_run } },
				body: { interfaces: [id], only_sites: sites, ...since }
			});
		const s = site.data;
		if (!s) throw new Error('The form waits for the site.');
		return api.PUT('/sites/{id}', {
			params: { path: { id }, query: { revision: s.revision, dry_run, ...since } },
			body: {
				code: s.code,
				name: s.name,
				kind: s.kind,
				region_id: s.region_id ?? null,
				behind_ids: sites,
				latitude: s.latitude ?? null,
				longitude: s.longitude ?? null,
				enabled: s.enabled
			}
		});
	}
</script>

<Editor
	title="Mend {name}"
	said="{name} is saved. The next look says whether each conversation counts once."
	{onclose}
	stop={again.wrong !== undefined || sites.length === 0 || (only ? adds && !port.data : !site.data)}
	{send}
>
	{#snippet children(wrong)}
		<p>{finding.text} {finding.next}</p>
		<SitesPick
			label={only ? 'Traffic enters here only from' : 'At the firewall of'}
			bind:ids={() => sites, (v) => (chosen = v)}
			now={mend.sites}
			field={mend.field}
			none="Choose a site"
			help={only
				? 'Another source does not count here. It must count where it entered, or it is in no total.'
				: 'What the site sends counts as it arrives from one of these firewalls.'}
			error={wrong.of(mend.field)}
		/>
		<CountAgain {again} error={wrong.of('rebuild_from')} />
	{/snippet}
</Editor>

<style>
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
</style>
