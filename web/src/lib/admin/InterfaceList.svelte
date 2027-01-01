<script lang="ts">
	/**
	 * Interfaces and their roles. A role decides whether traffic counts, so a change of several at once first says what it would
	 * do to the totals.
	 */
	import { api, type Schema } from '../api/client.ts';
	import { distinct } from '../explore/distinct.ts';
	import { count, percent, words } from '../format.ts';
	import { rooted } from '../root.ts';
	import { focus } from '../state/focus.svelte.ts';
	import type { Col } from '../table/DataTable.svelte';
	import Filter from './Filter.svelte';
	import Find from './Find.svelte';
	import InterfaceForm from './InterfaceForm.svelte';
	import Listing from './Listing.svelte';
	import { chosenWords, MOST, type OrderOf, usePages } from './lists.ts';
	import { Picks } from './picks.ts';
	import RoleForm from './RoleForm.svelte';
	import { ROLES } from './words.ts';

	/** Only this router. Without it, `router` in the address of the page may name one. */
	let { router }: { router?: number } = $props();
	type Row = Schema['Interface'];
	type Order = OrderOf<'/interfaces'>;
	type Role = Schema['InterfaceRole'];
	let find = $state('');
	const chosen = new Picks();
	let editing = $state.raw<Row | null>(null);
	let giving = $state.raw<{ rows: Row[]; role: Role | undefined } | null>(null);
	/** The suggestion that a person chose rows by. The form begins with it while each of them has it, and with the role of now otherwise. */
	let by = $state<Role>();
	const role = $derived(focus.option('role') as Role | null);
	const of = $derived(router ?? (Number(focus.option('router')) || undefined));
	const interfaces = usePages<Row, Order>(
		() => ['interfaces', of, role, find],
		(page, signal) =>
			api.GET('/interfaces', {
				params: {
					query: {
						...page,
						find,
						...(of ? { router: of } : {}),
						...(role ? { role } : {})
					}
				},
				signal
			}),
		'-bytes_day'
	);
	/** Each once, as Listing shows them. */
	const rows = $derived(distinct(interfaces.data?.items ?? [], (r) => String(r.id)));
	const picked = $derived(rows.filter((r) => chosen.has(r.id)));
	const start = $derived(
		picked.every((r) => r.role === 'not-set' && r.suggested_role === by) ? by : undefined
	);
	/** The rows whose suggestion differs from the role that they have. */
	const suggested = $derived(rows.filter((r) => r.suggested_role && r.role === 'not-set'));
	const pickRole = (r: Role): void => {
		const same = suggested.filter((x) => x.suggested_role === r).slice(0, MOST);
		chosen.only(same.map((x) => x.id));
		by = r;
	};
	const some = $derived(picked.length > 0 && picked.length <= MOST);
	const groups = $derived(
		[...new Set(suggested.map((r) => r.suggested_role))].flatMap((r) =>
			r ? [{ role: r, n: suggested.filter((x) => x.suggested_role === r).length }] : []
		)
	);
	const cols: Col<Row, Order>[] = $derived([
		{ id: 'pick', name: 'Choose', cell: pick },
		{ id: 'name', name: 'Interface', cell: name, sort: (r: Row) => `${r.router.name} ${r.name}` },
		{ id: 'description', name: 'Description', text: (r: Row) => r.description, minor: true },
		{ id: 'role', name: 'Role', cell: roleOf, sort: (r: Row) => ROLES[r.role].name },
		{
			id: 'bytes_day',
			name: 'Past day',
			text: (r: Row) => words(r.bytes_day, 'bytes'),
			sort: (r: Row) => r.bytes_day,
			right: true
		},
		{
			id: 'counted_day',
			name: 'Counted',
			text: (r: Row) => (r.counted_day === null ? 'not known' : percent(r.counted_day)),
			sort: (r: Row) => r.counted_day,
			right: true,
			minor: true
		},
		{ id: 'do', name: 'Do', cell: act }
	]);
	const roles = [
		{ value: '', name: 'Any' },
		...Object.entries(ROLES).map(([value, r]) => ({ value, name: r.name }))
	];
</script>

{#snippet pick(r: Row)}<input
		type="checkbox"
		aria-label="Choose {r.router.name} {r.name}"
		checked={chosen.has(r.id)}
		onchange={() => chosen.toggle(r.id)}
	/>{/snippet}
{#snippet name(r: Row)}
	{r.name}
	<small class="second">
		{#if !router}<a href={rooted(`/admin/routers/${r.router.id}`)}>{r.router.name}</a>, {r.site
				.name},{/if}
		{r.index === null ? 'gone from the router' : `index ${r.index}`}
	</small>
{/snippet}
{#snippet roleOf(r: Row)}
	{#if r.role === 'not-set'}<span class="unset">◆ Not set</span>{:else}{ROLES[r.role].name}{/if}
	{#if r.measured === 'leaving'}<small class="second">Measured where it leaves</small>{/if}
	{#if r.only?.length}<small class="second">
			Only from {r.only.map((s) => s.name).join(', ')}
		</small>{/if}
	{#if r.suggested_role && r.suggested_role !== r.role}
		<small class="second">
			Suggested: {ROLES[r.suggested_role].name}{r.suggested_why ? `. ${r.suggested_why}` : ''}
		</small>
	{/if}
{/snippet}
{#snippet act(r: Row)}<button class="quiet" onclick={() => (editing = r)}>
		Change<span class="sr-only"> {r.router.name} {r.name}</span>
	</button>{/snippet}

<Listing
	title="Interfaces"
	ask={interfaces}
	{cols}
	key={(r) => String(r.id)}
	chosen={(r) => chosen.has(r.id)}
	nothing={find
		? `No interface has "${find}" in it.`
		: role === 'not-set'
			? 'Every interface has a role.'
			: role
				? 'No interface has this role.'
				: 'No interface yet. flo learns them from the router: ask for them under Routers.'}
>
	{#snippet filters()}
		<Find label="Find an interface" bind:value={find} />
		<Filter label="Role" name="role" options={roles} />
		{#if !router && of}<button class="quiet" onclick={() => focus.setOption('router', null)}>
				Show those of all routers
			</button>{/if}
	{/snippet}
	{#snippet above()}
		<div class="bar">
			<button
				class="control"
				aria-disabled={!some}
				onclick={() => some && (giving = { rows: picked, role: start })}
			>
				Give a role
			</button>
			<span role="status">
				{chosenWords(picked.length, 'interface')}
			</span>
			{#if groups.length > 0}<span class="suggest">
					Choose by suggestion:
					{#each groups as g (g.role)}<button class="quiet" onclick={() => pickRole(g.role)}>
							{ROLES[g.role].name}, {g.n > MOST ? `the first ${count(MOST)} of ${count(g.n)}` : g.n}
						</button>{/each}
				</span>{/if}
		</div>
	{/snippet}
</Listing>
{#if editing}<InterfaceForm interface={editing} onclose={() => (editing = null)} />{/if}
{#if giving}<RoleForm
		rows={giving.rows}
		role={giving.role}
		onclose={() => (giving = null)}
		onsaved={() => (chosen.clear(), (by = undefined))}
	/>{/if}

<style>
	.unset {
		color: var(--ink-attention);
	}
	.bar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px 12px;
		margin-bottom: 8px;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.suggest {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
	}
</style>
