<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Select } from '$lib/components/ui/select';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import ProductSelector from '$lib/components/ui/product-selector.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import { DataGrid, type DataGridColumn } from '$lib/components/ui/data-grid';
	import api from '$lib/api';
	import { crmApi, productsApi } from '$lib/api/resources';
	import type { Product, UserSummary } from '$lib/types';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency } from '$lib/utils';
	import { toast } from 'svelte-sonner';
	import {
		BadgeDollarSign,
		Layers,
		Loader2,
		Plus,
		RefreshCw,
		Tag,
		UserPlus,
		Users
	} from 'lucide-svelte';

	let books = $state<any[]>([]);
	let rules = $state<any[]>([]);
	let products = $state<Product[]>([]);
	let customers = $state<UserSummary[]>([]);
	let selectedBook = $state<any | null>(null);
	let loading = $state(true);
	let saving = $state(false);

	let bookDrawerOpen = $state(false);
	let ruleDrawerOpen = $state(false);
	let assignDrawerOpen = $state(false);

	let book = $state({
		code: '',
		name: '',
		currency: $settings.currency_code || 'BDT',
		priority: 10
	});
	let rule = $state({ productId: '', minQuantity: 1, price: 0, priority: 10 });
	let customerId = $state('');
	let assignmentBookId = $state('');

	const currencyOptions = [
		{ value: 'BDT', label: 'BDT — Bangladeshi Taka (৳)' },
		{ value: 'USD', label: 'USD — US Dollar ($)' },
		{ value: 'EUR', label: 'EUR — Euro (€)' },
		{ value: 'GBP', label: 'GBP — British Pound (£)' },
		{ value: 'INR', label: 'INR — Indian Rupee (₹)' },
		{ value: 'SAR', label: 'SAR — Saudi Riyal (﷼)' }
	];

	const customerOptions = $derived([
		{ value: '', label: 'Select a customer...' },
		...customers.map((c) => {
			const name = `${c.FirstName || ''} ${c.LastName || ''}`.trim() || c.Username;
			const contact = c.PhoneNumber || c.Email || '';
			return {
				value: String(c.ID),
				label: contact ? `${name} · ${contact}` : name
			};
		})
	]);

	const bookOptions = $derived([
		{ value: '', label: 'Select a price book...' },
		...books.map((b) => ({
			value: String(b.ID),
			label: `${b.Name} (${b.Code})`
		}))
	]);

	const selectedRuleProduct = $derived(
		products.find((p) => String(p.ID) === String(rule.productId)) ?? null
	);

	const savingsPreview = $derived.by(() => {
		if (!selectedRuleProduct || !selectedRuleProduct.SellingPrice) return null;
		const catalog = Number(selectedRuleProduct.SellingPrice);
		const contract = Number(rule.price);
		if (!Number.isFinite(contract) || catalog <= 0) return null;
		const diff = catalog - contract;
		const pct = (diff / catalog) * 100;
		return { catalog, diff, pct };
	});

	const productMap = $derived.by(() => {
		const m = new Map<number, Product>();
		for (const p of products) m.set(p.ID, p);
		return m;
	});

	$effect(() => {
		if (!auth.hasPermission('pricing.read')) {
			toast.error('Pricing access is required');
			goto('/');
		}
	});

	async function loadAll() {
		loading = true;
		try {
			const [booksRes, prodRes, custRes] = await Promise.all([
				api.get('/pricing/books'),
				productsApi.list(1, 200).catch(() => ({ products: [] })),
				crmApi.listCustomers({ page: 1, limit: 200 }).catch(() => ({ users: [] }))
			]);
			books = booksRes.data.priceBooks || [];
			products = Array.isArray(prodRes?.products) ? prodRes.products : [];
			customers = Array.isArray(custRes?.users) ? custRes.users : [];
			if (selectedBook) {
				selectedBook = books.find((item) => item.ID === selectedBook.ID) ?? null;
				if (selectedBook) await loadRules(selectedBook.ID);
			} else if (books.length > 0) {
				selectedBook = books[0];
				await loadRules(books[0].ID);
			}
		} catch (error: any) {
			toast.error('Could not load price books', {
				description: error.response?.data?.error || error.message
			});
		} finally {
			loading = false;
		}
	}

	async function loadRules(bookId: number) {
		try {
			const { data } = await api.get(`/pricing/books/${bookId}/rules`);
			rules = data.rules || [];
		} catch (error: any) {
			toast.error('Could not load price rules', {
				description: error.response?.data?.error || error.message
			});
		}
	}

	async function selectBook(item: any) {
		selectedBook = item;
		await loadRules(item.ID);
	}

	function openBookDrawer() {
		book = {
			code: '',
			name: '',
			currency: $settings.currency_code || 'BDT',
			priority: 10
		};
		bookDrawerOpen = true;
	}

	function openRuleDrawer() {
		if (!selectedBook) {
			toast.warning('Select a price book first');
			return;
		}
		rule = { productId: '', minQuantity: 1, price: 0, priority: 10 };
		ruleDrawerOpen = true;
	}

	function openAssignDrawer() {
		customerId = '';
		assignmentBookId = selectedBook ? String(selectedBook.ID) : books[0] ? String(books[0].ID) : '';
		assignDrawerOpen = true;
	}

	async function createBook(e: SubmitEvent) {
		e.preventDefault();
		if (!book.code.trim() || !book.name.trim()) {
			toast.warning('Code and name are required');
			return;
		}
		saving = true;
		try {
			const { data } = await api.post('/pricing/books', {
				code: book.code.trim(),
				name: book.name.trim(),
				currency: book.currency.trim().toUpperCase() || $settings.currency_code || 'BDT',
				priority: Number(book.priority) || 0,
				isActive: true
			});
			toast.success('Price book created');
			bookDrawerOpen = false;
			await loadAll();
			if (data?.ID) {
				const created = books.find((b) => b.ID === data.ID);
				if (created) await selectBook(created);
			}
		} catch (error: any) {
			toast.error('Could not create price book', {
				description: error.response?.data?.error || error.message
			});
		} finally {
			saving = false;
		}
	}

	async function createRule(e: SubmitEvent) {
		e.preventDefault();
		if (!selectedBook || !Number(rule.productId) || !(Number(rule.price) >= 0)) {
			toast.warning('Select a product and enter a valid contract price');
			return;
		}
		saving = true;
		try {
			await api.post(`/pricing/books/${selectedBook.ID}/rules`, {
				productId: Number(rule.productId),
				minQuantity: Number(rule.minQuantity) || 1,
				price: Number(rule.price),
				priority: Number(rule.priority) || 0,
				isActive: true
			});
			toast.success('Price rule added');
			ruleDrawerOpen = false;
			await loadRules(selectedBook.ID);
		} catch (error: any) {
			toast.error('Could not add price rule', {
				description: error.response?.data?.error || error.message
			});
		} finally {
			saving = false;
		}
	}

	async function assignBook(e: SubmitEvent) {
		e.preventDefault();
		if (!Number(customerId) || !Number(assignmentBookId)) {
			toast.warning('Select both a customer and a price book');
			return;
		}
		saving = true;
		try {
			await api.post(`/pricing/customers/${Number(customerId)}/books`, {
				priceBookId: Number(assignmentBookId),
				priority: 0,
				isActive: true
			});
			toast.success('Price book assigned to customer');
			assignDrawerOpen = false;
		} catch (error: any) {
			toast.error('Could not assign price book', {
				description: error.response?.data?.error || error.message
			});
		} finally {
			saving = false;
		}
	}

	onMount(loadAll);
