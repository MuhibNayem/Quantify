<script lang="ts">
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import BrandPanel from '$lib/components/auth/BrandPanel.svelte';
	import FormPanel from '$lib/components/auth/FormPanel.svelte';
	import {
		authCard,
		authCta,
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
	import { toast } from 'svelte-sonner';
	import { fade } from 'svelte/transition';
	import { ArrowLeft, KeyRound, Loader2, Mail, ShieldCheck } from 'lucide-svelte';
	import { t } from '$lib/i18n';

	let email = $state('');
	let submitting = $state(false);
	let sent = $state(false);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (submitting) return;
		if (!email.includes('@')) {
			toast.error('Enter a valid email address');
			return;
		}
		submitting = true;
		try {
			await api.post('/auth/forgot-password', { email });
			sent = true;
		} catch (error: any) {
			toast.error('Could not send the reset link', {
				description: error.response?.data?.error || error.message
			});
		} finally {
			submitting = false;
		}
	}
</script>

<svelte:head><title>Reset password — Quantify</title></svelte:head>

<div class="flex min-h-screen w-full">
	<BrandPanel
		title="Recover access, quietly."
		subtitle="A single secure link gets you back to your workspace without exposing your data."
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

			{#if sent}
				<header data-animate="fade-up">
					<span class={authOverline}>Account recovery</span>
					<h1 class={authTitle}>{$t('auth.forgot.successTitle')}</h1>
					<p class={authSub}>{$t('auth.forgot.successBody')}</p>
				</header>

				<div class="{authCard} mt-8 p-6 sm:p-7">
					<div class="flex items-start gap-3 text-sm text-muted-foreground">
						<Mail class="mt-0.5 h-4 w-4 shrink-0 text-primary" />
						<p>
							The link is single-use and expires in 15 minutes. Check your spam folder if it
							does not arrive.
						</p>
					</div>
					<a href="/login" class="{authLink} mt-6 inline-flex items-center gap-2 text-sm">
						<ArrowLeft class="h-4 w-4" />
						{$t('auth.forgot.back')}
					</a>
				</div>
			{:else}
				<header data-animate="fade-up">
					<span class={authOverline}>Account recovery</span>
					<h1 class={authTitle}>{$t('auth.forgot.title')}</h1>
					<p class={authSub}>{$t('auth.forgot.subtitle')}</p>
				</header>

				<div class="{authCard} mt-8 p-6 sm:p-7" data-animate="fade-up" style="animation-delay: 120ms">
					<form onsubmit={submit} class="space-y-5">
						<div class="space-y-1.5">
							<Label for="email" class={authLabel}>{$t('auth.forgot.email')}</Label>
							<div class="relative">
								<Mail class={authIcon} />
								<Input
									id="email"
									type="email"
									autocomplete="email"
									placeholder={$t('auth.forgot.emailPlaceholder')}
									bind:value={email}
									class={authInput}
									required
								/>
							</div>
						</div>

						<Button type="submit" class="{authCta} group" disabled={submitting}>
							{#if submitting}
								<Loader2 class="h-4 w-4 animate-spin" />
								{$t('auth.forgot.submitting')}
							{:else}
								<KeyRound class="h-4 w-4" />
								{$t('auth.forgot.submit')}
							{/if}
						</Button>
					</form>
				</div>

				<p class="mt-6 text-center text-sm text-muted-foreground">
					<a href="/login" class={authLink}>{$t('auth.forgot.back')}</a>
				</p>
			{/if}
		</div>
	</FormPanel>
</div>
