<script lang="ts">
	import { Popover } from 'bits-ui';
	import { Boxes, Check, Hash, ShieldCheck, X } from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';
	import type { SellableBatches } from '$lib/api/commerce';
	import { formatWarrantyPeriod, previewBatchPrice } from '$lib/api/commerce';

	interface Props {
		productName: string;
		baseQty: number;
		baseUnitSymbol?: string;
		info?: SellableBatches;
		batchId?: number;
		serialTracking?: string;
		warrantyDays?: number;
		serials?: string[];
		onSelectBatch: (batchId: number | undefined) => void;
		onSerialsChange: (serials: string[]) => void;
	}

	let {
		productName,
		baseQty,
		baseUnitSymbol = 'ea',
		info,
		batchId,
		serialTracking = 'none',
		warrantyDays = 0,
		serials = [],
		onSelectBatch,
		onSerialsChange
	}: Props = $props();

	let batchOpen = $state(false);
	let serialOpen = $state(false);
	let serialDraft = $state('');
	let serialError = $state('');

	const batches = $derived(info?.batches ?? []);
	const pinned = $derived(batches.find((b) => b.id === batchId));
	const preview = $derived(
		info ? previewBatchPrice(batches, baseQty, info.catalogPrice, batchId ?? null) : null
	);
	const multiBatch = $derived((preview?.pieces.length ?? 0) > 1);
	const showBatch = $derived(batches.length > 0);
	const serialsNeeded = $derived(serialTracking === 'required' ? Math.round(baseQty) : 0);
	const showSerial = $derived(serialTracking === 'required' || serialTracking === 'optional');
	const serialsMissing = $derived(serialsNeeded > 0 && serials.length < serialsNeeded);

	function fmtDate(v?: string | null) {
		if (!v) return 'No expiry';
		return new Date(v).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: '2-digit' });
	}
	function daysLeft(v?: string | null): number | null {
		if (!v) return null;
		return Math.ceil((new Date(v).getTime() - Date.now()) / 86400000);
	}

	function addSerial() {
		const parts = serialDraft
			.split(/[\s,;]+/)
			.map((s) => s.trim())
			.filter(Boolean);
		if (parts.length === 0) return;
		const next = [...serials];
		for (const p of parts) {
			if (next.some((s) => s.toUpperCase() === p.toUpperCase())) {
				serialError = `${p} is already on this line`;
				continue;
			}
			if (serialTracking === 'required' && next.length >= serialsNeeded) {
				serialError = `Only ${serialsNeeded} serial(s) needed for this quantity`;
				break;
			}
			next.push(p);
			serialError = '';
		}
		serialDraft = '';
		onSerialsChange(next);
	}
	function removeSerial(s: string) {
		onSerialsChange(serials.filter((x) => x !== s));
	}
</script>

