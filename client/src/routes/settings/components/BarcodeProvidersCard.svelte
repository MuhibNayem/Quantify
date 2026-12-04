<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import {
		getLookupProviders,
		updateLookupProviders,
		type BarcodeLookupProvidersResponse
	} from '$lib/catalog/lookup';
	import {
		ArrowDown,
		ArrowUp,
		CheckCircle2,
		Database,
		ExternalLink,
		KeyRound,
		Loader2,
		ShieldCheck,
		Trash2
	} from 'lucide-svelte';

	let { canManage = false }: { canManage?: boolean } = $props();

	let loading = $state(true);
	let saving = $state(false);
	let status = $state<BarcodeLookupProvidersResponse | null>(null);
	let draftKeys = $state<Record<string, string>>({});

	async function load() {
		loading = true;
		try {
			status = await getLookupProviders();
		} catch {
			status = null;
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		void load();
	});

	async function saveKey(providerId: string) {
		const raw = (draftKeys[providerId] ?? '').trim();
		if (!raw) return;
		saving = true;
		try {
			status = await updateLookupProviders({ apiKeys: { [providerId]: raw } });
			draftKeys = { ...draftKeys, [providerId]: '' };
			toast.success('Commercial API key saved & encrypted');
		} catch (e: any) {
			toast.error('Failed to save API key', {
				description: e?.response?.data?.error || 'Could not save provider key.'
			});
		} finally {
			saving = false;
		}
	}

	async function clearKey(providerId: string, name: string) {
		saving = true;
		try {
			status = await updateLookupProviders({ clearKeys: [providerId] });
			toast.success(`Cleared ${name} key from Settings`);
		} catch (e: any) {
			toast.error('Failed to clear API key', {
				description: e?.response?.data?.error || 'Could not clear provider key.'
			});
		} finally {
			saving = false;
		}
	}

	async function movePriority(idx: number, dir: -1 | 1) {
		if (!status) return;
		const order = [...status.priorityOrder];
		const target = idx + dir;
		if (target < 0 || target >= order.length) return;
		[order[idx], order[target]] = [order[target], order[idx]];
		saving = true;
		try {
			status = await updateLookupProviders({ priorityOrder: order });
			toast.success('Updated commercial lookup priority');
		} catch (e: any) {
			toast.error('Failed to update order', { description: e?.response?.data?.error });
		} finally {
			saving = false;
		}
	}
</script>

