<script lang="ts">
	import { onMount } from 'svelte';
	import { financeApi } from '$lib/api/resources';
	import { auth } from '$lib/stores/auth';
	import type { Account, TaxClass } from '$lib/types';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { Select } from '$lib/components/ui/select';
	import { Switch } from '$lib/components/ui/switch';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { toast } from 'svelte-sonner';
	import { Plus, Trash2, Check, Loader2, ShieldAlert, Landmark, Percent } from 'lucide-svelte';

	let accounts = $state<Account[]>([]);
	let taxClasses = $state<TaxClass[]>([]);
	let loading = $state(true);
	let accountSearch = $state('');

	// New account form
	let newAccCode = $state('');
	let newAccName = $state('');
	let newAccType = $state<'ASSET' | 'LIABILITY' | 'EQUITY' | 'REVENUE' | 'EXPENSE'>('EXPENSE');
	let newAccDesc = $state('');
	let savingAcc = $state(false);
	let accountDrawerOpen = $state(false);

	// New tax class form
	let newTaxCode = $state('');
	let newTaxName = $state('');
	let newTaxRate = $state('0');
	let newTaxInclusive = $state(false);
	let savingTax = $state(false);
	let taxDrawerOpen = $state(false);

	const accountTypeOptions = [
		{ value: 'EXPENSE', label: 'EXPENSE' },
		{ value: 'ASSET', label: 'ASSET' },
		{ value: 'LIABILITY', label: 'LIABILITY' },
		{ value: 'EQUITY', label: 'EQUITY' },
		{ value: 'REVENUE', label: 'REVENUE' }
	];

	// Opening balance wizard
	let obCash = $state('');
	let obSafe = $state('');
	let obBank = $state('');
	let obBkash = $state('');
	let obPayables = $state('');
	let obDesc = $state('Initial shop opening balances');
	let postingOB = $state(false);

	const filteredAccounts = $derived.by(() => {
		const q = accountSearch.trim().toLowerCase();
		if (!q) return accounts;
		return accounts.filter(
			(a) =>
				a.Code.toLowerCase().includes(q) ||
				a.Name.toLowerCase().includes(q) ||
				a.Type.toLowerCase().includes(q)
		);
	});

	const openingEquityPreview = $derived.by(() => {
		const assets =
			(parseFloat(obCash) || 0) +
			(parseFloat(obSafe) || 0) +
			(parseFloat(obBank) || 0) +
			(parseFloat(obBkash) || 0);
		const liab = parseFloat(obPayables) || 0;
		return Math.round((assets - liab) * 100) / 100;
	});

	function errMsg(err: unknown, fallback: string): string {
		const e = err as { response?: { data?: { error?: string; message?: string } } };
		return e?.response?.data?.error || e?.response?.data?.message || fallback;
	}

	async function loadAll() {
		loading = true;
		try {
			const [accRes, tcRes] = await Promise.all([financeApi.accounts(), financeApi.taxClasses()]);
			accounts = accRes.accounts || [];
			taxClasses = tcRes.taxClasses || [];
		} catch (err) {
			toast.error('Failed to load setup data', { description: errMsg(err, 'Request failed') });
		} finally {
			loading = false;
		}
	}

	async function createAccount(e?: SubmitEvent) {
		e?.preventDefault();
		if (!newAccCode.trim() || !newAccName.trim()) {
			toast.warning('Account code and name are required');
			return;
		}
		savingAcc = true;
		try {
			await financeApi.createAccount({
				code: newAccCode.trim(),
				name: newAccName.trim(),
				type: newAccType,
				description: newAccDesc.trim()
			});
			toast.success('Account created');
			newAccCode = '';
			newAccName = '';
			newAccDesc = '';
			accountDrawerOpen = false;
			await loadAll();
		} catch (err) {
			toast.error('Failed to create account', { description: errMsg(err, 'Request failed') });
		} finally {
			savingAcc = false;
		}
	}

	async function toggleAccountActive(acc: Account) {
		try {
			await financeApi.updateAccount(acc.ID, { isActive: !acc.IsActive });
			toast.success(`Account ${acc.IsActive ? 'deactivated' : 'activated'}`);
			await loadAll();
		} catch (err) {
			toast.error('Cannot update account', { description: errMsg(err, 'Request failed') });
		}
	}

	async function removeAccount(acc: Account) {
		try {
			await financeApi.deleteAccount(acc.ID);
			toast.success('Account deleted');
			await loadAll();
		} catch (err) {
			toast.error('Cannot delete account', { description: errMsg(err, 'Request failed') });
		}
	}

	async function createTaxClass(e?: SubmitEvent) {
		e?.preventDefault();
		const rate = parseFloat(newTaxRate);
		if (!newTaxCode.trim() || !newTaxName.trim() || !Number.isFinite(rate) || rate < 0 || rate > 100) {
			toast.warning('Enter valid tax code, name, and rate (0-100)');
			return;
		}
		savingTax = true;
		try {
			await financeApi.createTaxClass({
				code: newTaxCode.trim().toUpperCase(),
				name: newTaxName.trim(),
				rate,
				isInclusive: newTaxInclusive
			});
			toast.success('Tax class created');
			newTaxCode = '';
			newTaxName = '';
			newTaxRate = '0';
			newTaxInclusive = false;
			taxDrawerOpen = false;
			await loadAll();
		} catch (err) {
			toast.error('Failed to create tax class', { description: errMsg(err, 'Request failed') });
		} finally {
			savingTax = false;
		}
	}

	async function removeTaxClass(tc: TaxClass) {
		try {
			await financeApi.deleteTaxClass(tc.ID);
			toast.success('Tax class removed');
			await loadAll();
		} catch (err) {
			toast.error('Cannot delete tax class', { description: errMsg(err, 'Request failed') });
		}
	}

	async function submitOpeningBalances() {
		const entries: { accountCode: string; amount: string; description: string }[] = [];
		const pushIfPos = (code: string, raw: string, description: string) => {
			const n = parseFloat(raw);
			if (Number.isFinite(n) && n > 0) {
				entries.push({ accountCode: code, amount: n.toFixed(2), description });
			}
		};
		pushIfPos('1000', obCash, 'Opening Cash');
		pushIfPos('1010', obSafe, 'Opening Safe Cash');
		pushIfPos('1020', obBank, 'Opening Bank Balance');
		pushIfPos('1040', obBkash, 'Opening bKash / Mobile Money');
		pushIfPos('2000', obPayables, 'Opening Supplier Payables');

		if (entries.length === 0) {
			toast.warning('Enter at least one opening balance greater than zero');
			return;
		}
		postingOB = true;
		try {
			await financeApi.postOpeningBalances({
				description: obDesc.trim() || 'Opening shop balances',
				balances: entries
			});
			toast.success('Opening balances posted & balanced into Opening Balance Equity (3200)');
			obCash = '';
			obSafe = '';
			obBank = '';
			obBkash = '';
			obPayables = '';
		} catch (err) {
			toast.error('Failed to post opening balances', { description: errMsg(err, 'Request failed') });
		} finally {
			postingOB = false;
		}
	}

	onMount(() => {
		void loadAll();
	});
