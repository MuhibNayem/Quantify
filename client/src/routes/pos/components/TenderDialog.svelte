<script lang="ts">
	import { tick } from 'svelte';
	import {
		Banknote,
		Check,
		CreditCard,
		Landmark,
		Loader2,
		QrCode,
		Receipt,
		Split,
		Wallet,
		X
	} from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';
	import { DateInput, todayIso } from '$lib/components/ui/date-input';
	import type { SplitLeg } from './PaymentMethods.svelte';

	type CustomerLike = {
		ID: number;
		FirstName?: string;
		LastName?: string;
		Username?: string;
		loyalty?: { Points?: number };
	} | null;

	type Props = {
		open: boolean;
		total: number;
		subtotal: number;
		tax: number;
		discount: number;
		itemCount: number;
		isOnline: boolean;
		paymentMethod: string | null;
		selectedCustomer: CustomerLike;
		customerAdvance: number;
		pointsToRedeem: number;
		dueDate: string;
		splitPayments: SplitLeg[];
		splitValidation: { ok: boolean; reason: string };
		canCompleteOrder: boolean;
		isProcessing: boolean;
		onSelectPayment: (method: string) => void;
		onConfirm: () => Promise<void> | void;
		onClose: () => void;
	};

	let {
		open = $bindable(false),
		total,
		subtotal,
		tax,
		discount,
		itemCount,
		isOnline,
		paymentMethod,
		selectedCustomer,
		customerAdvance,
		pointsToRedeem = $bindable(0),
		dueDate = $bindable(''),
		splitPayments = $bindable<SplitLeg[]>([]),
		splitValidation,
		canCompleteOrder,
		isProcessing,
		onSelectPayment,
		onConfirm,
		onClose
	}: Props = $props();

	let dialogEl = $state<HTMLDialogElement | null>(null);
	let cashInputEl = $state<HTMLInputElement | null>(null);
	let cashTendered = $state<string | number>('');

	const round2 = (v: number) => Math.round(v * 100) / 100;

	const methods = [
		{
			id: 'CASH',
			label: 'Cash',
			key: '1',
			icon: Banknote,
			iconClass: 'text-emerald-600',
			activeClass: 'border-emerald-500/50 bg-emerald-500/10 text-emerald-700 shadow-2xs',
			offlineSafe: true
		},
		{
			id: 'CARD',
			label: 'Card',
			key: '2',
			icon: CreditCard,
			iconClass: 'text-indigo-600',
			activeClass: 'border-indigo-500/50 bg-indigo-500/10 text-indigo-700 shadow-2xs',
			offlineSafe: false
		},
		{
			id: 'BKASH',
			label: 'bKash',
			key: '3',
			icon: QrCode,
			iconClass: 'text-pink-600',
			activeClass: 'border-pink-500/50 bg-pink-500/10 text-pink-700 shadow-2xs',
			offlineSafe: false
		},
		{
			id: 'BANK',
			label: 'Bank',
			key: '4',
			icon: Landmark,
			iconClass: 'text-sky-600',
			activeClass: 'border-sky-500/50 bg-sky-500/10 text-sky-700 shadow-2xs',
			offlineSafe: false
		},
		{
			id: 'CREDIT',
			label: 'Credit',
			key: '5',
			icon: Receipt,
			iconClass: 'text-amber-600',
			activeClass: 'border-amber-500/50 bg-amber-500/10 text-amber-700 shadow-2xs',
			offlineSafe: false
		},
		{
			id: 'ADVANCE',
			label: 'Advance',
			key: '6',
			icon: Wallet,
			iconClass: 'text-violet-600',
			activeClass: 'border-violet-500/50 bg-violet-500/10 text-violet-700 shadow-2xs',
			offlineSafe: false
		},
		{
			id: 'SPLIT',
			label: 'Split',
			key: '7',
			icon: Split,
			iconClass: 'text-teal-600',
			activeClass: 'border-teal-500/50 bg-teal-500/10 text-teal-700 shadow-2xs',
			offlineSafe: false
		}
	] as const;

	const parsedCash = $derived.by(() => {
		const n = parseFloat(String(cashTendered ?? ''));
		return Number.isFinite(n) && n >= 0 ? round2(n) : 0;
	});

	const changeDue = $derived(round2(parsedCash - total));
	const cashInsufficient = $derived(
		paymentMethod === 'CASH' && String(cashTendered ?? '').trim() !== '' && parsedCash + 0.005 < total
	);

	const quickAmounts = $derived.by(() => {
		const base = Math.ceil(total);
		const candidates = new Set<number>([round2(total)]);
		for (const step of [50, 100, 500, 1000, 2000, 5000]) {
			const roundedUp = Math.ceil(base / step) * step;
			if (roundedUp > total) candidates.add(roundedUp);
		}
		return Array.from(candidates)
			.sort((a, b) => a - b)
			.slice(0, 5);
	});

	const splitEntered = $derived(
		round2(splitPayments.reduce((acc, leg) => acc + (Number(leg.amount) || 0), 0))
	);
	const splitRemaining = $derived(round2(total - splitEntered));

	$effect(() => {
		if (!dialogEl) return;
		if (open && !dialogEl.open) {
			if (!paymentMethod) onSelectPayment('CASH');
			cashTendered = total > 0 ? total.toFixed(2) : '';
			dialogEl.showModal();
			void tick().then(() => {
				cashInputEl?.focus();
				cashInputEl?.select();
			});
		} else if (!open && dialogEl.open) {
			dialogEl.close();
		}
	});

	function handleNativeClose() {
		if (open) {
			open = false;
			onClose();
		}
	}

	function selectMethod(id: string) {
		if (!isOnline && id !== 'CASH') return;
		onSelectPayment(id);
		if (id === 'CASH') {
			cashTendered = total > 0 ? total.toFixed(2) : '';
			void tick().then(() => {
				cashInputEl?.focus();
				cashInputEl?.select();
			});
		}
	}

	function handleDialogKeydown(e: KeyboardEvent) {
		const target = e.target as HTMLElement | null;
		const inInput =
			target && (target.tagName === 'INPUT' || target.tagName === 'SELECT' || target.tagName === 'TEXTAREA');

		if (!inInput && e.key >= '1' && e.key <= '7') {
			const idx = Number(e.key) - 1;
			if (methods[idx]) {
				e.preventDefault();
				selectMethod(methods[idx].id);
			}
			return;
		}
		if (e.key === 'Enter' && (e.ctrlKey || e.metaKey || target === cashInputEl || !inInput)) {
			if (canSubmit) {
				e.preventDefault();
				void submitOrder();
			}
		}
	}

	const canSubmit = $derived(canCompleteOrder && !isProcessing && !cashInsufficient);

	async function submitOrder() {
		if (!canSubmit) return;
		await onConfirm();
		open = false;
	}

	function addSplitLeg(method: SplitLeg['method'] = 'cash', amount = 0) {
		splitPayments = [...splitPayments, { method, amount: Math.max(0, round2(amount)), reference: '' }];
	}