</script>

<div class="mx-auto w-full max-w-7xl space-y-6 px-4 py-8 sm:px-6 lg:px-8 lg:py-10">
	<header class="page-header" data-animate="fade-up">
		<div>
			<p class="flex items-center gap-2 overline">
				<span class="inline-flex rounded-md bg-primary/10 p-1.5 text-primary">
					<BadgeDollarSign class="h-3.5 w-3.5" />
				</span>
				Commercial · Price Books
			</p>
			<h1 class="page-title mt-1">Pricing & Customer Contracts</h1>
			<p class="page-sub">
				Wholesale tiers, VIP customer rate cards, and quantity breaks. Standard catalog prices remain
				the fallback.
			</p>
		</div>

		<div class="flex flex-wrap items-center gap-2">
			<Button variant="outline" onclick={loadAll} disabled={loading} class="gap-1.5">
				<RefreshCw class="h-3.5 w-3.5 {loading ? 'animate-spin' : ''}" />
				Refresh
			</Button>
			{#if auth.hasPermission('pricing.write')}
				<Button
					variant="outline"
					onclick={openAssignDrawer}
					disabled={books.length === 0}
					class="gap-1.5"
				>
					<UserPlus class="h-3.5 w-3.5" />
					Assign to Customer
				</Button>
				<Button class="btn-soothe gap-1.5" onclick={openBookDrawer}>
					<Plus class="h-4 w-4" />
					New Price Book
				</Button>
			{/if}
		</div>
	</header>

	<div class="grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.55fr)]">
		<!-- Left Column: Price Books List -->
		<section class="panel overflow-hidden">
			<div class="panel-header">
				<div>
					<h2 class="section-title">Price Books</h2>
					<p class="text-xs text-muted-foreground">Select a rate card to view or add tiers.</p>
				</div>
				<span class="badge-neutral num-mono">{books.length}</span>
			</div>
			<div class="panel-body">
				{#if loading}
					<div class="flex items-center gap-2 py-8 text-sm text-muted-foreground">
						<Loader2 class="h-4 w-4 animate-spin text-primary" /> Loading price books…
					</div>
				{:else if books.length === 0}
					<EmptyState
						icon={Tag}
						title="No price books yet"
						description="Create your first price book for contractors, VIP buyers, or wholesale quantities."
						actionLabel={auth.hasPermission('pricing.write') ? 'New Price Book' : ''}
						onAction={openBookDrawer}
					/>
				{:else}
					<div class="space-y-2.5">
						{#each books as item (item.ID)}
							<button
								type="button"
								class="w-full rounded-xl border p-3.5 text-left transition-all {selectedBook?.ID ===
								item.ID
									? 'border-primary/50 bg-primary/[0.08] shadow-xs'
									: 'border-border/70 bg-background/35 hover:border-border hover:bg-muted/40'}"
								onclick={() => selectBook(item)}
							>
								<div class="flex items-center justify-between gap-2">
									<span class="font-semibold text-foreground">{item.Name}</span>
									<span class="badge-neutral num-mono text-[11px]">{item.Code}</span>
								</div>
								<div class="mt-1.5 flex items-center gap-2 text-xs text-muted-foreground">
									<span class="num-mono font-medium text-foreground/80">{item.Currency}</span>
									<span aria-hidden="true">·</span>
									<span>Priority {item.Priority}</span>
									<span aria-hidden="true">·</span>
									<span class={item.IsActive ? 'text-success' : 'text-muted-foreground'}>
										{item.IsActive ? 'Active' : 'Inactive'}
									</span>
								</div>
							</button>
						{/each}
					</div>
				{/if}
			</div>
		</section>

		<!-- Right Column: Selected Book Rules -->
		<section class="panel overflow-hidden">
			<div class="panel-header flex-wrap items-center gap-3">
				<div>
					<h2 class="section-title">
						{selectedBook ? `${selectedBook.Name} Rules` : 'Price Rules'}
					</h2>
					<p class="text-xs text-muted-foreground">
						{selectedBook
							? 'Contract & quantity-break prices applied automatically at POS checkout.'
							: 'Choose a price book on the left to manage its rules.'}
					</p>
				</div>
				{#if selectedBook && auth.hasPermission('pricing.write')}
					<Button size="sm" class="btn-soothe h-9 gap-1.5" onclick={openRuleDrawer}>
						<Plus class="h-3.5 w-3.5" />
						Add Price Tier
					</Button>
				{/if}
			</div>

			{#if !selectedBook}
				<EmptyState
					icon={Layers}
					title="Select a price book"
					description="Click any price book on the left to inspect product overrides and quantity tiers."
				/>
			{:else if rules.length === 0}
				<EmptyState
					icon={BadgeDollarSign}
					title="No rules in this price book"
					description="Add product contract prices or bulk quantity tiers to activate custom rates."
					actionLabel={auth.hasPermission('pricing.write') ? 'Add Price Tier' : ''}
					onAction={openRuleDrawer}
				/>
			{:else}
				<DataGrid
					caption="Price Book Rules"
					rows={rules}
					columns={[
						{
							key: 'target',
							label: 'Product / Target',
							type: 'text',
							hideable: false,
							accessor: (tier: any) => {
								const p = tier.ProductID ? productMap.get(tier.ProductID) : undefined;
								if (p) return `${p.Name} ${p.SKU}`;
								return tier.ProductID
									? `Product #${tier.ProductID}`
									: tier.CategoryID
										? `Category #${tier.CategoryID}`
										: `Sub-Category #${tier.SubCategoryID}`;
							}
						},
						{ key: 'minQty', label: 'Min Qty', type: 'number', filterType: 'number', accessor: (t: any) => t.MinQuantity },
						{ key: 'maxQty', label: 'Max Qty', type: 'number', filterType: 'number', accessor: (t: any) => t.MaxQuantity ?? Number.POSITIVE_INFINITY },
						{ key: 'price', label: 'Contract Price', type: 'currency', filterType: 'number', accessor: (t: any) => Number(t.Price) || 0 }
					]}
					getRowKey={(tier: any) => tier.ID}
					pageSize={10}
					searchPlaceholder="Search product or SKU…"
					exportFilename="price-book-rules"
					itemLabel="rules"
				>
					{#snippet cell({ row: tier, column })}
						{@const prod = tier.ProductID ? productMap.get(tier.ProductID) : undefined}
						{#if column.key === 'target'}
							{#if prod}
								<div class="font-medium text-foreground">{prod.Name}</div>
								<div class="num-mono text-xs text-muted-foreground">{prod.SKU}</div>
							{:else}
								<span class="num-mono text-sm">
									{tier.ProductID
										? `Product #${tier.ProductID}`
										: tier.CategoryID
											? `Category #${tier.CategoryID}`
											: `Sub-Category #${tier.SubCategoryID}`}
								</span>
							{/if}
						{:else if column.key === 'minQty'}
							<span>{tier.MinQuantity}</span>
						{:else if column.key === 'maxQty'}
							<span>{tier.MaxQuantity ?? '∞'}</span>
						{:else if column.key === 'price'}
							<span class="font-semibold text-primary">
								{formatCurrency(Number(tier.Price) || 0)}
							</span>
						{/if}
					{/snippet}
				</DataGrid>
			{/if}
		</section>
	</div>
</div>

<!-- Drawer 1: New Price Book -->
<FormDrawer
	bind:open={bookDrawerOpen}
	size="md"
	overline="Commercial · Price Book"
	title="New Price Book"
	subtitle="Create a named contract rate card or wholesale tier list."
	icon={Tag}
>
	<form id="pricing-book-form" method="POST" onsubmit={createBook} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Price Book Configuration</legend>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label for="pb-code" class="field-label">
						Book Code <span class="text-danger" aria-hidden="true">*</span>
					</label>
					<Input
						id="pb-code"
						name="code"
						required
						autocorrect="off"
						autocapitalize="none"
						spellcheck="false"
						class="glass-input num-mono h-10 w-full px-3 text-sm"
						placeholder="e.g. CONTRACTOR-VIP"
						bind:value={book.code}
					/>
				</div>

				<div>
					<label for="pb-priority" class="field-label">Priority</label>
					<Input
						id="pb-priority"
						name="priority"
						type="number"
						class="glass-input num-mono h-10 w-full px-3 text-sm"
						bind:value={book.priority}
					/>
					<p class="field-hint">Higher number overrides lower-priority books.</p>
				</div>
			</div>

			<div>
				<label for="pb-name" class="field-label">
					Display Name <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Input
					id="pb-name"
					name="name"
					required
					class="glass-input h-10 w-full px-3 text-sm"
					placeholder="e.g. Electrical Contractor Trade Rates"
					bind:value={book.name}
				/>
			</div>

			<div>
				<label class="field-label">Currency</label>
				<Select
					bind:value={book.currency}
					options={currencyOptions}
					placeholder="Select currency"
					style="h-10"
				/>
			</div>
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (bookDrawerOpen = false)}>Cancel</Button>
			<Button type="submit" form="pricing-book-form" class="btn-soothe h-10 px-5" disabled={saving}>
				{#if saving}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				Create Price Book
			</Button>
		</div>
	{/snippet}
</FormDrawer>

<!-- Drawer 2: Add Price Tier -->
<FormDrawer
	bind:open={ruleDrawerOpen}
	size="md"
	overline="Price Book Rule"
	title="Add Price Tier"
	subtitle={selectedBook ? `Adding contract rule to ${selectedBook.Name}` : ''}
	icon={Layers}
>
	<form id="pricing-rule-form" method="POST" onsubmit={createRule} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Product & Quantity Break</legend>
			<div>
				<label class="field-label">
					Product <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<ProductSelector
					bind:value={rule.productId}
					placeholder="Search product by name or SKU..."
					className="w-full"
				/>
				{#if selectedRuleProduct}
					<p class="field-hint">
						Current catalog price:
						<span class="num-mono font-semibold text-foreground">
							{formatCurrency(selectedRuleProduct.SellingPrice)}
						</span>
					</p>
				{/if}
			</div>

			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label for="rule-min-qty" class="field-label">Minimum Quantity</label>
					<Input
						id="rule-min-qty"
						type="number"
						min="1"
						step="1"
						class="glass-input num-mono h-10 w-full px-3 text-sm"
						bind:value={rule.minQuantity}
					/>
					<p class="field-hint">Applies from 1+ units if set to 1.</p>
				</div>

				<div>
					<label for="rule-priority" class="field-label">Rule Priority</label>
					<Input
						id="rule-priority"
						type="number"
						class="glass-input num-mono h-10 w-full px-3 text-sm"
						bind:value={rule.priority}
					/>
				</div>
			</div>

			<div>
				<label for="rule-price" class="field-label">
					Contract Unit Price <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<div class="relative">
					<span
						class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-xs font-semibold text-muted-foreground"
					>
						{$settings.currency_symbol}
					</span>
					<Input
						id="rule-price"
						type="number"
						inputmode="decimal"
						min="0"
						step="0.01"
						required
						class="glass-input num-mono h-10 w-full pl-9 text-sm font-semibold"
						bind:value={rule.price}
					/>
				</div>
				{#if savingsPreview}
					<p class="mt-1.5 text-xs font-medium {savingsPreview.diff >= 0 ? 'text-success' : 'text-warning'}">
						{savingsPreview.diff >= 0
							? `Saves ${formatCurrency(savingsPreview.diff)} (${savingsPreview.pct.toFixed(1)}% off catalog)`
							: `${formatCurrency(Math.abs(savingsPreview.diff))} above catalog price`}
					</p>
				{/if}
			</div>
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (ruleDrawerOpen = false)}>Cancel</Button>
			<Button
				type="submit"
				form="pricing-rule-form"
				class="btn-soothe h-10 px-5"
				disabled={saving || !Number(rule.productId)}
			>
				{#if saving}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				Add Price Tier
			</Button>
		</div>
	{/snippet}
</FormDrawer>

<!-- Drawer 3: Assign Price Book to Customer -->
<FormDrawer
	bind:open={assignDrawerOpen}
	size="md"
	overline="Customer Contract"
	title="Assign Price Book to Customer"
	subtitle="Link a customer account to a custom rate card for automatic POS pricing."
	icon={Users}
>
	<form id="pricing-assign-form" method="POST" onsubmit={assignBook} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Customer Assignment</legend>
			<div>
				<label class="field-label">
					Customer <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Select
					bind:value={customerId}
					options={customerOptions}
					placeholder="Select a customer..."
					style="h-10"
				/>
			</div>

			<div>
				<label class="field-label">
					Price Book <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Select
					bind:value={assignmentBookId}
					options={bookOptions}
					placeholder="Select a price book..."
					style="h-10"
				/>
			</div>
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (assignDrawerOpen = false)}>Cancel</Button>
			<Button
				type="submit"
				form="pricing-assign-form"
				class="btn-soothe h-10 px-5"
				disabled={saving || !Number(customerId) || !Number(assignmentBookId)}
			>
				{#if saving}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				Assign Price Book
			</Button>
		</div>
	{/snippet}
</FormDrawer>
