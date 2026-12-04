<script lang="ts">
	import { tick } from 'svelte';
	import { Clock, RotateCcw, Trash2, X } from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';

	export interface HeldCartSnapshot {
		id: string;
		label: string;
		heldAt: string;
		itemCount: number;
		total: number;
		customerName?: string;
		payload: unknown;
	}

	type Props = {
		open: boolean;
		heldCarts: HeldCartSnapshot[];
		onRecall: (id: string) => void;
		onDelete: (id: string) => void;
		onClose: () => void;
	};

	let {
		open = $bindable(false),
		heldCarts,
		onRecall,
		onDelete,
		onClose
	}: Props = $props();

	let dialogEl = $state<HTMLDialogElement | null>(null);
	let selectedIdx = $state(0);

	$effect(() => {
		if (!dialogEl) return;
		if (open && !dialogEl.open) {
			selectedIdx = 0;
			dialogEl.showModal();
			void tick().then(() => dialogEl?.focus());
		} else if (!open && dialogEl.open) {
			dialogEl.close();
		}
	});

	function handleNativeClose() {
		if (open) {
			open = false;
			onClose();
		}
	}

	function handleKeydown(e: KeyboardEvent) {
		if (heldCarts.length === 0) return;
		if (e.key === 'ArrowDown') {
			e.preventDefault();
			selectedIdx = (selectedIdx + 1) % heldCarts.length;
		} else if (e.key === 'ArrowUp') {
			e.preventDefault();
			selectedIdx = (selectedIdx - 1 + heldCarts.length) % heldCarts.length;
		} else if (e.key === 'Enter') {
			e.preventDefault();
			const target = heldCarts[selectedIdx];
			if (target) {
				onRecall(target.id);
				open = false;
			}
		} else if (e.key === 'Delete' || e.key === 'Backspace') {
			e.preventDefault();
			const target = heldCarts[selectedIdx];
			if (target) {
				onDelete(target.id);
				selectedIdx = Math.max(0, Math.min(selectedIdx, heldCarts.length - 2));
			}
		}
	}
</script>

<dialog
	bind:this={dialogEl}
	tabindex="-1"
	onclose={handleNativeClose}
	onkeydown={handleKeydown}
	aria-labelledby="pos-held-title"
	class="pos-native-dialog w-full max-w-md rounded-2xl border border-border/80 bg-card p-0 text-foreground shadow-2xl outline-none"
>
	<div class="flex items-center justify-between border-b border-border/70 px-5 py-4">
		<div>
			<h1 id="pos-held-title" class="text-base font-semibold text-foreground">
				Held / Parked Sales ({heldCarts.length})
			</h1>
			<p class="mt-0.5 text-xs text-muted-foreground">
				Use <kbd class="font-mono font-semibold">↑↓</kbd> to select,
				<kbd class="font-mono font-semibold">Enter</kbd> to recall
			</p>
		</div>
		<button
			type="button"
			onclick={() => (open = false)}
			aria-label="Close held sales dialog"
			class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground hover:bg-muted hover:text-foreground"
		>
			<X class="h-4 w-4" />
		</button>
	</div>

	<div class="max-h-96 space-y-2 overflow-y-auto p-4">
		{#if heldCarts.length === 0}
			<div class="py-10 text-center">
				<Clock class="mx-auto h-7 w-7 text-muted-foreground/60" />
				<p class="mt-2 text-sm font-medium text-foreground">No parked sales</p>
				<p class="mt-0.5 text-xs text-muted-foreground">
					Press <kbd class="font-mono font-semibold">F6</kbd> during checkout to park the current
					cart for a customer.
				</p>
			</div>
		{:else}
			{#each heldCarts as entry, idx (entry.id)}
				<div
					class="flex items-center justify-between gap-3 rounded-xl border p-3 transition {idx ===
					selectedIdx
						? 'border-primary bg-primary/8'
						: 'border-border/80 bg-card hover:bg-muted/40'}"
				>
					<button
						type="button"
						onclick={() => {
							onRecall(entry.id);
							open = false;
						}}
						class="min-w-0 flex-1 text-left"
					>
						<div class="flex items-center gap-2">
							<span class="truncate text-sm font-semibold text-foreground">{entry.label}</span>
							<span class="num-mono text-xs font-bold text-primary">
								{formatCurrency(entry.total)}
							</span>
						</div>
						<p class="mt-0.5 text-[11px] text-muted-foreground">
							{entry.itemCount} line{entry.itemCount === 1 ? '' : 's'}
							{#if entry.customerName}
								· {entry.customerName}
							{/if}
							· {new Date(entry.heldAt).toLocaleTimeString()}
						</p>
					</button>
					<div class="flex items-center gap-1">
						<button
							type="button"
							onclick={() => {
								onRecall(entry.id);
								open = false;
							}}
							aria-label={`Recall ${entry.label}`}
							class="inline-flex h-8 items-center gap-1 rounded-lg bg-primary/10 px-2.5 text-xs font-semibold text-primary hover:bg-primary/20"
						>
							<RotateCcw class="h-3.5 w-3.5" />
							Recall
						</button>
						<button
							type="button"
							onclick={() => onDelete(entry.id)}
							aria-label={`Delete ${entry.label}`}
							class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
						>
							<Trash2 class="h-3.5 w-3.5" />
						</button>
					</div>
				</div>
			{/each}
		{/if}
	</div>
</dialog>

<style>
	.pos-native-dialog {
		margin: auto;
	}
	.pos-native-dialog:modal {
		overscroll-behavior: contain;
	}
	.pos-native-dialog::backdrop {
		background: hsl(222 47% 11% / 0.42);
		backdrop-filter: blur(4px);
		overflow: hidden;
		overscroll-behavior: contain;
	}
</style>
