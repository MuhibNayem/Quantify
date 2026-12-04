<script lang="ts">
	import { Keyboard, X } from 'lucide-svelte';

	type Props = {
		open: boolean;
		onClose: () => void;
	};

	let { open = $bindable(false), onClose }: Props = $props();

	let dialogEl = $state<HTMLDialogElement | null>(null);

	$effect(() => {
		if (!dialogEl) return;
		if (open && !dialogEl.open) {
			dialogEl.showModal();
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

	const groups = [
		{
			title: '1. Scan & Catalog Zone',
			items: [
				{ keys: 'F2 / /', desc: 'Focus Scan / Search Omnibox' },
				{ keys: '5*SKU', desc: 'Quantity multiplier (e.g. 2.5*wire)' },
				{ keys: '↑ / ↓', desc: 'Move through catalog list' },
				{ keys: 'Enter', desc: 'Add item (or jump to Pay when empty)' },
				{ keys: 'Tab / →', desc: 'Jump into Active Cart zone' },
				{ keys: '+ / -', desc: 'Adjust active cart qty (when search empty)' }
			]
		},
		{
			title: '2. Active Cart Zone (Tab / F8 / Alt+C)',
			items: [
				{ keys: '↑ / ↓', desc: 'Select cart line (Alt+↑/↓ from anywhere)' },
				{ keys: '+ / -', desc: 'Increment / decrement line quantity' },
				{ keys: 'Q / 0–9', desc: 'Type exact qty (e.g. 250 cm or 2.5 m)' },
				{ keys: 'U / Alt+U', desc: 'Cycle selling unit (coil / m / cm / mm)' },
				{ keys: 'P / Alt+P', desc: 'Bargain / override unit price' },
				{ keys: 'Del', desc: 'Remove selected line · F6 Hold · F7 Recall' }
			]
		},
		{
			title: '3. Customer, Discount & Payment',
			items: [
				{ keys: 'F3 / Alt+K', desc: 'Search & attach customer (Shift+F3 detach)' },
				{ keys: 'F4 / Alt+O', desc: 'Inline order discount (% toggles type)' },
				{ keys: 'Alt + 1–7', desc: 'Cash · Card · bKash · Bank · Credit · Adv · Split' },
				{ keys: 'F10 / Alt+T', desc: 'Focus Payment / Cash Tender input' },
				{ keys: 'Ctrl/⌘+↵', desc: 'Complete sale immediately (or F12 Exact Cash)' },
				{ keys: 'Alt + D', desc: 'Cash drawer · F9 Clear · Esc Back to Scan' }
			]
		}
	];
</script>

<dialog
	bind:this={dialogEl}
	onclose={handleNativeClose}
	aria-labelledby="pos-shortcuts-title"
	class="pos-native-dialog w-full max-w-2xl rounded-2xl border border-border/80 bg-card p-0 text-foreground shadow-2xl"
>
	<div class="flex items-center justify-between border-b border-border/70 px-5 py-4">
		<div class="flex items-center gap-2.5">
			<span class="inline-flex h-8 w-8 items-center justify-center rounded-lg bg-primary/10 text-primary">
				<Keyboard class="h-4 w-4" />
			</span>
			<div>
				<h1 id="pos-shortcuts-title" class="text-base font-semibold text-foreground">
					Keyboard-Only POS Shortcuts
				</h1>
				<p class="text-xs text-muted-foreground">Operate the entire checkout lane without a mouse</p>
			</div>
		</div>
		<button
			type="button"
			autofocus
			onclick={() => (open = false)}
			aria-label="Close keyboard shortcuts"
			class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground hover:bg-muted hover:text-foreground"
		>
			<X class="h-4 w-4" />
		</button>
	</div>

	<div class="grid gap-4 p-5 sm:grid-cols-3">
		{#each groups as group (group.title)}
			<div class="space-y-2">
				<h2 class="text-[11px] font-bold tracking-wider text-muted-foreground uppercase">
					{group.title}
				</h2>
				<div class="space-y-1.5">
					{#each group.items as item (item.keys)}
						<div class="flex items-start justify-between gap-2 rounded-lg bg-muted/35 px-2.5 py-1.5 text-xs">
							<span class="text-foreground/90">{item.desc}</span>
							<kbd
								class="shrink-0 rounded border border-border bg-card px-1.5 py-0.5 font-mono text-[10px] font-semibold text-foreground"
							>
								{item.keys}
							</kbd>
						</div>
					{/each}
				</div>
			</div>
		{/each}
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
