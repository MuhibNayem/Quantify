<!-- Ranked list with proportional bars: the clearest way to compare a handful of items. -->
<script lang="ts">
	type Row = { label: string; value: number; display: string; sub?: string; href?: string; onclick?: () => void; tone?: 'primary' | 'success' | 'warning' | 'danger' };
	let { rows, max }: { rows: Row[]; max?: number } = $props();
	const top = $derived(max ?? Math.max(...rows.map((r) => Math.abs(r.value)), 1));
</script>

<ul class="bl">
	{#each rows as r, i (r.label + i)}
		<li>
			<svelte:element
				this={r.href ? 'a' : r.onclick ? 'button' : 'div'}
				href={r.href}
				type={r.onclick && !r.href ? 'button' : undefined}
				role={r.href ? 'link' : r.onclick ? 'button' : undefined}
				onclick={r.onclick}
				class="bl-row"
				class:bl-click={!!(r.href || r.onclick)}
			>
				<div class="flex items-baseline justify-between gap-3">
					<span class="min-w-0 truncate text-sm font-medium text-foreground">{r.label}</span>
					<span class="num-mono shrink-0 text-sm font-semibold">{r.display}</span>
				</div>
				<div class="bl-track"><div class="bl-bar" data-tone={r.tone ?? 'primary'} style="width:{Math.max(2, (Math.abs(r.value) / top) * 100)}%"></div></div>
				{#if r.sub}<p class="mt-1 truncate text-xs text-muted-foreground">{r.sub}</p>{/if}
			</svelte:element>
		</li>
	{/each}
</ul>

<style>
	.bl {
		display: flex;
		flex-direction: column;
		padding: 0.5rem 0.625rem 0.75rem;
	}
	.bl-row {
		display: block;
		padding: 0.5rem 0.625rem;
		border-radius: var(--radius-md);
	}
	.bl-row {
		width: 100%;
		text-align: left;
	}
	.bl-click {
		cursor: pointer;
	}
	.bl-click:hover {
		background: hsl(var(--muted) / 0.5);
	}
	.bl-track {
		height: 0.375rem;
		margin-top: 0.375rem;
		border-radius: 999px;
		background: hsl(var(--muted));
		overflow: hidden;
	}
	.bl-bar {
		height: 100%;
		border-radius: 999px;
		background: linear-gradient(90deg, hsl(var(--primary) / 0.65), hsl(var(--primary)));
		transition: width 400ms cubic-bezier(0.2, 0.8, 0.2, 1);
	}
	.bl-bar[data-tone='success'] {
		background: hsl(var(--success));
	}
	.bl-bar[data-tone='warning'] {
		background: hsl(var(--warning));
	}
	.bl-bar[data-tone='danger'] {
		background: hsl(var(--destructive));
	}
</style>