</script>

<dialog
	bind:this={dialogEl}
	onclose={handleNativeClose}
	onkeydown={handleDialogKeydown}
	aria-labelledby="pos-tender-title"
	class="pos-native-dialog w-full max-w-lg rounded-2xl border border-border/80 bg-card p-0 text-foreground shadow-2xl"
>
	<div class="flex items-center justify-between border-b border-border/70 px-5 py-4">
		<div>
			<h1 id="pos-tender-title" class="text-base font-semibold tracking-tight text-foreground">
				Tender &amp; Complete Sale
			</h1>
			<p class="mt-0.5 text-xs text-muted-foreground">
				{itemCount} item{itemCount === 1 ? '' : 's'} · Press <kbd class="pos-kbd">Enter</kbd> to
				confirm or <kbd class="pos-kbd">Esc</kbd> to cancel
			</p>
		</div>
		<button
			type="button"
			onclick={() => (open = false)}
			aria-label="Close tender dialog"
			class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground transition hover:bg-muted hover:text-foreground"
		>
			<X class="h-4 w-4" />
		</button>
	</div>

	<div class="space-y-4 p-5">
		<!-- Kinetic Total Strip -->
		<div class="grid grid-cols-3 gap-2 rounded-xl border border-border/70 bg-muted/35 p-3.5">
			<div>
				<span class="block text-[11px] font-medium text-muted-foreground">Amount Due</span>
				<span class="num-mono mt-0.5 block text-xl font-bold text-foreground">
					{formatCurrency(total)}
				</span>
			</div>
			<div>
				<span class="block text-[11px] font-medium text-muted-foreground">Tendered</span>
				<span class="num-mono mt-0.5 block text-xl font-semibold text-foreground">
					{paymentMethod === 'CASH' ? formatCurrency(parsedCash) : formatCurrency(total)}
				</span>
			</div>
			<div class="text-right">
				<span class="block text-[11px] font-medium text-muted-foreground">
					{changeDue < 0 && paymentMethod === 'CASH' ? 'Remaining' : 'Change Due'}
				</span>
				<span
					class="num-mono mt-0.5 block text-xl font-bold {paymentMethod === 'CASH' && changeDue < 0
						? 'text-destructive'
						: 'text-success'}"
				>
					{paymentMethod === 'CASH'
						? formatCurrency(Math.abs(changeDue))
						: formatCurrency(0)}
				</span>
			</div>
		</div>

		<!-- Payment Method Selector (1-7) -->
		<div>
			<div class="mb-1.5 flex items-center justify-between">
				<span class="text-xs font-semibold text-muted-foreground">Payment Method</span>
				{#if !isOnline}
					<span class="text-[11px] font-medium text-warning">Offline: Cash only</span>
				{/if}
			</div>
			<div class="grid grid-cols-4 gap-1.5 sm:grid-cols-7">
				{#each methods as m (m.id)}
					{@const Icon = m.icon}
					{@const disabled = !isOnline && !m.offlineSafe}
					{@const selected = paymentMethod === m.id}
					<button
						type="button"
						{disabled}
						onclick={() => selectMethod(m.id)}
						class="flex flex-col items-center justify-center gap-1 rounded-xl border px-2 py-2 text-[11px] font-semibold transition {selected
							? m.activeClass
							: 'border-border/80 bg-card text-foreground hover:border-border hover:bg-muted/50'} disabled:cursor-not-allowed disabled:opacity-35"
					>
						<Icon class="h-4 w-4 {m.iconClass}" />
						<span>{m.label}</span>
						<kbd class="text-[9px] text-muted-foreground">{m.key}</kbd>
					</button>
				{/each}
			</div>
		</div>

		<!-- Cash Tendered + Quick Denominations -->
		{#if paymentMethod === 'CASH'}
			<div class="space-y-2.5">
				<label for="pos-cash-tendered" class="block text-xs font-semibold text-foreground">
					Cash Received
				</label>
				<input
					id="pos-cash-tendered"
					bind:this={cashInputEl}
					type="number"
					min="0"
					step="0.01"
					bind:value={cashTendered}
					placeholder={total.toFixed(2)}
					class="glass-input num-mono h-12 w-full rounded-xl px-4 text-lg font-bold text-foreground"
				/>
				<div class="flex flex-wrap gap-1.5">
					{#each quickAmounts as amt, idx (amt)}
						<button
							type="button"
							onclick={() => (cashTendered = amt.toFixed(2))}
							class="rounded-lg border border-border/80 bg-muted/40 px-2.5 py-1.5 font-mono text-xs font-semibold text-foreground transition hover:border-primary/40 hover:bg-primary/10 hover:text-primary"
						>
							{idx === 0 ? 'Exact' : formatCurrency(amt)}
						</button>
					{/each}
				</div>
				{#if cashInsufficient}
					<p class="text-xs font-medium text-destructive" role="alert">
						Cash received is short by {formatCurrency(Math.abs(changeDue))}.
					</p>
				{/if}
			</div>
		{:else if paymentMethod === 'CREDIT'}
			<div class="space-y-2 rounded-xl border border-border/70 bg-muted/25 p-3">
				{#if !selectedCustomer}
					<p class="text-xs font-medium text-destructive">
						Attach a customer (<kbd class="pos-kbd">F3</kbd>) before completing a Credit sale.
					</p>
				{:else}
					<div class="text-xs text-muted-foreground">
						Charging to <strong class="text-foreground"
							>{selectedCustomer.FirstName || selectedCustomer.Username}</strong
						>
					</div>
					<div class="space-y-1">
						<span class="block text-[11px] font-medium text-muted-foreground">
							Payment due date (optional)
						</span>
						<DateInput bind:value={dueDate} min={todayIso()} placeholder="YYYY-MM-DD" />
					</div>
				{/if}
			</div>
		{:else if paymentMethod === 'ADVANCE'}
			<div class="rounded-xl border border-border/70 bg-muted/25 p-3 text-xs">
				{#if !selectedCustomer}
					<p class="font-medium text-destructive">Attach a customer to use Advance balance.</p>
				{:else}
					<div class="flex items-center justify-between">
						<span class="text-muted-foreground">Available Customer Advance</span>
						<span class="num-mono font-semibold text-foreground">
							{formatCurrency(customerAdvance)}
						</span>
					</div>
					{#if total > customerAdvance + 0.001}
						<p class="mt-1.5 font-medium text-destructive">
							Advance balance is lower than total due. Use Split payment instead.
						</p>
					{/if}
				{/if}
			</div>
		{:else if paymentMethod === 'SPLIT'}
			<div class="space-y-2 rounded-xl border border-border/70 bg-muted/25 p-3">
				<div class="flex items-center justify-between text-xs">
					<span class="font-semibold text-foreground">Split Tender Legs</span>
					<span class="num-mono {Math.abs(splitRemaining) <= 0.005 ? 'text-success' : 'text-warning'}">
						Remaining: {formatCurrency(splitRemaining)}
					</span>
				</div>
				{#each splitPayments as leg, i (i)}
					<div class="grid grid-cols-[1fr_110px_auto] items-center gap-2">
						<select
							bind:value={leg.method}
							class="h-9 rounded-lg border border-border bg-card px-2 text-xs font-medium"
							aria-label={`Split payment leg ${i + 1} method`}
						>
							<option value="cash">Cash</option>
							<option value="card">Card</option>
							<option value="bkash">bKash</option>
							<option value="bank">Bank</option>
							<option value="credit">Credit</option>
							<option value="advance">Advance</option>
						</select>
						<input
							type="number"
							min="0"
							step="0.01"
							bind:value={leg.amount}
							aria-label={`Split payment leg ${i + 1} amount`}
							class="glass-input num-mono h-9 rounded-lg px-2 text-right text-xs font-semibold"
						/>
						<button
							type="button"
							disabled={splitPayments.length <= 1}
							onclick={() => (splitPayments = splitPayments.filter((_, idx) => idx !== i))}
							aria-label="Remove split leg"
							class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground hover:bg-muted hover:text-destructive disabled:opacity-30"
						>
							<X class="h-3.5 w-3.5" />
						</button>
					</div>
				{/each}
				<div class="flex items-center justify-between pt-1">
					<button
						type="button"
						onclick={() => addSplitLeg('cash', Math.max(0, splitRemaining))}
						class="text-xs font-semibold text-primary hover:underline"
					>
						+ Add payment leg
					</button>
					{#if !splitValidation.ok}
						<span class="text-[11px] font-medium text-destructive">{splitValidation.reason}</span>
					{/if}
				</div>
			</div>
		{/if}

		<!-- Optional Loyalty Redemption (online + customer has points) -->
		{#if isOnline && selectedCustomer?.loyalty?.Points && selectedCustomer.loyalty.Points > 0}
			<div class="flex items-center justify-between gap-3 rounded-xl border border-border/70 bg-muted/20 px-3 py-2 text-xs">
				<label for="pos-redeem-pts" class="font-medium text-muted-foreground">
					Redeem Points (avail: <strong class="text-foreground">{selectedCustomer.loyalty.Points}</strong>)
				</label>
				<input
					id="pos-redeem-pts"
					type="number"
					min="0"
					max={selectedCustomer.loyalty.Points}
					bind:value={pointsToRedeem}
					class="glass-input num-mono h-8 w-24 rounded-lg px-2 text-right text-xs font-semibold"
				/>
			</div>
		{/if}

		<!-- Compact Breakdown -->
		<div class="flex items-center justify-between border-t border-border/60 pt-2.5 text-xs text-muted-foreground">
			<span>Subtotal {formatCurrency(subtotal)}</span>
			{#if discount > 0}
				<span class="text-success">Discount −{formatCurrency(discount)}</span>
			{/if}
			<span>Tax {formatCurrency(tax)}</span>
		</div>
	</div>

	<div class="flex items-center justify-end gap-2 border-t border-border/70 bg-muted/25 px-5 py-3.5">
		<button
			type="button"
			onclick={() => (open = false)}
			class="h-10 rounded-xl border border-border bg-card px-4 text-xs font-semibold text-foreground transition hover:bg-muted"
		>
			Cancel <kbd class="pos-kbd ml-1">Esc</kbd>
		</button>
		<button
			type="button"
			disabled={!canSubmit}
			onclick={() => void submitOrder()}
			class="btn-soothe inline-flex h-10 items-center gap-2 px-5 text-sm font-semibold disabled:opacity-45"
		>
			{#if isProcessing}
				<Loader2 class="h-4 w-4 animate-spin" />
				Processing…
			{:else}
				<Check class="h-4 w-4" />
				Confirm &amp; Print
				<kbd class="ml-1 rounded bg-primary-foreground/20 px-1.5 py-0.5 text-[10px]">Enter</kbd>
			{/if}
		</button>
	</div>
</dialog>

<style>
	.pos-native-dialog {
		margin: auto;
	}
	.pos-native-dialog:modal {
		overscroll-behavior: contain;
	}
	.pos-native-dialog::backdrop {
		background: hsl(222 47% 11% / 0.42);
		backdrop-filter: blur(4px);
		overflow: hidden;
		overscroll-behavior: contain;
	}
	.pos-kbd {
		display: inline-flex;
		align-items: center;
		border-radius: 0.3rem;
		border: 1px solid hsl(var(--border));
		background: hsl(var(--muted));
		padding: 0.05rem 0.35rem;
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: 0.65rem;
		font-weight: 600;
		color: hsl(var(--foreground));
	}
</style>
