<script lang="ts">
	import {
		productHref,
		resolveProductLabel,
		type ProductLinkInput,
		type ProductTab
	} from '$lib/products/links';
	import { cn } from '$lib/utils';

	interface Props {
		product?: ProductLinkInput;
		id?: number | string | null;
		sku?: string | null;
		name?: string | null;
		tab?: ProductTab;
		alertId?: number | null;
		showSku?: boolean;
		skuBelow?: boolean;
		stopPropagation?: boolean;
		class?: string;
		title?: string;
	}

	let {
		product = null,
		id = null,
		sku = null,
		name = null,
		tab = 'overview',
		alertId = null,
		showSku = false,
		skuBelow = false,
		stopPropagation = true,
		class: className = '',
		title
	}: Props = $props();

	const merged = $derived<ProductLinkInput>({
		...(product ?? {}),
		...(id != null ? { ID: Number(id) } : {}),
		...(sku ? { SKU: sku } : {}),
		...(name ? { Name: name } : {})
	});

	const href = $derived(productHref(merged, { tab, alertId, fallbackId: id }));
	const label = $derived(resolveProductLabel(merged, name, id));
	const displaySku = $derived(sku ?? product?.SKU ?? product?.sku ?? product?.ProductSKU ?? '');
</script>

<a
	{href}
	title={title ?? `${label}${tab === 'stock' ? ' — Stock & batches' : tab === 'performance' ? ' — Sales performance' : ''}`}
	onclick={(e) => {
		if (stopPropagation) e.stopPropagation();
	}}
	class={cn(
		'group/plink inline-flex max-w-full min-w-0 text-left transition-colors',
		skuBelow ? 'flex-col items-start gap-0.5' : 'items-baseline gap-1.5',
		className
	)}
>
	<span
		class="truncate font-medium text-foreground transition-colors group-hover/plink:text-primary group-hover/plink:underline"
	>
		{label}
	</span>
	{#if showSku && displaySku}
		<span class="num-mono shrink-0 text-[11px] font-normal text-muted-foreground">
			{displaySku}
		</span>
	{/if}
</a>
