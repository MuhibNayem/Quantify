<script lang="ts">
	import { DateInput, todayIso } from '$lib/components/ui/date-input';
	import { Label } from '$lib/components/ui/label';
	import { Button } from '$lib/components/ui/button';
	import Kbd from '$lib/components/ui/kbd.svelte';
	import {
		CreditCard,
		Banknote,
		QrCode,
		Wallet,
		Receipt,
		Check,
		AlertTriangle,
		Landmark,
		Split,
		Plus,
		Trash2
	} from 'lucide-svelte';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency } from '$lib/utils';
	import { t } from '$lib/i18n';

	export type SplitLeg = {
		method: 'cash' | 'card' | 'bkash' | 'bank' | 'credit' | 'advance';
		amount: number;
		reference: string;
	};

	type CustomerLike = {
		ID: number;
		loyalty?: { Points?: number };
	} | null;

	type Props = {
		paymentMethod: string | null;
		selectedCustomer: CustomerLike;
		pointsToRedeem: number;
		dueDate: string;
		totalAmount?: number;
		customerAdvance?: number;
		splitPayments?: SplitLeg[];
		onSelectPayment: (method: string) => void;
	};

	let {
		paymentMethod,
		selectedCustomer,
		pointsToRedeem = $bindable(),
		dueDate = $bindable(),
		totalAmount = 0,
		customerAdvance = 0,
		splitPayments = $bindable<SplitLeg[]>([]),
		onSelectPayment
	}: Props = $props();

	const round2 = (v: number) => Math.round(v * 100) / 100;

	const splitEntered = $derived(
		round2(splitPayments.reduce((acc, leg) => acc + (Number(leg.amount) || 0), 0))
	);
	const splitRemaining = $derived(round2(totalAmount - splitEntered));
	const hasCreditLeg = $derived(
		paymentMethod === 'CREDIT' ||
			(paymentMethod === 'SPLIT' && splitPayments.some((l) => l.method === 'credit' && l.amount > 0))
	);
	const hasAdvanceLeg = $derived(
		paymentMethod === 'ADVANCE' ||
			(paymentMethod === 'SPLIT' && splitPayments.some((l) => l.method === 'advance' && l.amount > 0))
	);
	const splitAdvanceUsed = $derived(
		round2(
			splitPayments
				.filter((l) => l.method === 'advance')
				.reduce((acc, l) => acc + (Number(l.amount) || 0), 0)
		)
	);

	function addSplitLeg(method: SplitLeg['method'] = 'cash', amount = 0) {
		splitPayments = [...splitPayments, { method, amount: Math.max(0, round2(amount)), reference: '' }];
	}

	function removeSplitLeg(index: number) {
		splitPayments = splitPayments.filter((_, i) => i !== index);
	}

	function fillRemainingWith(method: SplitLeg['method']) {
		if (splitRemaining <= 0) return;
		const existingIdx = splitPayments.findIndex((l) => l.method === method);
		if (existingIdx >= 0) {
			const updated = [...splitPayments];
			updated[existingIdx] = {
				...updated[existingIdx],
				amount: round2((Number(updated[existingIdx].amount) || 0) + splitRemaining)
			};
			splitPayments = updated;
			return;
		}
		addSplitLeg(method, splitRemaining);
	}

	const methods = $derived([
		{
			id: 'CASH',
			label: $t('pos.payment.methods.cash'),
			icon: Banknote,
			color: 'text-success',
			sub: $t('pos.payment.sub.physical'),
			shortcut: 'F4'
		},
		{
			id: 'CARD',
			label: $t('pos.payment.methods.card'),
			icon: CreditCard,
			color: 'text-primary',
			sub: $t('pos.payment.sub.terminal'),
			shortcut: 'F5'
		},
		{
			id: 'BKASH',
			label: $t('pos.payment.methods.bkash'),
			icon: QrCode,
			color: 'text-info',
			sub: $t('pos.payment.sub.mobile'),
			shortcut: 'F6'
		},
		{
			id: 'BANK',
			label: 'Bank',
			icon: Landmark,
			color: 'text-primary',
			sub: 'Direct / IBFT',
			shortcut: null
		},
		{
			id: 'CREDIT',
			label: $t('pos.payment.methods.credit'),
			icon: Receipt,
			color: 'text-warning',
			sub: 'Due / Baki (AR)',
			shortcut: null
		},
		{
			id: 'ADVANCE',
			label: 'Advance',
			icon: Wallet,
			color: 'text-success',
			sub: customerAdvance > 0 ? `Avail ${formatCurrency(customerAdvance)}` : 'Store credit',
			shortcut: null
		},
		{
			id: 'SPLIT',
			label: 'Split Pay',
			icon: Split,
			color: 'text-info',
			sub: 'Cash + Credit / bKash',
			shortcut: null
		}
	]);
