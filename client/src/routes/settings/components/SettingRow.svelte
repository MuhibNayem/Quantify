<!-- One setting: label + plain-language help on the left, control on the right.
     Stacks on narrow screens. `changed` marks an unsaved edit. -->
<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		label,
		help = '',
		forId,
		changed = false,
		wide = false,
		children,
		hint
	}: {
		label: string;
		help?: string;
		forId?: string;
		changed?: boolean;
		/** Give the control more room (text areas, rich controls). */
		wide?: boolean;
		children: Snippet;
		/** Live preview / example shown under the control. */
		hint?: Snippet;
	} = $props();
</script>

<div class="sr" class:sr-wide={wide}>
	<div class="sr-copy">
		<label class="sr-label" for={forId}>
			{label}
			{#if changed}<span class="sr-dot" title="Unsaved change" aria-label="Unsaved change"></span>{/if}
		</label>
		{#if help}<p class="sr-help">{help}</p>{/if}
	</div>
	<div class="sr-control">
		{@render children()}
		{#if hint}<div class="sr-hint">{@render hint()}</div>{/if}
	</div>
</div>

<style>
	.sr {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(0, 1.15fr);
		gap: 2rem;
		align-items: start;
		padding: 1.125rem 1.5rem;
	}
	.sr + :global(.sr) {
		border-top: 1px solid hsl(var(--border) / 0.6);
	}
	.sr-wide {
		grid-template-columns: minmax(0, 0.8fr) minmax(0, 1.6fr);
	}
	.sr-copy {
		padding-top: 0.5rem;
	}
	.sr-label {
		display: inline-flex;
		align-items: center;
		gap: 0.5rem;
		font-size: 0.875rem;
		font-weight: 600;
		color: hsl(var(--foreground));
	}
	.sr-dot {
		width: 0.4375rem;
		height: 0.4375rem;
		border-radius: 999px;
		background: hsl(var(--warning));
		box-shadow: 0 0 0 3px hsl(var(--warning) / 0.18);
	}
	.sr-help {
		margin-top: 0.25rem;
		font-size: 0.8125rem;
		line-height: 1.45;
		color: hsl(var(--muted-foreground));
	}
	.sr-control {
		min-width: 0;
	}
	.sr-hint {
		margin-top: 0.5rem;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}
	@media (max-width: 767px) {
		.sr,
		.sr-wide {
			grid-template-columns: minmax(0, 1fr);
			gap: 0.625rem;
			padding: 1rem 1.125rem;
		}
		.sr-copy {
			padding-top: 0;
		}
	}
</style>
