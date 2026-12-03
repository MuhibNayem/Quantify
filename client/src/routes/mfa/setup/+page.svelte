<script lang="ts">
	import { onMount } from 'svelte';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import api from '$lib/api';
	import { toast } from 'svelte-sonner';
	import { fly } from 'svelte/transition';
	import { ArrowLeft, Check, Copy, KeyRound, Loader2, ShieldCheck, ShieldOff } from 'lucide-svelte';
	import { goto } from '$app/navigation';

	let loading = $state(true);
	let enabled = $state(false);
	let starting = $state(false);
	let enabling = $state(false);
	let disabling = $state(false);
	let code = $state('');
	let disableCode = $state('');
	let disablePassword = $state('');
	let setup = $state<{ secret: string; otpauthUrl: string; qrCode: string } | null>(null);

	async function loadStatus() {
		loading = true;
		try {
			const { data } = await api.get('/auth/mfa/status');
			enabled = Boolean(data.enabled);
		} catch (error: any) {
			toast.error('Could not load your security settings', {
				description: error.response?.data?.error || error.message
			});
		} finally {
			loading = false;
		}
	}

	onMount(loadStatus);

	async function startSetup() {
		starting = true;
		try {
			const { data } = await api.post('/auth/mfa/setup', {});
			setup = data;
		} catch (error: any) {
			toast.error('Could not start authenticator setup', {
				description: error.response?.data?.error || error.message
			});
		} finally {
			starting = false;
		}
	}

	async function enable() {
		if (code.trim().length < 6) return;
		enabling = true;
		try {
			const { data } = await api.post('/auth/mfa/enable', { code: code.trim() });
			enabled = true;
			setup = null;
			code = '';
			toast.success('Two-step verification enabled');
			const target = sessionStorage.getItem('quantify_return_to');
			sessionStorage.removeItem('quantify_return_to');
			sessionStorage.removeItem('quantify_mfa_setup_required');
			if (target && target.startsWith('/') && !target.startsWith('//')) {
				goto(target);
			}
		} catch (error: any) {
			toast.error('Could not enable two-step verification', {
				description: error.response?.data?.error || error.message
			});
		} finally {
			enabling = false;
		}
	}

	async function disable() {
		if (disableCode.trim().length < 6) return;
		disabling = true;
		try {
			await api.post('/auth/mfa/disable', { code: disableCode.trim(), password: disablePassword });
			enabled = false;
			disableCode = '';
			toast.success('Two-step verification disabled');
		} catch (error: any) {
			toast.error('Could not disable two-step verification', {
				description: error.response?.data?.error || error.message
			});
		} finally {
			disabling = false;
		}
	}

	async function copy(value: string) {
		try {
			await navigator.clipboard.writeText(value);
			toast.success('Copied');
		} catch {
			toast.error('Could not copy');
		}
	}
</script>

<svelte:head><title>Two-step verification — Quantify</title></svelte:head>

