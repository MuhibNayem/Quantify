<!-- client/src/routes/login/+page.svelte -->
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
		authTitle,
		authTrustLine
	} from '$lib/components/auth/styles';
	import api from '$lib/api';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import { auth } from '$lib/stores/auth';
	import { onMount } from 'svelte';
	import { fade } from 'svelte/transition';
	import { superForm } from 'sveltekit-superforms';
	import { zod4 } from 'sveltekit-superforms/adapters';
	import { loginSchema } from '$lib/schemas/auth';
	import { t } from '$lib/i18n';
	import { ArrowRight, KeyRound, Loader2, Lock, User } from 'lucide-svelte';
	import BrandMark from '$lib/components/ui/BrandMark.svelte';

	function returnTo() {
		if (typeof window === 'undefined') return '/';
		const target = new URLSearchParams(window.location.search).get('returnTo');
		return target && target.startsWith('/') && !target.startsWith('//') ? target : '/';
	}

	let codeRequired = $state(false);

	const { form, errors, enhance, submitting } = superForm(
		{ username: '', password: '', otp: '' },
		{
			validators: zod4(loginSchema),
			onSubmit: async ({ cancel }) => {
				cancel();
				const data = $form;
				if (!data.username.trim() || !data.password) {
					toast.error('Username and password are required');
					return;
				}
				try {
					const response = await api.post('/auth/login', {
						identifier: data.username,
						password: data.password,
						otp: data.otp || undefined
					});

					if (response.data?.mfaRequired && response.data?.twoStep) {
						codeRequired = true;
						toast.info('Enter the 6-digit code from your authenticator app.');
						return;
					}

					if (response.data?.mfaRequired) {
						sessionStorage.setItem('quantify_mfa_challenge', response.data.challenge);
						sessionStorage.setItem('quantify_return_to', returnTo());
						goto('/mfa');
						return;
					}

					const { user, permissions } = response.data;
					if (response.data?.mfaSetupRequired) {
						sessionStorage.setItem('quantify_mfa_setup_required', '1');
						sessionStorage.setItem('quantify_return_to', returnTo());
					}
					auth.login(user, permissions || []);
					toast.success($t('auth.login.success'), {
						description: $t('auth.login.successDesc')
					});
					if (response.data?.mfaSetupRequired) {
						goto('/mfa/setup');
						return;
					}
					goto(returnTo());
				} catch (error: any) {
					const errorMessage = error.response?.data?.error || error.message || 'Login failed';
					toast.error($t('auth.login.failed'), {
						description: errorMessage
					});
				}
			}
		}
	);

	onMount(() => {
		const params = new URLSearchParams(window.location.search);
		if (params.get('verified') === '1') {
			toast.success('Email verified. Sign in with your new password.');
		} else if (params.get('reset') === '1') {
			toast.success('Password updated. Sign in with your new password.');
		}
		auth.subscribe((state) => {
			if (state.isAuthenticated && sessionStorage.getItem('quantify_mfa_setup_required') !== '1') {
				goto(returnTo());
			}
		})();
	});
</script>

<div class="flex min-h-screen w-full">
	<BrandPanel title={$t('auth.login.heroTitle')} subtitle={$t('auth.login.heroSubtitle')} />

	<FormPanel maxWidth="max-w-sm">
		<div in:fade={{ duration: 400 }}>
			<!-- Mobile brand -->
			<div class="mb-10 flex items-center gap-3 lg:hidden">
				<BrandMark size={40} class="rounded-[11px] shadow-sm" />
				<span class="font-display text-xl font-semibold tracking-tight text-foreground">
					Quantify
				</span>
			</div>

			<header data-animate="fade-up">
				<span class={authOverline}>{$t('auth.login.title')}</span>
				<h2 class={authTitle}>
					<span class="text-gradient-hero">{$t('auth.login.heroTitle')}</span>
				</h2>
				<p class={authSub}>{$t('auth.login.subtitle')}</p>
			</header>

			<div class="{authCard} mt-8 p-6 sm:p-7" data-animate="fade-up" style="animation-delay: 120ms">
				<form method="POST" use:enhance class="space-y-5">
					<div class="space-y-1.5">
						<Label for="username" class={authLabel}>
							{$t('auth.login.identifier')}
						</Label>
						<div class="relative">
							<User class={authIcon} />
							<Input
								id="username"
								type="text"
								placeholder={$t('auth.login.identifierPlaceholder')}
								bind:value={$form.username}
								class={authInput}
							/>
						</div>
						{#if $errors.username}
							<p class={authError}>{$errors.username}</p>
						{/if}
					</div>

					<div class="space-y-1.5">
						<div class="flex items-center justify-between">
							<Label for="password" class={authLabel}>
								{$t('auth.login.password')}
							</Label>
							<a href="/forgot-password" class="{authLink} text-xs"
								>{$t('auth.login.forgotPassword')}</a
							>
						</div>
						<div class="relative">
							<Lock class={authIcon} />
							<Input
								id="password"
								type="password"
								placeholder="••••••••"
								bind:value={$form.password}
								class={authInput}
							/>
						</div>
						{#if $errors.password}
							<p class={authError}>{$errors.password}</p>
						{/if}
					</div>

					{#if codeRequired}
						<div class="space-y-1.5">
							<Label for="otp" class={authLabel}>Authenticator code</Label>
							<div class="relative">
								<KeyRound class={authIcon} />
								<Input
									id="otp"
									type="text"
									inputmode="numeric"
									autocomplete="one-time-code"
									maxlength={6}
									placeholder="000000"
									bind:value={$form.otp}
									class="{authInput} num-mono tracking-[0.18em]"
								/>
							</div>
							<p class="text-xs text-muted-foreground">
								Keycloak verifies the code registered to this account.
							</p>
						</div>
					{/if}

					<div class="pt-1">
						<Button type="submit" class="{authCta} group" disabled={$submitting}>
							{#if $submitting}
								<Loader2 class="h-4 w-4 animate-spin" />
								{$t('auth.login.submitting')}
							{:else}
								{$t('auth.login.submit')}
								<ArrowRight
									class="h-4 w-4 transition-transform duration-200 group-hover:translate-x-0.5"
								/>
							{/if}
						</Button>

						<p class={authTrustLine}>
							<KeyRound class="h-3 w-3" />
							{$t('auth.login.securedBy')}
						</p>
					</div>
				</form>
			</div>

			<p
				class="mt-6 text-center text-sm text-muted-foreground"
				data-animate="fade-up"
				style="animation-delay: 220ms"
			>
				{$t('auth.login.noAccount')}{' '}
				<a href="/register" class={authLink}>{$t('auth.login.register')}</a>
			</p>
		</div>
	</FormPanel>
</div>
