<script lang="ts">
	import { DateInput } from '$lib/components/ui/date-input';
	import { onMount } from 'svelte';
	import { financeApi } from '$lib/api/resources';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency, formatDate } from '$lib/utils';
	import type { Account, Expense } from '$lib/types';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { Select } from '$lib/components/ui/select';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import { DataGrid, type DataGridColumn } from '$lib/components/ui/data-grid';
	import * as Dialog from '$lib/components/ui/dialog';
	import { toast } from 'svelte-sonner';
	import { Plus, Receipt, Ban, Loader2 } from 'lucide-svelte';

	type Props = {
		onchange?: () => void | Promise<void>;
	};
	let { onchange }: Props = $props();

	const categories = [
		{ value: 'rent', label: 'Shop Rent' },
		{ value: 'utilities', label: 'Electricity / Internet / Water' },
		{ value: 'salaries', label: 'Staff Salaries / Wages' },
		{ value: 'transport', label: 'Transport & Delivery' },
		{ value: 'marketing', label: 'Marketing & Samples' },
		{ value: 'general', label: 'General Operating Expense' }
	];

	const paymentMethods = [
		{ value: 'cash', label: 'Cash' },
		{ value: 'bank', label: 'Bank' },
		{ value: 'bkash', label: 'bKash / Mobile' },
		{ value: 'card', label: 'Card' }
	];

	let expenses = $state<Expense[]>([]);
	let expenseAccounts = $state<Account[]>([]);
	let loading = $state(true);
	let saving = $state(false);
	let createOpen = $state(false);
	let statusFilter = $state('');
	let categoryFilter = $state('');

	let formCategory = $state('rent');
	let formAccountId = $state<string>('');
	let formMethod = $state('cash');
	let formAmount = $state('');
	let formVendor = $state('');
	let formNotes = $state('');
	let formDate = $state('');
	let formFromDrawer = $state(false);

	let voidTarget = $state<Expense | null>(null);
	let voidReason = $state('');
	let voiding = $state(false);

	const categoryFilterOptions = [{ value: '', label: 'All Categories' }, ...categories];
	const statusFilterOptions = [
		{ value: '', label: 'All Statuses' },
		{ value: 'POSTED', label: 'Posted' },
		{ value: 'VOIDED', label: 'Voided' }
	];
	const expenseAccountOptions = $derived([
		{ value: '', label: 'Auto-map from category' },
		...expenseAccounts.map((acc) => ({ value: String(acc.ID), label: `${acc.Code} · ${acc.Name}` }))
	]);

	const expenseColumns: DataGridColumn<Expense>[] = [
		{ key: 'date', label: 'Date', type: 'date', accessor: (e) => e.Date },
		{ key: 'reference', label: 'Ref', type: 'text', accessor: (e) => e.Reference },
		{
			key: 'category',
			label: 'Category / Account',
			type: 'text',
			filterType: 'select',
			filterOptions: categories,
			accessor: (e) => e.Category
		},
		{ key: 'vendor', label: 'Vendor', type: 'text', accessor: (e) => e.VendorName || '—' },
		{
			key: 'method',
			label: 'Method',
			type: 'text',
			filterType: 'select',
			accessor: (e) => (e.PaymentMethod || '').toUpperCase()
		},
		{
			key: 'amount',
			label: 'Amount',
			type: 'currency',
			filterType: 'number',
			accessor: (e) => parseFloat(e.Amount) || 0
		},
		{
			key: 'status',
			label: 'Status',
			type: 'text',
			filterType: 'select',
			filterOptions: [
				{ label: 'POSTED', value: 'POSTED' },
				{ label: 'VOIDED', value: 'VOIDED' }
			],
			accessor: (e) => e.Status
		},
		{ key: 'actions', label: 'Action', align: 'right', sortable: false, filterable: false, hideable: false }
	];

	function errMsg(err: unknown, fallback: string): string {
		const e = err as { response?: { data?: { error?: string; message?: string } } };
		return e?.response?.data?.error || e?.response?.data?.message || fallback;
	}

	function openExpenseDrawer() {
		formCategory = 'rent';
		formAccountId = '';
		formMethod = 'cash';
		formAmount = '';
		formVendor = '';
		formNotes = '';
		formDate = '';
		formFromDrawer = false;
		createOpen = true;
	}

	async function loadExpenses() {
		loading = true;
		try {
			const [expRes, accRes] = await Promise.all([
				financeApi.expenses({
					...(statusFilter ? { status: statusFilter } : {}),
					...(categoryFilter ? { category: categoryFilter } : {}),
					limit: 100
				}),
				financeApi.accounts({ active: true })
			]);
			expenses = expRes.expenses || [];
			expenseAccounts = (accRes.accounts || []).filter((a) => a.Type === 'EXPENSE');
		} catch (err) {
			toast.error('Failed to load expenses', { description: errMsg(err, 'Request failed') });
		} finally {
			loading = false;
		}
	}

	async function handleCreate(e?: SubmitEvent) {
		e?.preventDefault();
		const amt = parseFloat(formAmount);
		if (!Number.isFinite(amt) || amt <= 0) {
			toast.warning('Enter a positive expense amount');
			return;
		}
		saving = true;
		try {
			await financeApi.createExpense({
				category: formCategory,
				...(formAccountId ? { accountId: Number(formAccountId) } : {}),
				paymentMethod: formMethod,
				amount: amt,
				vendorName: formVendor.trim(),
				notes: formNotes.trim(),
				...(formDate ? { date: new Date(formDate).toISOString() } : {}),
				fromCashDrawer: formMethod === 'cash' && formFromDrawer
			});
			toast.success('Expense recorded & posted to ledger');
			createOpen = false;
			await loadExpenses();
			await onchange?.();
		} catch (err) {
			toast.error('Failed to record expense', { description: errMsg(err, 'Request failed') });
		} finally {
			saving = false;
		}
	}

	async function handleVoid() {
		if (!voidTarget) return;
		voiding = true;
		try {
			await financeApi.voidExpense(voidTarget.ID, voidReason.trim());
			toast.success('Expense voided & reversed on ledger');
			voidTarget = null;
			voidReason = '';
			await loadExpenses();
			await onchange?.();
		} catch (err) {
			toast.error('Failed to void expense', { description: errMsg(err, 'Request failed') });
		} finally {
			voiding = false;
		}
	}

	onMount(() => {
		if (auth.hasPermission('expenses.read')) {
			void loadExpenses();
		} else {
			loading = false;
		}
	});
