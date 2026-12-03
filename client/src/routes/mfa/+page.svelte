<script lang="ts">
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import BrandPanel from '$lib/components/auth/BrandPanel.svelte';
	import FormPanel from '$lib/components/auth/FormPanel.svelte';
	import {
		authCard,
		authCta,
		authError,
		authIcon,
		authInput,
		authLabel,
		authLink,
		authMobileTile,
		authOverline,
		authSub,
		authTitle
	} from '$lib/components/auth/styles';
	import api from '$lib/api';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { auth } from '$lib/stores/auth';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { fade } from 'svelte/transition';
	import { ArrowLeft, KeyRound, Loader2, ShieldCheck } from 'lucide-svelte';
	import { t } from '$lib/i18n';

	let challenge = $state('');
	let code = $state('');
	let recoveryMode = $state(false);
	let submitting = $state(false);
	let errorMessage = $state('');

	function returnTo() {
		const target = sessionStorage.getItem('quantify_return_to');
		return target && target.startsWith('/') && !target.startsWith('//') ? target : '/';
	}

	onMount(() => {
		if ($auth.isAuthenticated) {
			goto(returnTo());
			return;
		}
		challenge =
			page.url.searchParams.get('challenge') ??
			sessionStorage.getItem('quantify_mfa_challenge') ??
			'';
		if (!challenge) {
			toast.error($t('auth.mfa.expired'));
			goto('/login');
		}
	});

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (submitting || !challenge) return;
		if (!code.trim()) {
			errorMessage = $t('auth.mfa.invalid');
			return;
		}
		submitting = true;
		errorMessage = '';
		try {
			const response = await api.post('/auth/login/mfa', {
				challenge,
				code: code.trim()
			});
			sessionStorage.removeItem('quantify_mfa_challenge');
			auth.login(response.data.user, response.data.permissions || []);
			toast.success($t('auth.login.success'), {
				description: $t('auth.login.successDesc')
			});
			const target = returnTo();
			sessionStorage.removeItem('quantify_return_to');
			goto(target);
		} catch (error: any) {
			const message = error.response?.data?.error || error.message || $t('auth.mfa.invalid');
			errorMessage = message;
			if (error.response?.status === 401 && message.toLowerCase().includes('expired')) {
				sessionStorage.removeItem('quantify_mfa_challenge');
				setTimeout(() => goto('/login'), 1600);
			}
		} finally {
			submitting = false;
		}
	}
</script>

<svelte:head><title>Two-step verification — Quantify</title></svelte:head>

<div class="flex min-h-screen w-full">
	<BrandPanel
		title="One more quiet check."
		subtitle="Your password was accepted. Confirm the second factor to open your workspace."
	/>

	<FormPanel maxWidth="max-w-sm">
		<div in:fade={{ duration: 400 }}>
			<div class="mb-10 flex items-center gap-3 lg:hidden">
				<div class={authMobileTile}>
					<ShieldCheck class="h-5 w-5 text-white" />
				</div>
				<span class="font-display text-xl font-semibold tracking-tight text-foreground">
					Quantify
				</span>
			</div>

			<header data-animate="fade-up">
				<span class={authOverline}>Two-step verification</span>
				<h1 class={authTitle}>{$t('auth.mfa.title')}</h1>
				<p class={authSub}>
					{recoveryMode
						? 'Enter one of the single-use recovery codes you saved when you enabled two-step verification.'
						: $t('auth.mfa.subtitle')}
				</p>
			</header>

			<div class="{authCard} mt-8 p-6 sm:p-7" data-animate="fade-up" style="animation-delay: 120ms">
				<form onsubmit={submit} class="space-y-5">
					<div class="space-y-1.5">
						<Label for="code" class={authLabel}>
							{recoveryMode ? 'Recovery code' : $t('auth.mfa.code')}
						</Label>
						<div class="relative">
							<KeyRound class={authIcon} />
							<Input
								id="code"
								type="text"
								inputmode={recoveryMode ? 'text' : 'numeric'}
								autocomplete="one-time-code"
								maxlength={recoveryMode ? 10 : 6}
								placeholder={recoveryMode ? 'ABCD234567' : $t('auth.mfa.codePlaceholder')}
								bind:value={code}
								class="{authInput} num-mono tracking-[0.18em]"
								required
							/>
						</div>
						{#if errorMessage}
							<p class={authError} role="alert">{errorMessage}</p>
						{/if}
					</div>

					<Button type="submit" class="{authCta} group" disabled={submitting || code.length < 6}>
						{#if submitting}
							<Loader2 class="h-4 w-4 animate-spin" />
							{$t('auth.mfa.submitting')}
						{:else}
							<ShieldCheck class="h-4 w-4" />
							{$t('auth.mfa.submit')}
						{/if}
					</Button>
				</form>

				<button
					type="button"
					class="{authLink} mt-4 w-full text-center text-sm"
					onclick={() => {
						recoveryMode = !recoveryMode;
						code = '';
						errorMessage = '';
					}}
				>
					{recoveryMode ? $t('auth.mfa.useAuthenticator') : $t('auth.mfa.recovery')}
				</button>
			</div>

			<p class="mt-6 text-center text-sm text-muted-foreground">
				<a href="/login" class="{authLink} inline-flex items-center gap-1.5">
					<ArrowLeft class="h-3.5 w-3.5" />
					{$t('auth.mfa.back')}
				</a>
			</p>
		</div>
	</FormPanel>
</div>
