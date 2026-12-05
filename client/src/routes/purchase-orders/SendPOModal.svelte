<script lang="ts">
	import { untrack } from 'svelte';
	import { purchaseOrdersApi, templatesApi } from '$lib/api/resources';
	import type { PurchaseOrder, RenderedTemplate } from '$lib/types';
	import { poNumber } from '$lib/utils';
	import * as Dialog from '$lib/components/ui/dialog';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { toast } from 'svelte-sonner';
	import {
		Check,
		Copy,
		ExternalLink,
		Loader2,
		Mail,
		Send,
		RefreshCw,
		Link2
	} from 'lucide-svelte';

	let {
		open = $bindable(false),
		po = null,
		onSent
	} = $props<{
		open?: boolean;
		po: PurchaseOrder | null;
		onSent?: () => void;
	}>();

	let toEmail = $state('');
	let subject = $state('');
	let notes = $state('');
	let shareUrl = $state('');
	let preview = $state<RenderedTemplate | null>(null);
	let loadingPreview = $state(false);
	let sending = $state(false);
	let copied = $state(false);
	let lastInitializedPoId = -1;

	const poLabel = $derived(po ? po.PONumber || poNumber(po.ID) : '');

	async function loadPreview(currentPo: PurchaseOrder, opts?: { subject?: string; notes?: string }) {
		loadingPreview = true;
		try {
			const origin = typeof window !== 'undefined' ? window.location.origin : 'http://localhost:3000';
			const rendered = await templatesApi.preview({
				code: 'email_po_supplier',
				po_id: currentPo.ID,
				subject: opts?.subject?.trim() || undefined,
				notes: opts?.notes?.trim() || undefined,
				base_url: origin
			});
			preview = rendered;
			if (!opts?.subject?.trim()) {
				subject = rendered.subject;
			}
			if (rendered.public_url) {
				shareUrl = rendered.public_url;
			}
		} catch (err: any) {
			toast.error('Failed to render email preview', {
				description: err?.response?.data?.error || err?.message
			});
		} finally {
			loadingPreview = false;
		}
	}

	$effect(() => {
		if (!open) {
			lastInitializedPoId = -1;
			return;
		}
		const currentPo = po;
		if (!currentPo || lastInitializedPoId === currentPo.ID) return;
		lastInitializedPoId = currentPo.ID;

		untrack(() => {
			toEmail = currentPo.SentToEmail || currentPo.Supplier?.Email || '';
			notes = currentPo.Notes || '';
			subject = '';
			preview = null;
			shareUrl =
				currentPo.ShareToken && typeof window !== 'undefined'
					? `${window.location.origin}/po/${currentPo.ShareToken}`
					: '';
			void loadPreview(currentPo, { notes: currentPo.Notes || '' });
		});
	});

	async function copyShareLink() {
		if (!po) return;
		try {
			let url = shareUrl;
			if (!url) {
				const res = await purchaseOrdersApi.share(po.ID);
				url = res.share_url;
				shareUrl = url;
			}
			await navigator.clipboard.writeText(url);
			copied = true;
			toast.success('Public supplier link copied to clipboard');
			setTimeout(() => (copied = false), 2000);
		} catch {
			toast.error('Could not copy link');
		}
	}

	async function handleSend(sendEmail: boolean) {
		if (!po) return;
		if (sendEmail && !toEmail.trim()) {
			toast.error('Enter a supplier email address or use "Mark Sent & Copy Link"');
			return;
		}
		sending = true;
		try {
			const origin = typeof window !== 'undefined' ? window.location.origin : 'http://localhost:3000';
			const res = await purchaseOrdersApi.send(po.ID, {
				to_email: toEmail.trim(),
				template_code: 'email_po_supplier',
				subject: subject.trim() || undefined,
				notes: notes.trim() || undefined,
				base_url: origin,
				send_email: sendEmail
			});
			shareUrl = res.share_url;
			if (sendEmail) {
				if (res.email_sent) {
					toast.success(`${poLabel} emailed to ${res.sent_to}`, {
						description: 'Shareable supplier portal link is embedded in the email.'
					});
					open = false;
				} else {
					toast.warning(`${poLabel} marked as Sent, but SMTP delivery returned an error`, {
						description: res.email_error || 'You can still copy and share the public link.'
					});
				}
			} else {
				await navigator.clipboard.writeText(res.share_url).catch(() => {});
				toast.success(`${poLabel} marked as Sent & share link copied`);
				open = false;
			}
			onSent?.();
		} catch (err: any) {
			toast.error('Failed to send Purchase Order', {
				description: err?.response?.data?.error || err?.message
			});
		} finally {
			sending = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex max-h-[90vh] w-[95vw] max-w-4xl flex-col gap-0 overflow-hidden p-0 sm:max-w-4xl">
		{#if po}
			<!-- Header -->
			<div class="border-b border-border/80 px-6 py-4">
				<div class="flex items-center justify-between gap-3 pr-8">
					<div>
						<h2 class="text-base font-semibold text-foreground">
							Send &amp; Share {poLabel}
						</h2>
						<p class="mt-0.5 text-xs text-muted-foreground">
							Email {po.Supplier?.Name || `Supplier #${po.SupplierID}`} or copy the live supplier portal link.
						</p>
					</div>
				</div>
			</div>

			<!-- Body -->
			<div class="grid flex-1 grid-cols-1 gap-0 overflow-y-auto lg:grid-cols-12">
				<!-- Left Controls -->
				<div class="space-y-4 border-b border-border/70 p-6 lg:col-span-5 lg:border-r lg:border-b-0">
					<!-- Public Shareable Link Box -->
					<div class="rounded-xl border border-primary/20 bg-primary/[0.04] p-3.5">
						<div class="flex items-center justify-between gap-2">
							<span class="inline-flex items-center gap-1.5 text-xs font-semibold text-primary">
								<Link2 class="h-3.5 w-3.5" />
								Public Supplier Portal Link
							</span>
							{#if shareUrl}
								<a
									href={shareUrl}
									target="_blank"
									rel="noopener noreferrer"
									class="inline-flex items-center gap-1 text-[11px] font-medium text-primary hover:underline"
								>
									Open
									<ExternalLink class="h-3 w-3" />
								</a>
							{/if}
						</div>
						<div class="mt-2 flex items-center gap-1.5">
							<input
								type="text"
								readonly
								value={shareUrl || 'Generating secure token…'}
								class="min-w-0 flex-1 rounded-lg border border-border/80 bg-card px-2.5 py-1.5 font-mono text-[11px] text-foreground outline-none"
							/>
							<Button
								type="button"
								size="sm"
								variant="outline"
								onclick={copyShareLink}
								class="h-8 shrink-0 gap-1 px-2.5 text-xs"
							>
								{#if copied}
									<Check class="h-3.5 w-3.5 text-emerald-600" />
									Copied
								{:else}
									<Copy class="h-3.5 w-3.5" />
									Copy
								{/if}
							</Button>
						</div>
					</div>

					<div class="space-y-1.5">
						<Label for="send-po-email">Recipient Email</Label>
						<div class="relative">
							<Mail class="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
							<Input
								id="send-po-email"
								type="email"
								bind:value={toEmail}
								placeholder="supplier@company.com"
								class="pl-9"
							/>
						</div>
					</div>

					<div class="space-y-1.5">
						<Label for="send-po-subject">Email Subject</Label>
						<Input
							id="send-po-subject"
							type="text"
							bind:value={subject}
							placeholder="Purchase Order subject"
						/>
					</div>

					<div class="space-y-1.5">
						<Label for="send-po-notes">Note to Supplier (optional)</Label>
						<textarea
							id="send-po-notes"
							rows="3"
							bind:value={notes}
							placeholder="Delivery dock instructions, urgency, or payment reference…"
							class="w-full rounded-lg border border-input bg-background px-3 py-2 text-xs text-foreground outline-none focus-visible:ring-2 focus-visible:ring-primary/30"
						></textarea>
					</div>

					<Button
						type="button"
						variant="outline"
						size="sm"
						onclick={() => loadPreview(po, { subject, notes })}
						disabled={loadingPreview}
						class="w-full gap-1.5 text-xs"
					>
						<RefreshCw class="h-3.5 w-3.5 {loadingPreview ? 'animate-spin' : ''}" />
						Refresh Live Email Preview
					</Button>
				</div>

				<!-- Right Live HTML Email Preview -->
				<div class="flex flex-col bg-muted/35 p-4 lg:col-span-7">
					<div class="mb-2 flex items-center justify-between px-1">
						<span class="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
							Live Email Preview
						</span>
						{#if preview}
							<span class="truncate text-[11px] text-muted-foreground">
								Subject: <strong class="text-foreground">{preview.subject}</strong>
							</span>
						{/if}
					</div>
					<div class="relative min-h-[380px] flex-1 overflow-hidden rounded-xl border border-border/80 bg-white shadow-2xs">
						{#if loadingPreview && !preview}
							<div class="flex h-full items-center justify-center py-20">
								<Loader2 class="h-6 w-6 animate-spin text-primary" />
							</div>
						{:else if preview}
							<iframe
								title="Purchase Order email preview"
								srcdoc={preview.html}
								sandbox="allow-popups allow-popups-to-escape-sandbox"
								class="h-full min-h-[380px] w-full border-0"
							></iframe>
						{/if}
					</div>
				</div>
			</div>

			<!-- Footer -->
			<div class="flex flex-wrap items-center justify-between gap-2 border-t border-border/80 bg-muted/30 px-6 py-3.5">
				<Button
					type="button"
					variant="outline"
					size="sm"
					disabled={sending}
					onclick={() => handleSend(false)}
				>
					<Copy class="mr-1.5 h-3.5 w-3.5" />
					Mark Sent &amp; Copy Link
				</Button>
				<div class="flex items-center gap-2">
					<Button type="button" variant="ghost" size="sm" onclick={() => (open = false)}>
						Cancel
					</Button>
					<Button
						type="button"
						size="sm"
						disabled={sending}
						onclick={() => handleSend(true)}
						class="btn-soothe gap-1.5"
					>
						{#if sending}
							<Loader2 class="h-3.5 w-3.5 animate-spin" />
							Sending email…
						{:else}
							<Send class="h-3.5 w-3.5" />
							Send Email to Supplier
						{/if}
					</Button>
				</div>
			</div>
		{/if}
	</Dialog.Content>
</Dialog.Root>