</script>

<div class="panel overflow-hidden" data-animate="fade-up" style="animation-delay:200ms">
	<div class="panel-header">
		<div>
			<h3 class="section-title">{$t('pos.payment.title')}</h3>
			<p class="mt-0.5 text-xs text-muted-foreground">
				{$t('pos.payment.description')}
			</p>
		</div>
	</div>
	<div class="p-4">
		<div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
			{#each methods as method (method.id)}
				<button
					type="button"
					onclick={() => onSelectPayment(method.id)}
					class={`group relative flex flex-col items-center justify-center gap-2 rounded-lg border p-3 transition-all duration-200 ${
						paymentMethod === method.id
							? 'border-primary/45 bg-accent shadow-xs'
							: 'border-border bg-card hover:border-primary/35 hover:bg-muted/60'
					}`}
				>
					{#if paymentMethod === method.id}
						<div
							class="absolute top-2 right-2 rounded-full bg-primary p-0.5 text-primary-foreground"
						>
							<Check class="h-3 w-3" />
						</div>
					{/if}

					{#if method.shortcut}
						<Kbd class="absolute top-1.5 left-1.5 border-border bg-card text-muted-foreground">
							{method.shortcut}
						</Kbd>
					{/if}

					<div
						class={`rounded-lg p-2.5 transition-colors ${
							paymentMethod === method.id
								? 'bg-primary text-primary-foreground'
								: 'bg-muted ' + method.color
						}`}
					>
						<svelte:component this={method.icon} class="h-5 w-5" />
					</div>

					<div class="text-center">
						<span
							class={`block text-xs font-semibold ${
								paymentMethod === method.id ? 'text-accent-foreground' : 'text-foreground'
							}`}
						>
							{method.label}
						</span>
						<span
							class={`block text-[0.65rem] ${
								paymentMethod === method.id ? 'text-accent-foreground/70' : 'text-muted-foreground'
							}`}
						>
							{method.sub}
						</span>
					</div>
				</button>
			{/each}
		</div>

		<!-- Split Payment Builder -->
		{#if paymentMethod === 'SPLIT'}
			<div class="mt-4 space-y-3 border-t border-border/80 pt-4">
				<div class="flex flex-wrap items-center justify-between gap-2 text-xs">
					<span class="font-semibold text-foreground">Split Payment Breakdown</span>
					<div class="flex items-center gap-2">
						<span class="num-mono text-muted-foreground">
							Order: <strong>{formatCurrency(totalAmount)}</strong>
						</span>
						<span
							class="num-mono font-semibold {Math.abs(splitRemaining) < 0.005
								? 'text-success'
								: 'text-warning'}"
						>
							Remaining: {formatCurrency(splitRemaining)}
						</span>
					</div>
				</div>

				<div class="space-y-2">
					{#each splitPayments as leg, idx (idx)}
						<div class="grid grid-cols-12 items-center gap-2">
							<select
								bind:value={leg.method}
								class="glass-input col-span-4 h-9 rounded-lg px-2 text-xs"
							>
								<option value="cash">Cash</option>
								<option value="bkash">bKash</option>
								<option value="card">Card</option>
								<option value="bank">Bank</option>
								<option value="credit">Credit (Baki)</option>
								<option value="advance">Advance ({formatCurrency(customerAdvance)})</option>
							</select>
							<input
								type="number"
								step="0.01"
								min="0"
								bind:value={leg.amount}
								placeholder="Amount"
								class="glass-input num-mono col-span-4 h-9 rounded-lg px-2 text-right text-xs"
							/>
							<input
								type="text"
								bind:value={leg.reference}
								placeholder="Ref / Txn"
								class="glass-input col-span-3 h-9 rounded-lg px-2 text-xs"
							/>
							<button
								type="button"
								onclick={() => removeSplitLeg(idx)}
								disabled={splitPayments.length <= 1}
								aria-label="Remove payment leg"
								class="col-span-1 flex h-9 items-center justify-center rounded-lg text-muted-foreground hover:text-danger disabled:opacity-40"
							>
								<Trash2 class="h-3.5 w-3.5" />
							</button>
						</div>
					{/each}
				</div>

				<div class="flex flex-wrap items-center gap-2 pt-1">
					<Button variant="outline" size="sm" onclick={() => addSplitLeg('cash', Math.max(0, splitRemaining))} class="h-8 gap-1 text-xs">
						<Plus class="h-3.5 w-3.5" />
						Add Tender
					</Button>
					{#if splitRemaining > 0}
						<Button variant="outline" size="sm" onclick={() => fillRemainingWith('cash')} class="h-8 text-xs">
							Fill Remaining Cash
						</Button>
						<Button variant="outline" size="sm" onclick={() => fillRemainingWith('credit')} class="h-8 text-xs text-warning">
							Put Remaining on Credit (Baki)
						</Button>
					{/if}
				</div>
			</div>
		{/if}

		<!-- Customer validation for credit / advance -->
		{#if hasCreditLeg || hasAdvanceLeg}
			<div class="mt-4 space-y-3 border-t border-border/80 pt-4">
				{#if !selectedCustomer}
					<div
						class="flex items-start gap-2 rounded-lg border border-warning/30 bg-warning/10 px-3 py-2.5 text-xs"
					>
						<AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-warning" />
						<span class="font-medium text-foreground">
							{$t('pos.payment.credit.customer_required')}
						</span>
					</div>
				{:else if hasAdvanceLeg}
					<div class="flex items-center justify-between rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs">
						<span class="text-muted-foreground">Customer Advance Credit Available:</span>
						<span class="num-mono font-semibold text-success">{formatCurrency(customerAdvance)}</span>
					</div>
					{#if (paymentMethod === 'ADVANCE' && totalAmount > customerAdvance) || (paymentMethod === 'SPLIT' && splitAdvanceUsed > customerAdvance)}
						<p class="text-xs font-medium text-danger">
							Advance amount exceeds customer available balance ({formatCurrency(customerAdvance)}).
						</p>
					{/if}
				{/if}

				{#if hasCreditLeg}
					<div class="flex items-center justify-between gap-3">
						<Label class="text-xs font-medium text-muted-foreground">
							{$t('pos.payment.credit.due_date')}
						</Label>
						<DateInput
							bind:value={dueDate}
							class="w-48"
							placeholder="No due date"
							ariaLabel="Credit due date"
							min={todayIso()}
							presets={[{ label: '+7 days', days: 7 }, { label: '+15 days', days: 15 }, { label: '+30 days', days: 30 }]}
						/>
					</div>
				{/if}
			</div>
		{/if}

		<!-- Loyalty Redemption -->
		{#if selectedCustomer && (selectedCustomer.loyalty?.Points ?? 0) > 0}
			{@const loyaltyPoints = selectedCustomer.loyalty?.Points ?? 0}
			<div class="mt-4 border-t border-border/80 pt-4">
				<div class="flex items-center justify-between gap-2">
					<Label class="text-xs font-medium text-muted-foreground"
						>{$t('pos.loyalty.redeem_label')}</Label
					>
					<span class="text-xs font-medium text-success">
						{$t('pos.loyalty.available', {
							points: loyaltyPoints,
							value: formatCurrency(
								loyaltyPoints * ($settings.loyalty_points_redemption_rate || 0.01)
							)
						})}
					</span>
				</div>
				<div class="mt-2 flex items-center gap-3">
					<input
						type="number"
						min="0"
						max={loyaltyPoints}
						bind:value={pointsToRedeem}
						class="glass-input num-mono h-9 w-24 rounded-lg px-2 text-right text-sm"
					/>
					<span class="text-xs text-muted-foreground">{$t('pos.loyalty.points')}</span>

					{#if pointsToRedeem > 0}
						<span class="num-mono ml-auto text-sm font-semibold text-success">
							- {formatCurrency(
								pointsToRedeem * ($settings.loyalty_points_redemption_rate || 0.01)
							)}
						</span>
					{/if}
				</div>
				{#if pointsToRedeem > loyaltyPoints}
					<p class="mt-1 text-[0.65rem] text-danger">{$t('pos.loyalty.error_exceed')}</p>
				{/if}
			</div>
		{/if}
	</div>
</div>