{#if showBatch}
	<Popover.Root bind:open={batchOpen}>
		<Popover.Trigger
			tabindex={-1}
			onclick={(e: MouseEvent) => e.stopPropagation()}
			class="inline-flex h-[22px] items-center gap-1 rounded-md px-1.5 text-[10px] font-medium transition {pinned
				? 'bg-sky-500/14 text-sky-700 ring-1 ring-inset ring-sky-500/25 dark:text-sky-300'
				: preview?.usesBatchPrice
					? 'bg-teal-500/12 text-teal-700 dark:text-teal-300'
					: 'text-muted-foreground hover:bg-muted hover:text-foreground'}"
			title="Choose which batch to sell from"
			aria-label={`Batch for ${productName}`}
		>
			<Boxes class="h-2.5 w-2.5" aria-hidden="true" />
			{#if pinned}
				{pinned.batchNumber}
			{:else if multiBatch}
				{preview?.pieces.length} batches
			{:else}
				{preview?.pieces[0]?.batch.batchNumber ?? 'Auto'}
			{/if}
		</Popover.Trigger>
		<Popover.Portal>
			<Popover.Content
				align="start"
				sideOffset={6}
				class="z-[90] w-[22rem] rounded-xl border border-border bg-popover p-2 text-popover-foreground shadow-xl"
			>
				<div class="flex items-center justify-between px-1.5 pb-2">
					<div>
						<p class="text-xs font-semibold">Sell from batch</p>
						<p class="text-[11px] text-muted-foreground">
							{info?.costingMethod === 'fefo'
								? 'Auto = earliest expiry first'
								: 'Auto = oldest stock first'}{info?.pricingMode === 'batch'
								? ' · each batch keeps its own price'
								: ' · catalog price'}
						</p>
					</div>
				</div>
				<div class="max-h-72 space-y-1 overflow-y-auto">
					<button
						type="button"
						class="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs hover:bg-muted {batchId
							? ''
							: 'bg-muted/70'}"
						onclick={() => {
							onSelectBatch(undefined);
							batchOpen = false;
						}}
					>
						<span class="flex h-4 w-4 items-center justify-center">{#if !batchId}<Check class="h-3.5 w-3.5 text-primary" />{/if}</span>
						<span class="flex-1">
							<span class="font-medium">Automatic</span>
							{#if preview && multiBatch}
								<span class="block text-[11px] text-muted-foreground">
									Splits across {preview.pieces.map((p) => `${p.qty} from ${p.batch.batchNumber}`).join(', ')}
								</span>
							{/if}
						</span>
						{#if preview && info?.pricingMode === 'batch'}
							<span class="num-mono text-[11px] font-semibold">{formatCurrency(preview.unitPrice)}/{baseUnitSymbol}</span>
						{/if}
					</button>
					{#each batches as b (b.id)}
						{@const d = daysLeft(b.expiryDate)}
						{@const short = b.quantity < baseQty}
						<button
							type="button"
							disabled={short}
							class="flex w-full items-start gap-2 rounded-lg px-2 py-1.5 text-left text-xs hover:bg-muted disabled:cursor-not-allowed disabled:opacity-45 {batchId ===
							b.id
								? 'bg-sky-500/10'
								: ''}"
							onclick={() => {
								onSelectBatch(b.id);
								batchOpen = false;
							}}
							title={short ? `Only ${b.quantity} ${baseUnitSymbol} left in this batch` : ''}
						>
							<span class="mt-0.5 flex h-4 w-4 items-center justify-center">{#if batchId === b.id}<Check class="h-3.5 w-3.5 text-sky-600" />{/if}</span>
							<span class="min-w-0 flex-1">
								<span class="flex items-center gap-1.5">
									<span class="font-mono font-medium">{b.batchNumber}</span>
									{#if b.hasOwnPrice}
										<span class="rounded bg-teal-500/12 px-1 text-[9px] font-semibold text-teal-700 dark:text-teal-300">own price</span>
									{/if}
								</span>
								<span class="block text-[11px] text-muted-foreground">
									{b.quantity} {baseUnitSymbol} left · {b.location || 'Store'} ·
									<span class={d !== null && d <= 30 ? (d < 0 ? 'text-destructive' : 'text-amber-600') : ''}>
										{fmtDate(b.expiryDate)}{d !== null ? (d < 0 ? ' (expired)' : ` (${d}d)`) : ''}
									</span>
								</span>
							</span>
							<span class="text-right">
								<span class="num-mono block font-semibold">{formatCurrency(b.sellingPrice)}</span>
								{#if b.mrp}
									<span class="num-mono block text-[10px] text-muted-foreground">MRP {formatCurrency(b.mrp)}</span>
								{/if}
							</span>
						</button>
					{/each}
				</div>
			</Popover.Content>
		</Popover.Portal>
	</Popover.Root>
{/if}

{#if showSerial}
	<Popover.Root bind:open={serialOpen}>
		<Popover.Trigger
			tabindex={-1}
			onclick={(e: MouseEvent) => e.stopPropagation()}
			class="inline-flex h-[22px] items-center gap-1 rounded-md px-1.5 text-[10px] font-medium transition {serialsMissing
				? 'bg-destructive/12 text-destructive ring-1 ring-inset ring-destructive/25'
				: serials.length > 0
					? 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'
					: 'text-muted-foreground hover:bg-muted hover:text-foreground'}"
			title="Serial / IMEI numbers"
			aria-label={`Serial numbers for ${productName}`}
		>
			<Hash class="h-2.5 w-2.5" aria-hidden="true" />
			{serialsNeeded > 0 ? `${serials.length}/${serialsNeeded}` : serials.length || 'Serial'}
		</Popover.Trigger>
		<Popover.Portal>
			<Popover.Content
				align="start"
				sideOffset={6}
				class="z-[90] w-80 rounded-xl border border-border bg-popover p-3 text-popover-foreground shadow-xl"
			>
				<p class="text-xs font-semibold">Serial / IMEI numbers</p>
				<p class="mb-2 text-[11px] text-muted-foreground">
					{serialTracking === 'required'
						? `Scan one per unit (${serialsNeeded} needed).`
						: 'Optional — scan if the customer wants it on the warranty.'}
					{#if warrantyDays > 0}
						<span class="inline-flex items-center gap-0.5 text-emerald-700 dark:text-emerald-300">
							<ShieldCheck class="h-3 w-3" />{formatWarrantyPeriod(warrantyDays)} warranty
						</span>
					{/if}
				</p>
				<form
					class="flex gap-1.5"
					onsubmit={(e) => {
						e.preventDefault();
						addSerial();
					}}
				>
					<!-- svelte-ignore a11y_autofocus -->
					<input
						autofocus
						bind:value={serialDraft}
						onkeydown={(e) => e.stopPropagation()}
						placeholder="Scan or type, Enter to add"
						class="h-8 flex-1 rounded-md border border-input bg-background px-2 font-mono text-xs outline-none focus:ring-2 focus:ring-ring"
						aria-label="Serial number"
					/>
					<button type="submit" class="h-8 rounded-md bg-primary px-2.5 text-xs font-medium text-primary-foreground">Add</button>
				</form>
				{#if serialError}<p class="mt-1 text-[11px] text-destructive">{serialError}</p>{/if}
				{#if serials.length > 0}
					<ul class="mt-2 max-h-40 space-y-1 overflow-y-auto">
						{#each serials as s (s)}
							<li class="flex items-center justify-between rounded-md bg-muted/60 px-2 py-1 font-mono text-[11px]">
								{s}
								<button type="button" class="text-muted-foreground hover:text-destructive" onclick={() => removeSerial(s)} aria-label={`Remove ${s}`}>
									<X class="h-3 w-3" />
								</button>
							</li>
						{/each}
					</ul>
				{/if}
			</Popover.Content>
		</Popover.Portal>
	</Popover.Root>
{/if}
