<script lang="ts">
	import BrandPanel from '$lib/components/auth/BrandPanel.svelte';
	import FormPanel from '$lib/components/auth/FormPanel.svelte';
	import { authCard, authMobileTile, authOverline, authSub, authTitle } from '$lib/components/auth/styles';
	import { ArrowLeft, Mail, ShieldCheck } from 'lucide-svelte';
	import { fade } from 'svelte/transition';
	import { t } from '$lib/i18n';
</script>

<svelte:head><title>Reset password — Quantify</title></svelte:head>

<div class="flex min-h-screen w-full">
	<BrandPanel
		title="A fresh key, made for you."
		subtitle="Your password is chosen on the secure Keycloak page opened by your email link."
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
				<span class={authOverline}>Account recovery</span>
				<h1 class={authTitle}>Use your email link</h1>
				<p class={authSub}>
					Password reset links are issued by Keycloak and expire after 15 minutes.
				</p>
			</header>

			<div class="{authCard} mt-8 p-6 sm:p-7">
				<div class="flex items-start gap-3 text-sm text-muted-foreground">
					<Mail class="mt-0.5 h-4 w-4 shrink-0 text-primary" />
					<p>
						Open the link from your inbox to verify your address and choose a new password.
						Quantify never receives or stores that password.
					</p>
				</div>
				<a href="/forgot-password" class="mt-4 inline-flex text-sm text-primary hover:underline">
					Request another link
				</a>
				<a href="/login" class="mt-6 flex items-center gap-2 text-sm text-muted-foreground hover:text-foreground">
					<ArrowLeft class="h-4 w-4" />
					{$t('auth.reset.back')}
				</a>
			</div>
		</div>
	</FormPanel>
</div>