<div class="mx-auto max-w-2xl space-y-5 pb-16">
	<div class="flex items-center justify-between gap-4">
		<div>
			<p class="text-label">Security</p>
			<h1 class="page-title">Two-step verification</h1>
			<p class="mt-1 text-sm text-muted-foreground">
				Add an authenticator app as a second factor after your password.
			</p>
		</div>
		<Button variant="outline" onclick={() => goto('/settings')}>
			<ArrowLeft class="h-4 w-4" />
			Settings
		</Button>
	</div>

	{#if loading}
		<div class="panel flex items-center gap-3 p-6 text-sm text-muted-foreground">
			<Loader2 class="h-4 w-4 animate-spin" />
			Loading your security settings…
		</div>
	{:else if enabled}
		<section class="panel" in:fly={{ y: 12, duration: 280 }}>
			<div class="panel-header items-start">
				<div class="flex items-start gap-3">
					<span class="flex h-9 w-9 items-center justify-center rounded-md bg-success/10 text-success">
						<ShieldCheck class="h-4 w-4" />
					</span>
					<div>
						<h2 class="section-title">Two-step verification is on</h2>
						<p class="text-sm text-muted-foreground">
							Your password and authenticator code are both checked by Keycloak.
						</p>
					</div>
				</div>
			</div>
			<div class="panel-body space-y-4">
				<div class="max-w-md space-y-2">
					<Label for="disable-password">Current password</Label>
					<Input id="disable-password" type="password" bind:value={disablePassword} />
					<Label for="disable-code">Authenticator code</Label>
					<Input
						id="disable-code"
						class="num-mono tracking-[0.18em]"
						placeholder="000000"
						bind:value={disableCode}
					/>
					<p class="text-xs text-muted-foreground">
						Disabling removes the second factor immediately. Use a fresh code, not one
						already used to sign in. Keep this code private.
					</p>
				</div>
				<Button variant="destructive" onclick={disable} disabled={disabling || disableCode.length < 6 || !disablePassword}>
					{#if disabling}
						<Loader2 class="h-4 w-4 animate-spin" />
					{:else}
						<ShieldOff class="h-4 w-4" />
					{/if}
					Disable two-step verification
				</Button>
			</div>
		</section>
	{:else if setup}
		<section class="panel" in:fly={{ y: 12, duration: 280 }}>
			<div class="panel-header items-start">
				<div class="flex items-start gap-3">
					<span class="flex h-9 w-9 items-center justify-center rounded-md bg-accent text-accent-foreground">
						<KeyRound class="h-4 w-4" />
					</span>
					<div>
						<h2 class="section-title">Scan this QR code</h2>
						<p class="text-sm text-muted-foreground">
							Use 1Password, Google Authenticator, or any TOTP app. Then enter the 6-digit code.
						</p>
					</div>
				</div>
			</div>
			<div class="panel-body grid gap-6 sm:grid-cols-[220px_minmax(0,1fr)]">
				<div class="flex justify-center rounded-xl border border-border bg-card p-3">
					<img src={setup.qrCode} alt="Authenticator QR code" class="h-48 w-48" />
				</div>
				<div class="space-y-4">
					<div class="space-y-2">
						<Label>Manual setup key</Label>
						<div class="flex items-center gap-2">
							<code class="min-w-0 flex-1 truncate rounded-md border border-border bg-muted/40 px-3 py-2 font-mono text-xs">
								{setup.secret}
							</code>
							<Button variant="outline" size="icon" onclick={() => copy(setup?.secret ?? '')} aria-label="Copy setup key">
								<Copy class="h-4 w-4" />
							</Button>
						</div>
					</div>
					<div class="max-w-xs space-y-2">
						<Label for="enable-code">6-digit code</Label>
						<Input
							id="enable-code"
							class="num-mono tracking-[0.18em]"
							inputmode="numeric"
							maxlength={6}
							placeholder="000000"
							bind:value={code}
						/>
					</div>
					<Button class="btn-soothe" onclick={enable} disabled={enabling || code.length < 6}>
						{#if enabling}
							<Loader2 class="h-4 w-4 animate-spin" />
						{:else}
							<Check class="h-4 w-4" />
						{/if}
						Enable two-step verification
					</Button>
				</div>
			</div>
		</section>
	{:else}
		<section class="panel" in:fly={{ y: 12, duration: 280 }}>
			<div class="panel-header items-start">
				<div class="flex items-start gap-3">
					<span class="flex h-9 w-9 items-center justify-center rounded-md bg-accent text-accent-foreground">
						<ShieldCheck class="h-4 w-4" />
					</span>
					<div>
						<h2 class="section-title">Protect your account</h2>
						<p class="text-sm text-muted-foreground">
							Two-step verification adds a Keycloak-managed authenticator app after your password.
						</p>
					</div>
				</div>
			</div>
			<div class="panel-body">
				<Button class="btn-soothe" onclick={startSetup} disabled={starting}>
					{#if starting}
						<Loader2 class="h-4 w-4 animate-spin" />
					{:else}
						<KeyRound class="h-4 w-4" />
					{/if}
					Set up authenticator app
				</Button>
			</div>
		</section>
	{/if}


</div>
