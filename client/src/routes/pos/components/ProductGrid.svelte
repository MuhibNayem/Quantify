<script lang="ts">
	import { Plus } from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';
	import { t } from '$lib/i18n';

	type Props = {
		products: any[];
		highlightedIndex?: number;
		fetchStatus: string;
		fetchLimit: number;
		getProductPrice: (
			product: any
		) => { price: number; originalPrice: number; discountName?: string };
		getAvailableStock: (product: any) => number;
		onAddToCart: (product: any) => void;
		onHighlight?: (index: number) => void;
		onFilterChange: () => void;
	};

	let {
		products,
		highlightedIndex = 0,
		fetchStatus = $bindable(),
		fetchLimit = $bindable(),
		getProductPrice,
		getAvailableStock,
		onAddToCart,
		onHighlight,
		onFilterChange
	}: Props = $props();

	let rowEls: Record<number, HTMLButtonElement | undefined> = {};

	$effect(() => {
		const el = rowEls[highlightedIndex];
		if (el) {
			el.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
		}
	});
</script>

<div class="flex min-h-0 flex-1 flex-col overflow-hidden">
	<!-- Ultra-Compact Catalog Filter Bar -->
	<div class="flex items-center justify-between gap-2 border-b border-border/70 px-3 py-1.5">
		<div class="inline-flex items-center rounded-md bg-muted/50 p-0.5">
			{#each [
				{ id: 'IN_STOCK', label: 'In Stock' },
				{ id: 'LOW_STOCK', label: 'Low' },
				{ id: '', label: 'All' }
			] as tab (tab.id)}
				<button
					type="button"
					tabindex="-1"
					onclick={() => {
						fetchStatus = tab.id;
						onFilterChange();
					}}
					class="rounded px-2 py-0.5 text-[11px] font-semibold transition {fetchStatus === tab.id
						? 'bg-card text-foreground shadow-2xs'
						: 'text-muted-foreground hover:text-foreground'}"
				>
					{tab.label}
				</button>
			{/each}
		</div>

		<span class="text-[11px] text-muted-foreground">
			<strong class="num-mono text-foreground">{products.length}</strong> SKU{products.length === 1
				? ''
				: 's'}
		</span>
	</div>

	<!-- High-Density Keyboard-First Product List (Zero Wasted Card Whitespace) -->
	<div class="custom-scrollbar min-h-0 flex-1 overflow-y-auto">
		{#if products.length === 0}
			<div class="flex h-full min-h-32 flex-col items-center justify-center px-4 text-center text-xs text-muted-foreground">
				<p class="font-semibold text-foreground">{$t('pos.products.no_results')}</p>
				<p class="mt-0.5 text-[11px]">Try another barcode, SKU, or switch filter to All.</p>
			</div>
		{:else}
			<ul class="divide-y divide-border/50" role="listbox" aria-label="Catalog items">
				{#each products as product, idx (product.ID)}
					{@const { price, originalPrice, discountName } = getProductPrice(product)}
					{@const avail = getAvailableStock(product)}
					{@const isHighlighted = idx === highlightedIndex}
					<li>
						<button
							bind:this={rowEls[idx]}
							type="button"
							tabindex="-1"
							role="option"
							aria-selected={isHighlighted}
							onclick={() => {
								onHighlight?.(idx);
								onAddToCart(product);
							}}
							onmouseenter={() => onHighlight?.(idx)}
							class="group flex w-full items-center gap-2.5 px-3 py-2 text-left transition-colors {isHighlighted
								? 'bg-primary/[0.06] shadow-[inset_3px_0_0_0_hsl(var(--primary))]'
								: 'hover:bg-muted/35'}"
						>
							<!-- Product Name & SKU -->
							<div class="min-w-0 flex-1">
								<div class="flex items-center gap-1.5">
									<span class="truncate text-xs font-semibold text-foreground">
										{product.Name}
									</span>
									{#if discountName}
										<span class="shrink-0 rounded bg-primary/10 px-1 py-0 text-[9px] font-semibold text-primary">
											{discountName}
										</span>
									{/if}
								</div>
								<div class="mt-0.5 flex items-center gap-2 text-[10px] text-muted-foreground">
									{#if product.SKU}
										<span class="num-mono truncate">{product.SKU}</span>
									{/if}
									{#if product.BarcodeUPC && product.BarcodeUPC !== product.SKU}
										<span class="num-mono hidden truncate opacity-70 sm:inline">
											{product.BarcodeUPC}
										</span>
									{/if}
								</div>
							</div>

							<!-- Compact Stock Indicator -->
							<span
								class="inline-flex shrink-0 items-center gap-1 rounded-full px-1.5 py-0.5 font-mono text-[10px] font-semibold whitespace-nowrap {avail >
								10
									? 'bg-emerald-500/10 text-emerald-700'
									: avail > 0
										? 'bg-amber-500/15 text-amber-700'
										: 'bg-destructive/10 text-destructive'}"
								title={`${avail} available in stock`}
							>
								<span
									class="h-1.5 w-1.5 rounded-full {avail > 10
										? 'bg-emerald-500'
										: avail > 0
											? 'bg-amber-500'
											: 'bg-destructive'}"
									aria-hidden="true"
								></span>
								{avail}
							</span>

							<!-- Right-Aligned Price -->
							<div class="shrink-0 text-right">
								{#if price < originalPrice}
									<span class="num-mono block text-xs font-bold text-primary">
										{formatCurrency(price)}
									</span>
									<span class="num-mono block text-[10px] text-muted-foreground line-through">
										{formatCurrency(originalPrice)}
									</span>
								{:else}
									<span class="num-mono text-xs font-bold text-foreground">
										{formatCurrency(price)}
									</span>
								{/if}
							</div>

							<!-- Subtle Add / Enter Cue -->
							<span
								class="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md transition {isHighlighted
									? 'bg-primary text-primary-foreground'
									: 'bg-muted/60 text-muted-foreground group-hover:bg-primary/15 group-hover:text-primary'}"
								aria-hidden="true"
							>
								{#if isHighlighted}
									<span class="font-mono text-[10px] font-bold">↵</span>
								{:else}
									<Plus class="h-3.5 w-3.5" />
								{/if}
							</span>
						</button>
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>
