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
		const exact = `${pct >= 0 ? '+' : ''}${pct.toFixed(1)}% vs previous period`;
		let label: string;
		if (Math.abs(pct) >= 1000 && previous > 0 && current > 0) {
			const mult = current / previous;
			label = mult >= 100 ? `${Math.round(mult).toLocaleString()}×` : `${mult.toFixed(1)}×`;
		} else {
			label = `${Math.abs(pct).toFixed(Math.abs(pct) < 10 ? 1 : 0)}%`;
		}
		return { pct, label, exact, dir: Math.abs(pct) < 0.5 ? 0 : pct > 0 ? 1 : -1 };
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
		<p class="truncate text-xs font-medium text-muted-foreground">{label}</p>
		{#if icon}
			{@const Icon = icon as any}
			<span class="kpi-icon shrink-0"><Icon class="h-3.5 w-3.5" /></span>
		{/if}
	</div>
	{#if loading}
		<div class="mt-2 h-8 w-2/3 animate-pulse rounded-md bg-muted/70"></div>
		<div class="mt-2 h-4 w-1/2 animate-pulse rounded bg-muted/60"></div>
	{:else}
		<p class="kpi-value" title={value}>{value}</p>
		<div class="mt-1.5 flex min-h-5 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-xs">
			{#if change}
				<span class="kpi-delta" class:kpi-good={good} class:kpi-bad={bad} title={change.exact}>
					{#if change.dir > 0}<ArrowUpRight class="h-3.5 w-3.5" />{:else if change.dir < 0}<ArrowDownRight class="h-3.5 w-3.5" />{:else}<Minus class="h-3.5 w-3.5" />{/if}
					{change.pct === null ? 'New' : change.label}
				</span>
				<span class="whitespace-nowrap text-muted-foreground">vs previous</span>
			{:else if sub}
				<span class="text-muted-foreground">{sub}</span>
			{/if}
		</div>
		{#if change && sub}<p class="mt-0.5 text-xs text-muted-foreground">{sub}</p>{/if}
	{/if}
</svelte:element>

<style>
	.kpi {
		container-type: inline-size;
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
		font-family: var(--font-sans);
		font-variant-numeric: tabular-nums;
		font-size: clamp(1rem, 10cqi, 1.45rem);
		font-weight: 700;
		line-height: 1.18;
		letter-spacing: -0.025em;
		color: hsl(var(--foreground));
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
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
