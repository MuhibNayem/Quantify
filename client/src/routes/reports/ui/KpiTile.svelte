<!-- Headline number with change versus the previous period. -->
<script lang="ts">
	import type { ComponentType } from 'svelte';
	import { ArrowUpRight, ArrowDownRight, Minus } from 'lucide-svelte';

	let {
		label,
		value,
		sub = '',
		current,
		previous,
		icon,
		invert = false,
		loading = false,
		onclick,
		href
	}: {
		label: string;
		value: string;
		sub?: string;
		current?: number;
		previous?: number;
		icon?: ComponentType;
		/** Lower is better (e.g. refunds): flips the colour of the change. */
		invert?: boolean;
		loading?: boolean;
		/** Open the records behind this number. */
		onclick?: () => void;
		href?: string;
	} = $props();
	const interactive = $derived(!!onclick || !!href);

	const change = $derived.by(() => {
		if (current === undefined || previous === undefined) return null;
		if (previous === 0) return current === 0 ? { pct: 0, dir: 0 } : { pct: null, dir: 1 };
		const pct = ((current - previous) / Math.abs(previous)) * 100;
		return { pct, dir: Math.abs(pct) < 0.5 ? 0 : pct > 0 ? 1 : -1 };
	});
	const good = $derived(change ? (invert ? change.dir < 0 : change.dir > 0) : false);
	const bad = $derived(change ? (invert ? change.dir > 0 : change.dir < 0) : false);
</script>

<svelte:element
	this={href ? 'a' : onclick ? 'button' : 'div'}
	{href}
	type={onclick && !href ? 'button' : undefined}
	role={href ? 'link' : onclick ? 'button' : undefined}
	class="kpi panel"
	class:kpi-click={interactive}
	onclick={onclick}
	title={interactive ? `See what makes up ${label.toLowerCase()}` : undefined}
>
	<div class="flex items-center justify-between gap-2">
		<p class="text-xs font-medium text-muted-foreground">{label}</p>
		{#if icon}
			{@const Icon = icon as any}
			<span class="kpi-icon"><Icon class="h-3.5 w-3.5" /></span>
		{/if}
	</div>
	{#if loading}
		<div class="mt-2 h-8 w-2/3 animate-pulse rounded-md bg-muted/70"></div>
		<div class="mt-2 h-4 w-1/2 animate-pulse rounded bg-muted/60"></div>
	{:else}
		<p class="kpi-value num-mono">{value}</p>
		<div class="mt-1 flex min-h-5 flex-wrap items-center gap-x-2 text-xs">
			{#if change}
				<span class="kpi-delta" class:kpi-good={good} class:kpi-bad={bad}>
					{#if change.dir > 0}<ArrowUpRight class="h-3.5 w-3.5" />{:else if change.dir < 0}<ArrowDownRight class="h-3.5 w-3.5" />{:else}<Minus class="h-3.5 w-3.5" />{/if}
					{change.pct === null ? 'New' : `${Math.abs(change.pct).toFixed(change.pct !== null && Math.abs(change.pct) < 10 ? 1 : 0)}%`}
				</span>
				<span class="text-muted-foreground">vs previous period</span>
			{:else if sub}
				<span class="text-muted-foreground">{sub}</span>
			{/if}
		</div>
		{#if change && sub}<p class="mt-0.5 text-xs text-muted-foreground">{sub}</p>{/if}
	{/if}
</svelte:element>

<style>
	.kpi {
		display: block;
		width: 100%;
		min-width: 0;
		padding: 1rem 1.125rem;
		text-align: left;
	}
	.kpi-click {
		cursor: pointer;
		transition: box-shadow 150ms ease-out, transform 150ms ease-out;
	}
	.kpi-click:hover {
		box-shadow:
			var(--shadow-md),
			0 0 0 1px hsl(var(--ring) / 0.35);
		transform: translateY(-1px);
	}
	.kpi-click:focus-visible {
		outline: 2px solid hsl(var(--ring));
		outline-offset: 2px;
	}
	.kpi-icon {
		display: grid;
		place-items: center;
		width: 1.625rem;
		height: 1.625rem;
		border-radius: var(--radius-sm);
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.kpi-value {
		margin-top: 0.375rem;
		font-size: 1.5rem;
		font-weight: 650;
		line-height: 1.15;
		letter-spacing: -0.01em;
		color: hsl(var(--foreground));
		overflow-wrap: anywhere;
	}
	@media (max-width: 640px) {
		.kpi {
			padding: 0.875rem;
		}
		.kpi-value {
			font-size: 1.125rem;
		}
	}
	.kpi-delta {
		display: inline-flex;
		align-items: center;
		gap: 0.125rem;
		padding: 0.0625rem 0.375rem;
		border-radius: 999px;
		font-weight: 600;
		color: hsl(var(--muted-foreground));
		background: hsl(var(--muted));
	}
	.kpi-good {
		color: hsl(var(--success));
		background: hsl(var(--success) / 0.12);
	}
	.kpi-bad {
		color: hsl(var(--destructive));
		background: hsl(var(--destructive) / 0.1);
	}
</style>