</script>

<div class="space-y-4">
	<div class="flex flex-wrap items-center justify-between gap-3 px-1">
		<div>
			<p class="overline">Expense Ledger</p>
			<h2 class="section-title">Recorded Shop Expenses</h2>
		</div>
	</div>

	<DataGrid
		caption="Recorded Shop Expenses"
		rows={expenses}
		columns={expenseColumns}
		getRowKey={(e) => e.ID}
		{loading}
		defaultSort={{ key: 'date', direction: 'descending' }}
		searchPlaceholder="Search ref, vendor, category, notes…"
		exportFilename="shop-expenses"
		itemLabel="expenses"
		onRefresh={() => void loadExpenses()}
	>
		{#snippet toolbarLeft()}
			<div class="w-44">
				<Select
					bind:value={categoryFilter}
					options={categoryFilterOptions}
					placeholder="All Categories"
					style="h-8.5 text-xs"
					onchange={() => void loadExpenses()}
				/>
			</div>
			<div class="w-36">
				<Select
					bind:value={statusFilter}
					options={statusFilterOptions}
					placeholder="All Statuses"
					style="h-8.5 text-xs"
					onchange={() => void loadExpenses()}
				/>
			</div>
		{/snippet}

		{#snippet toolbarRight()}
			{#if auth.hasPermission('expenses.write')}
				<Button
					class="btn-soothe h-8.5 gap-1.5 px-3 text-xs font-semibold"
					onclick={openExpenseDrawer}
				>
					<Plus class="h-3.5 w-3.5" />
					Record Expense
				</Button>
			{/if}
		{/snippet}

		{#snippet cell({ row: exp, column })}
			{#if column.key === 'date'}
				<span class="num-mono text-xs">{formatDate(exp.Date)}</span>
			{:else if column.key === 'reference'}
				<span class="num-mono text-xs text-muted-foreground">{exp.Reference}</span>
			{:else if column.key === 'category'}
				<div class="font-medium capitalize">{exp.Category}</div>
				{#if exp.Account}
					<div class="text-xs text-muted-foreground">
						{exp.Account.Code} · {exp.Account.Name}
					</div>
				{/if}
			{:else if column.key === 'vendor'}
				<span>{exp.VendorName || '—'}</span>
			{:else if column.key === 'method'}
				<span class="text-xs uppercase">{exp.PaymentMethod}</span>
			{:else if column.key === 'amount'}
				<span class="font-semibold">{formatCurrency(parseFloat(exp.Amount) || 0)}</span>
			{:else if column.key === 'status'}
				<span class={exp.Status === 'POSTED' ? 'badge-success' : 'badge-neutral'}>
					{exp.Status}
				</span>
			{:else if column.key === 'actions'}
				{#if exp.Status === 'POSTED' && auth.hasPermission('expenses.write')}
					<Button
						variant="outline"
						size="sm"
						onclick={() => {
							voidTarget = exp;
							voidReason = '';
						}}
						class="h-7 gap-1 text-xs text-danger"
					>
						<Ban class="h-3 w-3" />
						Void
					</Button>
				{/if}
			{/if}
		{/snippet}

		{#snippet empty()}
			<EmptyState
				icon={Receipt}
				title="No expenses recorded"
				description="Rent, electricity, salaries, and delivery expenses recorded here automatically update P&L and cash."
				actionLabel={auth.hasPermission('expenses.write') ? 'Record Expense' : ''}
				onAction={openExpenseDrawer}
			/>
		{/snippet}
	</DataGrid>
</div>

<FormDrawer
	bind:open={createOpen}
	size="md"
	overline="Finance · Bookkeeping"
	title="Record Operating Expense"
	subtitle="Pick what you paid for in plain words — double-entry journal lines post automatically."
	icon={Receipt}
>
	<form id="record-expense-form" method="POST" onsubmit={handleCreate} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Classification & Amount</legend>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label class="field-label">Category</label>
					<Select
						bind:value={formCategory}
						options={categories}
						placeholder="Select category"
						style="h-10"
					/>
				</div>

				<div>
					<label class="field-label">Paid Via</label>
					<Select
						bind:value={formMethod}
						options={paymentMethods}
						placeholder="Payment method"
						style="h-10"
					/>
				</div>
			</div>

			<div>
				<label for="exp-amount" class="field-label">
					Amount <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<div class="relative">
					<span
						class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-xs font-semibold text-muted-foreground"
					>
						{$settings.currency_symbol}
					</span>
					<Input
						id="exp-amount"
						type="number"
						inputmode="decimal"
						step="0.01"
						min="0.01"
						required
						bind:value={formAmount}
						placeholder="0.00"
						class="glass-input num-mono h-10 pl-9 text-base font-semibold"
					/>
				</div>
			</div>

			<div>
				<label class="field-label">Custom GL Account (Optional)</label>
				<Select
					bind:value={formAccountId}
					options={expenseAccountOptions}
					placeholder="Auto-map from category"
					style="h-10"
				/>
			</div>
		</fieldset>

		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Payee & Reference</legend>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label for="exp-vendor" class="field-label">Vendor / Payee</label>
					<Input
						id="exp-vendor"
						bind:value={formVendor}
						placeholder="Landlord, Utility Co, Staff..."
						class="glass-input h-10"
					/>
				</div>
				<div>
					<label for="exp-date" class="field-label">Date (Optional)</label>
					<DateInput id="exp-date" bind:value={formDate} placeholder="Today" />
				</div>
			</div>

			<div>
				<label for="exp-notes" class="field-label">Notes</label>
				<Input
					id="exp-notes"
					bind:value={formNotes}
					placeholder="Receipt reference or memo"
					class="glass-input h-10"
				/>
			</div>

			{#if formMethod === 'cash'}
				<label
					class="flex cursor-pointer items-center gap-2.5 rounded-lg border border-border/60 bg-background/40 px-3 py-2.5 text-xs font-medium text-foreground select-none"
				>
					<input type="checkbox" bind:checked={formFromDrawer} class="size-4 accent-primary" />
					Paid cash directly out of my currently open POS cash drawer
				</label>
			{/if}
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (createOpen = false)}>Cancel</Button>
			<Button
				type="submit"
				form="record-expense-form"
				disabled={saving}
				class="btn-soothe h-10 gap-2 px-5 text-sm font-semibold"
			>
				{#if saving}
					<Loader2 class="h-4 w-4 animate-spin" />
				{:else}
					<Plus class="h-4 w-4" />
				{/if}
				Record Expense
			</Button>
		</div>
	{/snippet}
</FormDrawer>

<Dialog.Root
	open={!!voidTarget}
	onOpenChange={(open) => {
		if (!open) voidTarget = null;
	}}
>
	<Dialog.Content class="sm:max-w-[420px]">
		<Dialog.Header>
			<Dialog.Title>Void Expense {voidTarget?.Reference}</Dialog.Title>
			<Dialog.Description>
				This creates an immutable reversing journal entry restoring cash/bank and removing the expense
				from P&L.
			</Dialog.Description>
		</Dialog.Header>
		<div class="py-3">
			<Label for="void-exp-reason" class="text-xs text-muted-foreground">Reason</Label>
			<Input
				id="void-exp-reason"
				bind:value={voidReason}
				placeholder="Duplicate entry, cancelled..."
				class="glass-input mt-1 h-10"
			/>
		</div>
		<Dialog.Footer>
			<Button variant="outline" onclick={() => (voidTarget = null)}>Cancel</Button>
			<Button variant="destructive" onclick={handleVoid} disabled={voiding}>
				{voiding ? 'Voiding...' : 'Confirm Void'}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