</script>

<div class="space-y-6">
	<!-- Opening Balance Setup Wizard -->
	{#if auth.hasPermission('finance.manage')}
		<section class="panel overflow-hidden">
			<div class="panel-header">
				<div>
					<p class="overline">Shop Go-Live Wizard</p>
					<h2 class="section-title">Opening Balances Setup</h2>
					<p class="text-sm text-muted-foreground">
						Enter your starting Cash, Bank, bKash, and initial supplier payables — automatically offset to 3200 Opening Balance Equity.
					</p>
				</div>
			</div>
			<div class="panel-body space-y-4">
				<div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
					<div>
						<Label class="text-xs text-muted-foreground">1000 · Cash in Till</Label>
						<Input type="number" step="0.01" min="0" bind:value={obCash} placeholder="0.00" class="glass-input num-mono mt-1 h-10" />
					</div>
					<div>
						<Label class="text-xs text-muted-foreground">1010 · Safe Cash</Label>
						<Input type="number" step="0.01" min="0" bind:value={obSafe} placeholder="0.00" class="glass-input num-mono mt-1 h-10" />
					</div>
					<div>
						<Label class="text-xs text-muted-foreground">1020 · Bank Account</Label>
						<Input type="number" step="0.01" min="0" bind:value={obBank} placeholder="0.00" class="glass-input num-mono mt-1 h-10" />
					</div>
					<div>
						<Label class="text-xs text-muted-foreground">1040 · bKash / Mobile</Label>
						<Input type="number" step="0.01" min="0" bind:value={obBkash} placeholder="0.00" class="glass-input num-mono mt-1 h-10" />
					</div>
					<div>
						<Label class="text-xs text-muted-foreground">2000 · Opening AP Owed</Label>
						<Input type="number" step="0.01" min="0" bind:value={obPayables} placeholder="0.00" class="glass-input num-mono mt-1 h-10" />
					</div>
				</div>
				<div class="flex flex-wrap items-center justify-between gap-3">
					<div class="text-xs text-muted-foreground">
						Auto-offset to <strong>3200 Opening Balance Equity</strong>:
						<span class="num-mono font-semibold text-foreground">{openingEquityPreview.toFixed(2)}</span>
					</div>
					<div class="flex items-center gap-2">
						<Input bind:value={obDesc} placeholder="Memo" class="glass-input h-10 w-60 text-sm" />
						<Button onclick={submitOpeningBalances} disabled={postingOB} class="btn-soothe h-10 gap-2 text-sm">
							{#if postingOB}
								<Loader2 class="h-4 w-4 animate-spin" />
							{:else}
								<Check class="h-4 w-4" />
							{/if}
							Post Opening Balances
						</Button>
					</div>
				</div>
			</div>
		</section>
	{/if}

	<!-- Tax Classes Management -->
	<section class="panel overflow-hidden">
		<div class="panel-header flex flex-wrap items-center justify-between gap-3">
			<div>
				<p class="overline">Product VAT & Tax Profiles</p>
				<h2 class="section-title">Tax Classes</h2>
			</div>
			{#if auth.hasPermission('tax.manage')}
				<Button
					size="sm"
					class="btn-soothe h-9 gap-1.5 px-3.5 text-xs font-semibold"
					onclick={() => (taxDrawerOpen = true)}
				>
					<Plus class="h-3.5 w-3.5" />
					New Tax Class
				</Button>
			{/if}
		</div>
		<div class="panel-body space-y-4">
			<div class="overflow-x-auto">
				<table class="ledger-table">
					<thead>
						<tr>
							<th>Code</th>
							<th>Name</th>
							<th class="text-right">Rate</th>
							<th>Pricing Mode</th>
							<th>Status</th>
							<th class="text-right">Action</th>
						</tr>
					</thead>
					<tbody>
						{#each taxClasses as tc (tc.ID)}
							<tr>
								<td class="num-mono font-semibold">{tc.Code}</td>
								<td>{tc.Name}</td>
								<td class="col-num num-mono">{tc.Rate}%</td>
								<td class="text-xs">{tc.IsInclusive ? 'Tax Included in Price' : 'Added at Checkout'}</td>
								<td>
									<span class={tc.IsActive ? 'badge-success' : 'badge-neutral'}>
										{tc.IsActive ? 'Active' : 'Inactive'}
									</span>
								</td>
								<td class="text-right">
									{#if auth.hasPermission('tax.manage')}
										<Button variant="outline" size="sm" onclick={() => removeTaxClass(tc)} class="h-8 text-danger">
											<Trash2 class="h-3.5 w-3.5" />
										</Button>
									{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</div>
	</section>

	<!-- Chart of Accounts CRUD -->
	<section class="panel overflow-hidden">
		<div class="panel-header flex flex-wrap items-center justify-between gap-3">
			<div>
				<p class="overline">General Ledger Structure</p>
				<h2 class="section-title">Chart of Accounts ({accounts.length})</h2>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				<Input
					bind:value={accountSearch}
					placeholder="Filter by code, name, type..."
					class="glass-input h-9 w-56 text-xs"
				/>
				{#if auth.hasPermission('finance.manage')}
					<Button
						size="sm"
						class="btn-soothe h-9 gap-1.5 px-3.5 text-xs font-semibold"
						onclick={() => (accountDrawerOpen = true)}
					>
						<Plus class="h-3.5 w-3.5" />
						New Account
					</Button>
				{/if}
			</div>
		</div>
		<div class="panel-body space-y-4">

			{#if loading}
				<p class="text-sm text-muted-foreground">Loading chart of accounts...</p>
			{:else}
				<div class="max-h-[420px] overflow-x-auto overflow-y-auto">
					<table class="ledger-table">
						<thead>
							<tr>
								<th>Code</th>
								<th>Name</th>
								<th>Type</th>
								<th>Scope</th>
								<th>Status</th>
								<th class="text-right">Action</th>
							</tr>
						</thead>
						<tbody>
							{#each filteredAccounts as acc (acc.ID)}
								<tr>
									<td class="num-mono font-semibold">{acc.Code}</td>
									<td>
										<div class="font-medium">{acc.Name}</div>
										{#if acc.Description}
											<div class="text-xs text-muted-foreground">{acc.Description}</div>
										{/if}
									</td>
									<td><span class="badge-neutral">{acc.Type}</span></td>
									<td class="text-xs text-muted-foreground">
										{#if acc.System}
											<span class="inline-flex items-center gap-1">
												<ShieldAlert class="h-3 w-3" /> System
											</span>
										{:else}
											Custom
										{/if}
									</td>
									<td>
										<span class={acc.IsActive ? 'badge-success' : 'badge-neutral'}>
											{acc.IsActive ? 'Active' : 'Inactive'}
										</span>
									</td>
									<td class="text-right">
										{#if !acc.System && auth.hasPermission('finance.manage')}
											<div class="flex justify-end gap-1.5">
												<Button variant="outline" size="sm" onclick={() => toggleAccountActive(acc)} class="h-7 text-xs">
													{acc.IsActive ? 'Disable' : 'Enable'}
												</Button>
												<Button variant="outline" size="sm" onclick={() => removeAccount(acc)} class="h-7 text-xs text-danger">
													<Trash2 class="h-3 w-3" />
												</Button>
											</div>
										{/if}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</div>
	</section>
</div>

<FormDrawer
	bind:open={taxDrawerOpen}
	size="md"
	overline="Tax Configuration"
	title="New Tax Class"
	subtitle="Create a reusable VAT or sales tax rate for catalog products."
	icon={Percent}
>
	<form id="finance-tax-form" method="POST" onsubmit={createTaxClass} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Tax Rule</legend>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label for="tax-code" class="field-label">
						Tax Code <span class="text-danger" aria-hidden="true">*</span>
					</label>
					<Input
						id="tax-code"
						required
						autocorrect="off"
						autocapitalize="none"
						spellcheck="false"
						placeholder="e.g. VAT15"
						bind:value={newTaxCode}
						class="glass-input num-mono h-10"
					/>
				</div>
				<div>
					<label for="tax-rate" class="field-label">
						Rate (%) <span class="text-danger" aria-hidden="true">*</span>
					</label>
					<Input
						id="tax-rate"
						type="number"
						inputmode="decimal"
						step="0.01"
						min="0"
						max="100"
						required
						bind:value={newTaxRate}
						class="glass-input num-mono h-10"
					/>
				</div>
			</div>

			<div>
				<label for="tax-name" class="field-label">
					Display Name <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Input
					id="tax-name"
					required
					placeholder="e.g. Standard VAT 15%"
					bind:value={newTaxName}
					class="glass-input h-10"
				/>
			</div>

			<div
				class="flex items-center justify-between gap-3 rounded-lg border border-border/60 bg-background/40 px-3.5 py-3"
			>
				<div>
					<label for="tax-inclusive" class="cursor-pointer text-sm font-medium text-foreground">
						Tax-inclusive pricing
					</label>
					<p class="text-xs text-muted-foreground">
						Include tax inside the catalog selling price instead of adding at checkout.
					</p>
				</div>
				<Switch id="tax-inclusive" bind:checked={newTaxInclusive} />
			</div>
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (taxDrawerOpen = false)}>Cancel</Button>
			<Button type="submit" form="finance-tax-form" disabled={savingTax} class="btn-soothe h-10 px-5">
				{#if savingTax}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				Create Tax Class
			</Button>
		</div>
	{/snippet}
</FormDrawer>

<FormDrawer
	bind:open={accountDrawerOpen}
	size="md"
	overline="Chart of Accounts"
	title="New GL Account"
	subtitle="Add a custom ledger account for expenses, assets, liabilities, or revenue."
	icon={Landmark}
>
	<form id="finance-account-form" method="POST" onsubmit={createAccount} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Account Details</legend>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label for="acc-code" class="field-label">
						Account Code <span class="text-danger" aria-hidden="true">*</span>
					</label>
					<Input
						id="acc-code"
						required
						autocorrect="off"
						autocapitalize="none"
						spellcheck="false"
						placeholder="e.g. 5950"
						bind:value={newAccCode}
						class="glass-input num-mono h-10"
					/>
				</div>
				<div>
					<label class="field-label">
						Account Type <span class="text-danger" aria-hidden="true">*</span>
					</label>
					<Select
						bind:value={newAccType}
						options={accountTypeOptions}
						placeholder="EXPENSE"
						style="h-10"
					/>
				</div>
			</div>

			<div>
				<label for="acc-name" class="field-label">
					Account Name <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Input
					id="acc-name"
					required
					placeholder="e.g. Delivery Fuel & Fleet"
					bind:value={newAccName}
					class="glass-input h-10"
				/>
			</div>

			<div>
				<label for="acc-desc" class="field-label">Description</label>
				<Input
					id="acc-desc"
					placeholder="Optional usage notes for bookkeepers"
					bind:value={newAccDesc}
					class="glass-input h-10"
				/>
			</div>
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (accountDrawerOpen = false)}>
				Cancel
			</Button>
			<Button
				type="submit"
				form="finance-account-form"
				disabled={savingAcc}
				class="btn-soothe h-10 px-5"
			>
				{#if savingAcc}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				Create Account
			</Button>
		</div>
	{/snippet}
</FormDrawer>
