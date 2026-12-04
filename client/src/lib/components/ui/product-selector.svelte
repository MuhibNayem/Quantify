<script lang="ts">
	import { Check, ChevronsUpDown, Loader2, Search } from 'lucide-svelte';
	import { cn } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import {
		Command,
		CommandEmpty,
		CommandGroup,
		CommandInput,
		CommandItem,
		CommandList
	} from '$lib/components/ui/command';
	import { Popover, PopoverContent, PopoverTrigger } from '$lib/components/ui/popover';
	import { productsApi } from '$lib/api/resources';
	import type { Product } from '$lib/types';
	import { onMount } from 'svelte';

	let {
		value = $bindable(''),
		placeholder = 'Select product...',
		className = '',
		onSelect
	} = $props<{
		value?: string;
		placeholder?: string;
		className?: string;
		onSelect?: (product: Product) => void;
	}>();

	let open = $state(false);
	let products = $state<Product[]>([]);
	let loading = $state(false);
	let selectedProduct = $state<Product | null>(null);
	let searchQuery = $state('');
	let debounceTimer: NodeJS.Timeout;

	async function fetchProducts(search: string = '') {
		loading = true;
		try {
			const res = await productsApi.list(1, 50, search);
			products = res.products || [];
		} catch (e) {
			console.error('Failed to fetch products', e);
			products = [];
		} finally {
			loading = false;
		}
	}

	function handleSearch(val: string) {
		searchQuery = val;
		clearTimeout(debounceTimer);
		debounceTimer = setTimeout(() => {
			fetchProducts(val);
		}, 300);
	}

	// Initial fetch
	onMount(() => {
		fetchProducts();
	});

	// Update selected label when value changes externally
	$effect(() => {
		if (!value) {
			selectedProduct = null;
			return;
		}
		if (String(selectedProduct?.ID) !== String(value)) {
			// If we have a value but no object, we might need to fetch it or find it
			// For now, we rely on the list. If not in list, label might be missing.
			// Ideally we fetch the specific product if missing.
			const found = products.find((p) => String(p.ID) === String(value));
			if (found) selectedProduct = found;
			else if (value) {
				// Fetch single product to get label
				productsApi
					.get(Number(value))
					.then((p) => (selectedProduct = p))
					.catch(() => {});
			}
		}
	});
</script>

<Popover bind:open>
	<PopoverTrigger>
		{#snippet child({ props })}
			<Button
				{...props}
				variant="outline"
				role="combobox"
				aria-expanded={open}
				class={cn('h-12 w-full justify-between rounded-md', className, props.class as string)}
			>
				{#if selectedProduct}
					<span class="truncate">{selectedProduct.Name}</span>
				{:else}
					<span class="text-muted-foreground">{placeholder}</span>
				{/if}
				<ChevronsUpDown class="ml-2 h-4 w-4 shrink-0 opacity-50" />
			</Button>
		{/snippet}
	</PopoverTrigger>
	<PopoverContent
		class="z-50 w-[300px] rounded-lg border border-border bg-card p-0 shadow-lg outline-none"
		align="start"
	>
		<Command shouldFilter={false}>
			<div class="flex items-center border-b border-border px-4 py-2" data-cmdk-input-wrapper="">
				<Search class="mr-2 h-4 w-4 shrink-0 opacity-50" />
				<input
					class="flex h-12 w-full rounded-md bg-transparent py-3 text-base font-medium text-foreground outline-none placeholder:text-muted-foreground disabled:cursor-not-allowed disabled:opacity-50"
					placeholder="Search by name or SKU..."
					value={searchQuery}
					oninput={(e) => handleSearch(e.currentTarget.value)}
				/>
			</div>
			<CommandList>
				{#if loading}
					<div class="text-muted-foreground flex justify-center py-6 text-center text-sm">
						<Loader2 class="mr-2 h-4 w-4 animate-spin" /> Loading...
					</div>
				{:else if products.length === 0}
					<CommandEmpty>No product found.</CommandEmpty>
				{:else}
					<CommandGroup>
						{#each products as product}
							<CommandItem
								value={String(product.ID)}
								onSelect={() => {
									value = String(product.ID);
									selectedProduct = product;
									open = false;
									onSelect?.(product);
								}}
							>
								<Check
									class={cn(
										'mr-2 h-4 w-4 text-primary',
										value === String(product.ID) ? 'opacity-100' : 'opacity-0'
									)}
								/>
								<div class="flex flex-col">
									<span
										class={cn(
											'font-medium',
											value === String(product.ID) ? 'text-primary' : 'text-foreground'
										)}>{product.Name}</span
									>
									<span class="text-xs text-muted-foreground">SKU: {product.SKU}</span>
								</div>
							</CommandItem>
						{/each}
					</CommandGroup>
				{/if}
			</CommandList>
		</Command>
	</PopoverContent>
</Popover>