<div class="space-y-4 border-t border-border/70 px-5 py-4 sm:px-6">
	<div class="flex flex-wrap items-start justify-between gap-3">
		<div class="space-y-0.5">
			<p class="flex items-center gap-1.5 text-sm font-semibold text-foreground">
				<KeyRound class="h-4 w-4 text-primary" />
				Commercial API Fallback Tier
			</p>
			<p class="text-xs text-muted-foreground">
				Free public databases (Open Food / Beauty / Products / Pet Food Facts, UPCitemdb) always run first.
				Configured paid providers only run on a miss, in order below — and every match is cached permanently in PostgreSQL so you never pay twice for the same barcode.
			</p>
		</div>

		{#if status}
			<div class="flex items-center gap-2 rounded-lg border border-emerald-500/25 bg-emerald-500/8 px-3 py-1.5 text-xs">
				<Database class="h-3.5 w-3.5 text-emerald-600" />
				<span class="font-medium text-foreground">
					<strong class="num-mono">{status.cacheStats.cachedProducts.toLocaleString()}</strong> cached permanently
				</span>
				{#if status.cacheStats.savedExternalCalls > 0}
					<span class="text-muted-foreground">·</span>
					<span class="text-emerald-700 dark:text-emerald-300">
						<strong class="num-mono">{status.cacheStats.savedExternalCalls.toLocaleString()}</strong> repeat calls saved
					</span>
				{/if}
			</div>
		{/if}
	</div>

	{#if loading}
		<div class="flex items-center gap-2 py-4 text-xs text-muted-foreground">
			<Loader2 class="h-4 w-4 animate-spin text-primary" /> Loading commercial providers…
		</div>
	{:else if status}
		<div class="space-y-2.5">
			{#each status.providers as prov, idx (prov.id)}
				<div class="rounded-xl border border-border/80 bg-muted/25 p-3.5 transition-colors hover:border-border">
					<div class="flex flex-wrap items-start justify-between gap-2">
						<div class="min-w-0 flex-1 space-y-1">
							<div class="flex flex-wrap items-center gap-2">
								<span class="inline-flex h-5 w-5 items-center justify-center rounded-md bg-primary/10 font-mono text-[11px] font-bold text-primary">
									{idx + 1}
								</span>
								<span class="text-sm font-semibold text-foreground">{prov.name}</span>
								{#if prov.configured}
									<span class="inline-flex items-center gap-1 rounded-full bg-emerald-500/12 px-2 py-0.5 text-[11px] font-semibold text-emerald-700 dark:text-emerald-300">
										<CheckCircle2 class="h-3 w-3" />
										{prov.source === 'settings' ? 'Saved in Settings' : `From ${prov.envVar}`}
										{#if prov.keyHint}<span class="font-mono opacity-80">({prov.keyHint})</span>{/if}
									</span>
								{:else}
									<span class="rounded-full bg-muted px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
										Not configured
									</span>
								{/if}
							</div>
							<p class="text-xs text-muted-foreground">{prov.description}</p>
							<p class="font-mono text-[11px] text-muted-foreground">
								Env fallback: <code class="rounded bg-muted px-1 py-0.5 text-foreground">{prov.envVar}</code>
								·
								<a href={prov.docsUrl} target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-0.5 font-sans font-medium text-primary hover:underline">
									API docs <ExternalLink class="h-2.5 w-2.5" />
								</a>
							</p>
						</div>

						{#if canManage}
							<div class="flex items-center gap-1">
								<Button
									type="button"
									size="icon"
									variant="ghost"
									class="h-7 w-7"
									disabled={saving || idx === 0}
									onclick={() => movePriority(idx, -1)}
									aria-label={`Move ${prov.name} up`}
									title="Higher priority"
								>
									<ArrowUp class="h-3.5 w-3.5" />
								</Button>
								<Button
									type="button"
									size="icon"
									variant="ghost"
									class="h-7 w-7"
									disabled={saving || idx === status.providers.length - 1}
									onclick={() => movePriority(idx, 1)}
									aria-label={`Move ${prov.name} down`}
									title="Lower priority"
								>
									<ArrowDown class="h-3.5 w-3.5" />
								</Button>
							</div>
						{/if}
					</div>

					{#if canManage}
						<div class="mt-3 flex flex-wrap items-center gap-2">
							<Input
								type="password"
								autocomplete="new-password"
								class="glass-input h-9 min-w-[220px] flex-1 font-mono text-xs"
								placeholder={prov.configured ? `Replace ${prov.name} API key…` : `Paste ${prov.name} API key…`}
								value={draftKeys[prov.id] ?? ''}
								oninput={(e) => (draftKeys = { ...draftKeys, [prov.id]: e.currentTarget.value })}
								disabled={saving || !status.encryptionReady}
							/>
							<Button
								type="button"
								size="sm"
								class="btn-soothe h-9 px-3.5 text-xs font-semibold"
								disabled={saving || !(draftKeys[prov.id] ?? '').trim() || !status.encryptionReady}
								onclick={() => saveKey(prov.id)}
							>
								{#if saving}<Loader2 class="mr-1 h-3.5 w-3.5 animate-spin" />{/if}
								Save key
							</Button>
							{#if prov.source === 'settings'}
								<Button
									type="button"
									size="sm"
									variant="ghost"
									class="h-9 px-2.5 text-xs text-danger hover:bg-danger/10 hover:text-danger"
									disabled={saving}
									onclick={() => clearKey(prov.id, prov.name)}
								>
									<Trash2 class="mr-1 h-3.5 w-3.5" /> Remove
								</Button>
							{/if}
						</div>
					{/if}
				</div>
			{/each}
		</div>

		<p class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
			<ShieldCheck class="h-3.5 w-3.5 text-emerald-600" />
			API keys entered here are encrypted at rest with AES-GCM before storing in PostgreSQL and are never returned to the browser.
		</p>
	{/if}
</div>
