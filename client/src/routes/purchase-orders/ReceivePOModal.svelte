<script lang="ts">
	import { DateInput } from '$lib/components/ui/date-input';
	import { replenishmentApi, barcodeApi } from '$lib/api/resources';
	import type { PurchaseOrder } from '$lib/types';
	import { poNumber, formatCurrency } from '$lib/utils';
	import * as Dialog from '$lib/components/ui/dialog';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import CameraScanner from '$lib/components/ui/camera-scanner.svelte';
	import { toast } from 'svelte-sonner';
	import { PackageCheck, Camera, Loader2 } from 'lucide-svelte';

	type LineState = {
		purchaseOrderItemId: number;
		productId: number;
		productName: string;
		sku: string;
		unitSymbol: string;
		baseUnitSymbol: string;
		unitFactor: number;
		remainingQty: number;
		receivedQuantity: number;
		batchNumber: string;
		expiryDate: string;
	};

	type Props = {
		open: boolean;
		po: PurchaseOrder | null;
		onreceived: () => void | Promise<void>;
	};

	let { open = $bindable(false), po, onreceived }: Props = $props();

	let lines = $state<LineState[]>([]);
	let inputVatAmount = $state('0');
	let landedCostAmount = $state('0');
	let landedCostMethod = $state<'ap' | 'cash' | 'bank'>('ap');
	let submitting = $state(false);
	let scannerOpen = $state(false);

	$effect(() => {
		if (open && po) {
			lines = (po.PurchaseOrderItems || [])
				.map((item, idx) => {
					const rem = Math.max(0, (item.OrderedQuantity || 0) - (item.ReceivedQuantity || 0));
					const prodAny = item.Product as { BaseUnit?: { Symbol?: string }; BaseUnitSymbol?: string } | undefined;
					const baseSym = prodAny?.BaseUnit?.Symbol || prodAny?.BaseUnitSymbol || 'base';
					const factor = Number((item as { UnitFactor?: number }).UnitFactor || 1) || 1;
					return {
						purchaseOrderItemId: item.ID,
						productId: item.ProductID,
						productName: item.Product?.Name || `Product #${item.ProductID}`,
						sku: item.Product?.SKU || '',
						unitSymbol: item.Unit?.Symbol || baseSym,
						baseUnitSymbol: baseSym,
						unitFactor: factor,
						remainingQty: rem,
						receivedQuantity: rem,
						batchNumber: `PO-${po.ID}-${idx + 1}`,
						expiryDate: ''
					};
				})
				.filter((l) => l.remainingQty > 0);
			inputVatAmount = '0';
			landedCostAmount = '0';
			landedCostMethod = 'ap';
		}
	});

	async function handleScannedCode(code: string) {
		try {
			const resolved = await barcodeApi.resolve(code.trim());
			const match = lines.find((l) => l.productId === resolved.product.ID);
			if (!match) {
				toast.warning(`Scanned product "${resolved.product.Name}" is not open on this PO`);
				return;
			}
			const next = Math.min(match.remainingQty, (Number(match.receivedQuantity) || 0) + 1);
			match.receivedQuantity = next;
			lines = [...lines];
			toast.success(`Scanned ${resolved.product.Name} (${next}/${match.remainingQty})`);
		} catch {
			toast.error(`Code "${code}" did not match any product`);
		}
	}

	async function submitReceive() {
		if (!po) return;
		const validItems = lines.filter((l) => Number(l.receivedQuantity) > 0);
		if (validItems.length === 0) {
			toast.warning('Enter a positive received quantity for at least one item');
			return;
		}
		for (const item of validItems) {
			if (!item.batchNumber.trim()) {
				toast.warning(`Batch number is required for ${item.productName}`);
				return;
			}
			if (Number(item.receivedQuantity) > item.remainingQty + 1e-6) {
				toast.warning(`${item.productName} exceeds remaining quantity (${item.remainingQty})`);
				return;
			}
		}

		submitting = true;
		try {
			await replenishmentApi.receivePO(po.ID, {
				items: validItems.map((l) => ({
					purchaseOrderItemId: l.purchaseOrderItemId,
					receivedQuantity: Number(l.receivedQuantity),
					batchNumber: l.batchNumber.trim(),
					...(l.expiryDate ? { expiryDate: new Date(l.expiryDate).toISOString() } : {})
				})),
				inputVatAmount: Math.max(0, parseFloat(inputVatAmount) || 0),
				landedCostAmount: Math.max(0, parseFloat(landedCostAmount) || 0),
				landedCostMethod
			});
			toast.success(`${poNumber(po.ID)} goods received & posted to inventory/GL`);
			open = false;
			await onreceived();
		} catch (e) {
			const err = e as { response?: { data?: { error?: string } }; message?: string };
			toast.error('Failed to receive PO', {
				description: err?.response?.data?.error || err?.message || 'Request failed'
			});
		} finally {
			submitting = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="max-h-[90vh] overflow-y-auto sm:max-w-[720px]">
		<Dialog.Header>
			<Dialog.Title class="flex items-center justify-between gap-2">
				<span class="flex items-center gap-2">
					<PackageCheck class="h-4 w-4 text-primary" />
					Receive {po ? poNumber(po.ID) : 'Purchase Order'}
				</span>
				<Button
					variant="outline"
					size="sm"
					onclick={() => (scannerOpen = true)}
					class="h-8 gap-1.5 text-xs"
				>
					<Camera class="h-3.5 w-3.5" />
					Scan QR
				</Button>
			</Dialog.Title>
			<Dialog.Description>
				Verify received quantities, assign batch numbers, and optionally record supplier VAT and freight/customs landed cost.
			</Dialog.Description>
		</Dialog.Header>

		{#if lines.length === 0}
			<p class="py-6 text-center text-sm text-muted-foreground">
				All items on this purchase order have already been received.
			</p>
		{:else}
			<div class="space-y-4 py-2">
				<div class="overflow-x-auto">
					<table class="ledger-table">
						<thead>
							<tr>
								<th>Item</th>
								<th class="text-right">Remaining</th>
								<th>Receive Qty</th>
								<th>Batch #</th>
								<th>Expiry</th>
							</tr>
						</thead>
						<tbody>
							{#each lines as line (line.purchaseOrderItemId)}
								<tr>
									<td>
										<div class="font-medium">{line.productName}</div>
										{#if line.sku}
											<div class="num-mono text-xs text-muted-foreground">{line.sku}</div>
										{/if}
									</td>
									<td class="col-num num-mono text-xs">
										<div>{line.remainingQty} {line.unitSymbol}</div>
										{#if line.unitFactor !== 1}
											<div class="text-[10px] text-sky-700">
												+{Math.round((Number(line.receivedQuantity) || 0) * line.unitFactor * 10000) / 10000} {line.baseUnitSymbol}
											</div>
										{/if}
									</td>
									<td class="w-28">
										<Input
											type="number"
											step="any"
											min="0"
											max={line.remainingQty}
											bind:value={line.receivedQuantity}
											class="glass-input num-mono h-8 text-right text-xs"
										/>
									</td>
									<td class="w-36">
										<Input bind:value={line.batchNumber} class="glass-input num-mono h-8 text-xs" />
									</td>
									<td class="w-36">
										<DateInput bind:value={line.expiryDate} size="sm" placeholder="No expiry" ariaLabel="Expiry date" />
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>

				<div class="grid gap-3 rounded-lg border border-border bg-muted/30 p-3 sm:grid-cols-3">
					<div>
						<Label class="text-xs text-muted-foreground">Input VAT (1400)</Label>
						<Input
							type="number"
							step="0.01"
							min="0"
							bind:value={inputVatAmount}
							class="glass-input num-mono mt-1 h-9 text-sm"
						/>
						<p class="mt-0.5 text-[0.65rem] text-muted-foreground">Recoverable supplier VAT ({formatCurrency(parseFloat(inputVatAmount) || 0)})</p>
					</div>
					<div>
						<Label class="text-xs text-muted-foreground">Landed Cost (Freight/Duty)</Label>
						<Input
							type="number"
							step="0.01"
							min="0"
							bind:value={landedCostAmount}
							class="glass-input num-mono mt-1 h-9 text-sm"
						/>
						<p class="mt-0.5 text-[0.65rem] text-muted-foreground">Capitalized pro-rata into unit cost</p>
					</div>
					<div>
						<Label class="text-xs text-muted-foreground">Landed Cost Paid Via</Label>
						<select bind:value={landedCostMethod} class="glass-input mt-1 h-9 w-full px-2 text-xs">
							<option value="ap">Add to Supplier Payable (AP)</option>
							<option value="cash">Paid Cash (1000)</option>
							<option value="bank">Paid Bank (1020)</option>
						</select>
					</div>
				</div>
			</div>
		{/if}

		<Dialog.Footer>
			<Button variant="outline" onclick={() => (open = false)}>Cancel</Button>
			{#if lines.length > 0}
				<Button onclick={submitReceive} disabled={submitting} class="btn-soothe gap-2">
					{#if submitting}
						<Loader2 class="h-4 w-4 animate-spin" />
					{:else}
						<PackageCheck class="h-4 w-4" />
					{/if}
					Confirm Receipt
				</Button>
			{/if}
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<CameraScanner
	bind:open={scannerOpen}
	continuous={true}
	title="Scan Item to Receive"
	onscan={(code) => void handleScannedCode(code)}
/>
