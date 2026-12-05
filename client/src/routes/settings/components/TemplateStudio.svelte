<script lang="ts">
	import { onMount } from 'svelte';
	import api from '$lib/api';
	import { templatesApi, purchaseOrdersApi } from '$lib/api/resources';
	import type { DocumentTemplate, RenderedTemplate, SMTPStatus } from '$lib/types';
	import { poNumber } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { Switch } from '$lib/components/ui/switch';
	import { Select } from '$lib/components/ui/select';
	import { toast } from 'svelte-sonner';
	import {
		Mail,
		FileText,
		Save,
		RotateCcw,
		Send,
		Loader2,
		CheckCircle2,
		AlertTriangle,
		Monitor,
		Smartphone,
		Plus
	} from 'lucide-svelte';

	let { canManage = true } = $props<{ canManage?: boolean }>();

	let templates = $state<DocumentTemplate[]>([]);
	let smtp = $state<SMTPStatus | null>(null);
	let loading = $state(true);
	let activeKind = $state<'email' | 'invoice'>('email');
	let selectedCode = $state<string>('email_po_supplier');

	// Friendly, no-code CRM fields (owner never sees or edits HTML!)
	let editSubject = $state('');
	let editAccent = $state('#4f46e5');
	let editGreeting = $state('');
	let editIntro = $state('');
	let editClosing = $state('');
	let editSignOff = $state('');
	let editCtaLabel = $state('');
	let editConfig = $state<Record<string, any>>({});

	let saving = $state(false);
	let resetting = $state(false);

	// Live preview & real entity selector
	let preview = $state<RenderedTemplate | null>(null);
	let previewLoading = $state(false);
	let previewDevice = $state<'desktop' | 'mobile'>('desktop');
	let samplePOs = $state<Array<{ value: string; label: string }>>([
		{ value: '', label: 'Sample Purchase Order' }
	]);
	let sampleOrders = $state<Array<{ value: string; label: string }>>([
		{ value: '', label: 'Sample Sales Order' }
	]);
	let selectedPOId = $state('');
	let selectedOrderId = $state('');

	// Send live email to a specific recipient
	let testToEmail = $state('');
	let testRecipientName = $state('');
	let sendingEmail = $state(false);

	// Outbound Sender Identity (verified sender email + display name)
	let senderName = $state('');
	let senderEmail = $state('');
	let savingSender = $state(false);

	let previewDebounce: ReturnType<typeof setTimeout> | null = null;

	const BRAND_SWATCHES = [
		{ name: 'Indigo', hex: '#4f46e5' },
		{ name: 'Slate', hex: '#0f172a' },
		{ name: 'Teal', hex: '#0d9488' },
		{ name: 'Emerald', hex: '#059669' },
		{ name: 'Amber', hex: '#d97706' },
		{ name: 'Rose', hex: '#e11d48' }
	];

	const DEFAULT_CRM_FIELDS: Record<
		string,
		{ greeting: string; intro: string; closing: string; signOff: string; ctaLabel?: string }
	> = {
		email_po_supplier: {
			greeting: 'Dear {{supplier_contact}},',
			intro:
				'Please find our purchase order {{po_number}} dated {{order_date}} for {{supplier_name}}. Review the items below and confirm delivery availability using the portal link.',
			closing: 'Thank you for your prompt support. Please reply if any items are backordered.',
			signOff: '{{business_name}}',
			ctaLabel: 'View & Confirm Purchase Order'
		},
		email_customer_invoice: {
			greeting: 'Hello {{customer_name}},',
			intro:
				'Thank you for shopping with {{business_name}}. Here is your receipt and summary for order {{order_number}} placed on {{order_date}}.',
			closing: 'We appreciate your business and look forward to serving you again.',
			signOff: '{{business_name}}'
		},
		email_low_stock: {
			greeting: 'Hello {{recipient_name}},',
			intro:
				'The following items are running low on stock and may need replenishment soon.',
			closing: 'Open Quantify to review inventory levels and issue purchase orders in one click.',
			signOff: '{{business_name}} Inventory Alerts'
		},
		email_daily_report: {
			greeting: 'Hello {{recipient_name}},',
			intro:
				'Here is your daily sales and purchase summary for {{business_name}} on {{report_date}}.',
			closing: 'Open the Reports workspace for product-level margins and full exports.',
			signOff: '{{business_name}}'
		},
		invoice_sales: {
			greeting: '',
			intro:
				'Thank you for your business. Goods sold are covered under our standard store return and warranty policy.',
			closing: '',
			signOff: ''
		},
		invoice_purchase_order: {
			greeting: '',
			intro:
				'Please confirm receipt of this Purchase Order via the portal link and notify us promptly of any backorders or pricing discrepancies.',
			closing: '',
			signOff: ''
		}
	};

	const FRIENDLY_FIELDS: Record<string, Array<{ label: string; token: string }>> = {
		email_po_supplier: [
			{ label: 'PO Number', token: '{{po_number}}' },
			{ label: 'Supplier Name', token: '{{supplier_name}}' },
			{ label: 'Contact Person', token: '{{supplier_contact}}' },
			{ label: 'Order Date', token: '{{order_date}}' },
			{ label: 'Expected Date', token: '{{expected_date}}' },
			{ label: 'Total Amount', token: '{{total_amount}}' },
			{ label: 'Business Name', token: '{{business_name}}' }
		],
		email_customer_invoice: [
			{ label: 'Order Number', token: '{{order_number}}' },
			{ label: 'Customer Name', token: '{{customer_name}}' },
			{ label: 'Order Date', token: '{{order_date}}' },
			{ label: 'Total Paid', token: '{{total_amount}}' },
			{ label: 'Payment Method', token: '{{payment_method}}' },
			{ label: 'Business Name', token: '{{business_name}}' }
		],
		email_low_stock: [
			{ label: 'Recipient Name', token: '{{recipient_name}}' },
			{ label: 'Business Name', token: '{{business_name}}' }
		],
		email_daily_report: [
			{ label: 'Recipient Name', token: '{{recipient_name}}' },
			{ label: 'Report Date', token: '{{report_date}}' },
			{ label: 'Business Name', token: '{{business_name}}' }
		],
		invoice_sales: [
			{ label: 'Business Name', token: '{{business_name}}' },
			{ label: 'Order Number', token: '{{order_number}}' }
		],
		invoice_purchase_order: [
			{ label: 'Business Name', token: '{{business_name}}' },
			{ label: 'PO Number', token: '{{po_number}}' },
			{ label: 'Supplier Name', token: '{{supplier_name}}' }
		]
	};

	const filteredTemplates = $derived(templates.filter((t) => t.kind === activeKind));
	const selectedTemplate = $derived(
		templates.find((t) => t.code === selectedCode) ?? filteredTemplates[0] ?? null
	);
	const activeFields = $derived(
		FRIENDLY_FIELDS[selectedCode] ?? [{ label: 'Business Name', token: '{{business_name}}' }]
	);

	function buildMergedConfig(): Record<string, any> {
		return {
			...editConfig,
			greeting: editGreeting,
			intro: editIntro,
			closing: editClosing,
			signOff: editSignOff,
			ctaLabel: editCtaLabel
		};
	}

	function schedulePreview(code = selectedCode) {
		if (previewDebounce) clearTimeout(previewDebounce);
		previewDebounce = setTimeout(() => {
			void refreshPreview(code);
		}, 260);
	}

	function hydrateDraft(tpl: DocumentTemplate) {
		selectedCode = tpl.code;
		editSubject = tpl.subject || '';
		editAccent = tpl.accent_color || '#4f46e5';
		let parsed: Record<string, any> = {};
		try {
			parsed = tpl.config_json ? JSON.parse(tpl.config_json) : {};
		} catch {
			parsed = {};
		}
		const defaults = DEFAULT_CRM_FIELDS[tpl.code] ?? {
			greeting: '',
			intro: '',
			closing: '',
			signOff: '{{business_name}}'
		};
		editConfig = parsed;
		editGreeting = typeof parsed.greeting === 'string' ? parsed.greeting : defaults.greeting;
		editIntro = typeof parsed.intro === 'string' ? parsed.intro : defaults.intro;
		editClosing = typeof parsed.closing === 'string' ? parsed.closing : defaults.closing;
		editSignOff = typeof parsed.signOff === 'string' ? parsed.signOff : defaults.signOff;
		editCtaLabel =
			typeof parsed.ctaLabel === 'string' ? parsed.ctaLabel : (defaults.ctaLabel ?? '');
		void refreshPreview(tpl.code);
	}

	async function loadAll() {
		loading = true;
		try {
			const [list, smtpInfo] = await Promise.all([
				templatesApi.list(),
				templatesApi.smtpStatus().catch(() => null)
			]);
			templates = list;
			smtp = smtpInfo;
			if (smtpInfo) {
				senderName = smtpInfo.sender_name || '';
				senderEmail = smtpInfo.needs_verified_sender ? '' : smtpInfo.sender || '';
			}
			const first = list.find((t) => t.kind === activeKind) ?? list[0];
			if (first) hydrateDraft(first);

			void purchaseOrdersApi
				.list({ limit: 10 })
				.then((res: any) => {
					const rows = res?.data ?? res?.purchaseOrders ?? (Array.isArray(res) ? res : []);
					samplePOs = [
						{ value: '', label: 'Sample Purchase Order' },
						...rows.map((p: any) => ({
							value: String(p.ID),
							label: `${p.PONumber || poNumber(p.ID)} · ${p.Supplier?.Name || 'Supplier'}`
						}))
					];
				})
				.catch(() => {});

			void api
				.get('/sales/orders', { params: { limit: 10 } })
				.then((resp: any) => {
					const res = resp?.data;
					const rows = res?.orders ?? res?.data ?? (Array.isArray(res) ? res : []);
					sampleOrders = [
						{ value: '', label: 'Sample Sales Order' },
						...rows.map((o: any) => ({
							value: String(o.ID),
							label: `${o.OrderNumber || `ORD-${o.ID}`} · ${o.TotalAmount ?? ''}`
						}))
					];
				})
				.catch(() => {});
		} catch (err: any) {
			toast.error('Failed to load templates', {
				description: err?.response?.data?.error || err?.message
			});
		} finally {
			loading = false;
		}
	}

	async function refreshPreview(code = selectedCode) {
		if (!code) return;
		previewLoading = true;
		try {
			const origin =
				typeof window !== 'undefined' ? window.location.origin : 'http://localhost:3000';
			const mergedCfg = buildMergedConfig();
			preview = await templatesApi.preview({
				code,
				subject: editSubject,
				accent_color: editAccent,
				config_json: JSON.stringify(mergedCfg),
				po_id: selectedPOId ? Number(selectedPOId) : undefined,
				order_id: selectedOrderId ? Number(selectedOrderId) : undefined,
				recipient_name: testRecipientName.trim() || undefined,
				base_url: origin
			});
		} catch (err: any) {
			toast.error('Preview failed', { description: err?.response?.data?.error || err?.message });
		} finally {
			previewLoading = false;
		}
	}

	async function handleSave() {
		if (!selectedTemplate || !canManage) return;
		saving = true;
		try {
			const mergedCfg = buildMergedConfig();
			const updated = await templatesApi.update(selectedTemplate.code, {
				subject: editSubject,
				accent_color: editAccent,
				config_json: JSON.stringify(mergedCfg)
			});
			templates = templates.map((t) => (t.code === updated.code ? updated : t));
			toast.success(`Saved "${updated.name}"`);
			await refreshPreview(updated.code);
		} catch (err: any) {
			toast.error('Could not save template', {
				description: err?.response?.data?.error || err?.message
			});
		} finally {
			saving = false;
		}
	}

	async function handleReset() {
		if (!selectedTemplate || !canManage) return;
		resetting = true;
		try {
			const restored = await templatesApi.reset(selectedTemplate.code);
			templates = templates.map((t) => (t.code === restored.code ? restored : t));
			hydrateDraft(restored);
			toast.success(`Restored "${restored.name}" to default`);
		} catch (err: any) {
			toast.error('Reset failed', { description: err?.response?.data?.error || err?.message });
		} finally {
			resetting = false;
		}
	}

	async function handleSaveSender(e: Event) {
		e.preventDefault();
		if (!canManage) return;
		if (!senderEmail.trim()) {
			toast.error('Enter your verified sender email address');
			return;
		}
		savingSender = true;
		try {
			smtp = await templatesApi.updateSender({
				sender_name: senderName.trim(),
				sender_email: senderEmail.trim()
			});
			toast.success(`Outbound sender saved (${smtp.sender})`);
		} catch (err: any) {
			toast.error('Could not save sender email', {
				description: err?.response?.data?.error || err?.message
			});
		} finally {
			savingSender = false;
		}
	}

	async function handleSendEmail(e: Event) {
		e.preventDefault();
		if (!selectedTemplate) return;
		if (!testToEmail.trim()) {
			toast.error('Enter a recipient email address');
			return;
		}
		sendingEmail = true;
		try {
			const origin =
				typeof window !== 'undefined' ? window.location.origin : 'http://localhost:3000';
			const res = await templatesApi.send({
				to_email: testToEmail.trim(),
				template_code: selectedTemplate.code,
				subject: editSubject,
				accent_color: editAccent,
				config_json: JSON.stringify(buildMergedConfig()),
				po_id: selectedPOId ? Number(selectedPOId) : undefined,
				order_id: selectedOrderId ? Number(selectedOrderId) : undefined,
				recipient_name: testRecipientName.trim() || undefined,
				base_url: origin
			});
			toast.success(`Email sent to ${res.to}`);
		} catch (err: any) {
			toast.error('Email delivery failed', {
				description: err?.response?.data?.error || err?.message
			});
		} finally {
			sendingEmail = false;
		}
	}

	function insertFieldIntoMessage(token: string) {
		editIntro = editIntro ? `${editIntro} ${token}` : token;
		schedulePreview();
	}

	function setConfigFlag(key: string, value: any) {
		editConfig = { ...editConfig, [key]: value };
		schedulePreview();
	}

	function switchKind(kind: 'email' | 'invoice') {
		activeKind = kind;
		const first = templates.find((t) => t.kind === kind);
		if (first) hydrateDraft(first);
	}

	onMount(() => {
		void loadAll();
	});
</script>

<div class="space-y-5">
	<!-- Top Bar: Email Delivery & Category Toggle -->
	<div class="space-y-3 rounded-2xl border border-border/80 bg-card px-5 py-4 shadow-2xs">
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div class="flex items-center gap-3">
				<div
					class="flex h-9 w-9 items-center justify-center rounded-xl {smtp?.configured && !smtp?.needs_verified_sender
						? 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'
						: 'bg-amber-500/12 text-amber-700 dark:text-amber-300'}"
				>
					{#if smtp?.configured && !smtp?.needs_verified_sender}
						<CheckCircle2 class="h-4.5 w-4.5" />
					{:else}
						<AlertTriangle class="h-4.5 w-4.5" />
					{/if}
				</div>
				<div>
					<p class="text-sm font-semibold text-foreground">
						{#if !smtp?.configured}
							Email Delivery Not Configured
						{:else if smtp?.needs_verified_sender}
							Set Your Verified Sender Email
						{:else}
							Email Delivery Ready
						{/if}
					</p>
					<p class="text-xs text-muted-foreground">
						{#if !smtp?.configured}
							Configure outbound email settings to enable live delivery.
						{:else if smtp?.needs_verified_sender}
							Enter the verified sender email address registered on your mail account so emails land in inboxes.
						{:else}
							Sending as <strong class="text-foreground">{smtp.sender_name || 'Your Store'}</strong> ({smtp.sender}).
						{/if}
					</p>
				</div>
			</div>

			<div class="inline-flex rounded-xl bg-muted/70 p-1">
				<button
					type="button"
					onclick={() => switchKind('email')}
					class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition-all {activeKind === 'email'
						? 'bg-card text-foreground shadow-xs'
						: 'text-muted-foreground hover:text-foreground'}"
				>
					<Mail class="h-3.5 w-3.5" />
					Email Templates
				</button>
				<button
					type="button"
					onclick={() => switchKind('invoice')}
					class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition-all {activeKind === 'invoice'
						? 'bg-card text-foreground shadow-xs'
						: 'text-muted-foreground hover:text-foreground'}"
				>
					<FileText class="h-3.5 w-3.5" />
					Invoice &amp; PO Documents
				</button>
			</div>
		</div>

		{#if canManage && smtp?.configured}
			<form
				onsubmit={handleSaveSender}
				class="flex flex-col gap-2.5 border-t border-border/60 pt-3 sm:flex-row sm:items-end"
			>
				<div class="w-full space-y-1 sm:w-56">
					<Label for="sender-name" class="text-[11px]">Sender Display Name</Label>
					<Input
						id="sender-name"
						type="text"
						bind:value={senderName}
						placeholder="e.g. Madina power house"
						class="h-9 text-xs"
					/>
				</div>
				<div class="min-w-0 flex-1 space-y-1">
					<Label for="sender-email" class="text-[11px]">Verified Sender Email (From Address)</Label>
					<Input
						id="sender-email"
						type="email"
						bind:value={senderEmail}
						placeholder="your-verified-email@domain.com"
						class="h-9 text-xs"
						required
					/>
				</div>
				<Button type="submit" size="sm" variant="outline" disabled={savingSender} class="h-9 shrink-0 gap-1.5">
					{#if savingSender}
						<Loader2 class="h-3.5 w-3.5 animate-spin" />
						Saving…
					{:else}
						<Save class="h-3.5 w-3.5" />
						Save Sender
					{/if}
				</Button>
			</form>
		{/if}
	</div>

	{#if loading}
		<div class="flex items-center justify-center rounded-2xl border border-border/80 bg-card py-16">
			<Loader2 class="h-6 w-6 animate-spin text-primary" />
		</div>
	{:else}
		<!-- Template Selector Cards -->
		<div class="flex flex-wrap gap-2">
			{#each filteredTemplates as tpl (tpl.code)}
				<button
					type="button"
					onclick={() => hydrateDraft(tpl)}
					class="flex items-center gap-2 rounded-xl border px-3.5 py-2 text-left text-xs font-medium transition-all {selectedCode === tpl.code
						? 'border-primary/40 bg-primary/[0.08] text-foreground shadow-2xs ring-1 ring-primary/20'
						: 'border-border/80 bg-card text-muted-foreground hover:border-border hover:text-foreground'}"
				>
					<span
						class="h-2.5 w-2.5 rounded-full"
						style="background: {tpl.accent_color || '#4f46e5'};"
					></span>
					<span>{tpl.name}</span>
				</button>
			{/each}
		</div>

		{#if selectedTemplate}
			<div class="grid grid-cols-1 gap-5 xl:grid-cols-12">
				<!-- Left: Friendly No-Code CRM Editor (Zero HTML!) -->
				<div class="space-y-4 rounded-2xl border border-border/80 bg-card p-5 shadow-2xs xl:col-span-5">
					<div class="flex items-start justify-between gap-2 border-b border-border/60 pb-3.5">
						<div>
							<h3 class="text-sm font-semibold text-foreground">{selectedTemplate.name}</h3>
							<p class="mt-0.5 text-xs text-muted-foreground">{selectedTemplate.description}</p>
						</div>
						<Button
							type="button"
							variant="ghost"
							size="sm"
							disabled={resetting || !canManage}
							onclick={handleReset}
							class="h-8 shrink-0 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
						>
							<RotateCcw class="h-3.5 w-3.5" />
							Reset
						</Button>
					</div>

					<!-- Subject / Title -->
					<div class="space-y-1.5">
						<Label for="crm-subject">
							{activeKind === 'email' ? 'Email Subject' : 'Document Heading'}
						</Label>
						<Input
							id="crm-subject"
							bind:value={editSubject}
							oninput={() => schedulePreview()}
							disabled={!canManage}
							placeholder={activeKind === 'email' ? 'e.g. Purchase Order from your store' : 'e.g. PURCHASE ORDER'}
						/>
					</div>

					{#if activeKind === 'email'}
						<!-- Greeting -->
						<div class="space-y-1.5">
							<Label for="crm-greeting">Greeting</Label>
							<Input
								id="crm-greeting"
								bind:value={editGreeting}
								oninput={() => schedulePreview()}
								disabled={!canManage}
								placeholder="e.g. Dear Supplier,"
							/>
						</div>

						<!-- Plain-English Message -->
						<div class="space-y-1.5">
							<div class="flex items-center justify-between">
								<Label for="crm-intro">Message</Label>
								<span class="text-[11px] text-muted-foreground">Plain text · no code needed</span>
							</div>
							<textarea
								id="crm-intro"
								rows="4"
								bind:value={editIntro}
								oninput={() => schedulePreview()}
								disabled={!canManage}
								placeholder="Write a clear, friendly message for the recipient…"
								class="w-full rounded-xl border border-input bg-background px-3 py-2.5 text-sm leading-relaxed text-foreground outline-none focus-visible:ring-2 focus-visible:ring-primary/30"
							></textarea>
							<div class="flex flex-wrap items-center gap-1 pt-0.5">
								<span class="mr-1 text-[11px] text-muted-foreground">Insert:</span>
								{#each activeFields as field}
									<button
										type="button"
										disabled={!canManage}
										onclick={() => insertFieldIntoMessage(field.token)}
										class="inline-flex items-center gap-1 rounded-md border border-border/80 bg-muted/55 px-2 py-0.5 text-[11px] font-medium text-foreground transition-colors hover:border-primary/40 hover:bg-primary/10 hover:text-primary"
									>
										<Plus class="h-2.5 w-2.5" />
										{field.label}
									</button>
								{/each}
							</div>
						</div>

						<!-- CRM Content Block Toggles -->
						<div class="space-y-2.5 rounded-xl border border-border/70 bg-muted/25 p-3.5">
							<p class="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
								Included Sections
							</p>
							{#if selectedCode === 'email_daily_report'}
								<label class="flex items-center justify-between text-xs">
									<span>Include daily KPI summary cards</span>
									<Switch
										checked={editConfig.showSummaryCards !== false}
										disabled={!canManage}
										onCheckedChange={(v) => setConfigFlag('showSummaryCards', v)}
									/>
								</label>
							{:else}
								<label class="flex items-center justify-between text-xs">
									<span>Include itemized products table</span>
									<Switch
										checked={editConfig.showItemsTable !== false}
										disabled={!canManage}
										onCheckedChange={(v) => setConfigFlag('showItemsTable', v)}
									/>
								</label>
							{/if}

							{#if selectedCode === 'email_po_supplier'}
								<label class="flex items-center justify-between text-xs">
									<span>Include shareable supplier portal button</span>
									<Switch
										checked={editConfig.includePublicLink !== false}
										disabled={!canManage}
										onCheckedChange={(v) => setConfigFlag('includePublicLink', v)}
									/>
								</label>
								{#if editConfig.includePublicLink !== false}
									<div class="space-y-1 pt-1">
										<Label for="crm-cta" class="text-[11px]">Button Label</Label>
										<Input
											id="crm-cta"
											bind:value={editCtaLabel}
											oninput={() => schedulePreview()}
											disabled={!canManage}
											placeholder="View & Confirm Purchase Order"
											class="h-8.5 text-xs"
										/>
									</div>
								{/if}
							{/if}

							<label class="flex items-center justify-between text-xs">
								<span>Include order notes (when provided)</span>
								<Switch
									checked={editConfig.showNotes !== false}
									disabled={!canManage}
									onCheckedChange={(v) => setConfigFlag('showNotes', v)}
								/>
							</label>
						</div>

						<!-- Closing & Sign-Off -->
						<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
							<div class="space-y-1.5">
								<Label for="crm-closing">Closing Line</Label>
								<Input
									id="crm-closing"
									bind:value={editClosing}
									oninput={() => schedulePreview()}
									disabled={!canManage}
									placeholder="Thank you for your business."
								/>
							</div>
							<div class="space-y-1.5">
								<Label for="crm-signoff">Signature / Sender</Label>
								<Input
									id="crm-signoff"
									bind:value={editSignOff}
									oninput={() => schedulePreview()}
									disabled={!canManage}
									placeholder="Your business name"
								/>
							</div>
						</div>
					{:else}
						<!-- Invoice / PO Document Builder (No Code) -->
						<div class="space-y-3 rounded-xl border border-border/70 bg-muted/25 p-3.5">
							<p class="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
								Visible Sections
							</p>
							<div class="grid grid-cols-2 gap-3 text-xs">
								<label class="flex items-center justify-between gap-2">
									<span>SKU column</span>
									<Switch
										checked={editConfig.showSKU !== false}
										disabled={!canManage}
										onCheckedChange={(v) => setConfigFlag('showSKU', v)}
									/>
								</label>
								<label class="flex items-center justify-between gap-2">
									<span>Signature lines</span>
									<Switch
										checked={Boolean(editConfig.showSignature)}
										disabled={!canManage}
										onCheckedChange={(v) => setConfigFlag('showSignature', v)}
									/>
								</label>
								{#if selectedCode === 'invoice_purchase_order'}
									<label class="flex items-center justify-between gap-2">
										<span>Unit prices</span>
										<Switch
											checked={editConfig.showUnitPrices !== false}
											disabled={!canManage}
											onCheckedChange={(v) => setConfigFlag('showUnitPrices', v)}
										/>
									</label>
								{:else}
									<label class="flex items-center justify-between gap-2">
										<span>Warranty details</span>
										<Switch
											checked={editConfig.showWarranty !== false}
											disabled={!canManage}
											onCheckedChange={(v) => setConfigFlag('showWarranty', v)}
										/>
									</label>
								{/if}
							</div>
						</div>

						<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
							<div class="space-y-1.5">
								<Label>Payment Terms</Label>
								<Input
									value={editConfig.paymentTerms ?? ''}
									disabled={!canManage}
									oninput={(e) => setConfigFlag('paymentTerms', e.currentTarget.value)}
									placeholder="e.g. Net 30"
								/>
							</div>
							<div class="space-y-1.5">
								<Label>Footer Note</Label>
								<Input
									value={editConfig.footerNote ?? ''}
									disabled={!canManage}
									oninput={(e) => setConfigFlag('footerNote', e.currentTarget.value)}
									placeholder="Thank you for your business!"
								/>
							</div>
						</div>

						{#if selectedCode === 'invoice_purchase_order'}
							<div class="space-y-1.5">
								<Label>Delivery / Receiving Instructions</Label>
								<Input
									value={editConfig.shippingInstructions ?? ''}
									disabled={!canManage}
									oninput={(e) => setConfigFlag('shippingInstructions', e.currentTarget.value)}
									placeholder="Deliver to main receiving dock during business hours."
								/>
							</div>
						{/if}

						<div class="space-y-1.5">
							<Label for="doc-terms">Terms &amp; Policy Notice</Label>
							<textarea
								id="doc-terms"
								rows="3"
								bind:value={editIntro}
								oninput={() => schedulePreview()}
								disabled={!canManage}
								placeholder="Plain text terms shown on the document…"
								class="w-full rounded-xl border border-input bg-background px-3 py-2 text-sm text-foreground outline-none focus-visible:ring-2 focus-visible:ring-primary/30"
							></textarea>
						</div>
					{/if}

					<!-- Brand Accent Swatches -->
					<div class="space-y-1.5">
						<Label>Button &amp; Accent Color</Label>
						<div class="flex flex-wrap items-center gap-2">
							{#each BRAND_SWATCHES as sw}
								<button
									type="button"
									disabled={!canManage}
									title={sw.name}
									aria-label={sw.name}
									onclick={() => {
										editAccent = sw.hex;
										schedulePreview();
									}}
									class="h-7 w-7 rounded-full border-2 transition-transform hover:scale-110 {editAccent.toLowerCase() === sw.hex
										? 'scale-110 border-foreground ring-2 ring-primary/30'
										: 'border-white shadow-xs'}"
									style="background: {sw.hex};"
								></button>
							{/each}
							<input
								type="color"
								bind:value={editAccent}
								oninput={() => schedulePreview()}
								disabled={!canManage}
								aria-label="Custom brand color"
								class="ml-1 h-7 w-7 cursor-pointer rounded-lg border border-border bg-background p-0.5"
							/>
						</div>
					</div>

					<!-- Save Button -->
					{#if canManage}
						<div class="flex justify-end border-t border-border/60 pt-3">
							<Button type="button" size="sm" disabled={saving} onclick={handleSave} class="btn-soothe gap-1.5">
								{#if saving}
									<Loader2 class="h-3.5 w-3.5 animate-spin" />
									Saving…
								{:else}
									<Save class="h-3.5 w-3.5" />
									Save Template
								{/if}
							</Button>
						</div>
					{/if}
				</div>

				<!-- Right: Instant Live Preview & Direct Send -->
				<div class="flex flex-col space-y-4 rounded-2xl border border-border/80 bg-card p-5 shadow-2xs xl:col-span-7">
					<div class="flex flex-wrap items-center justify-between gap-2">
						<div class="flex flex-wrap items-center gap-2">
							<span class="text-xs font-semibold text-foreground">Live Preview</span>
							{#if previewLoading}
								<Loader2 class="h-3.5 w-3.5 animate-spin text-muted-foreground" />
							{/if}
							{#if selectedCode.includes('po')}
								<div class="w-56">
									<Select
										bind:value={selectedPOId}
										options={samplePOs}
										style="h-8 text-xs"
										onchange={() => refreshPreview()}
									/>
								</div>
							{:else if selectedCode.includes('invoice')}
								<div class="w-56">
									<Select
										bind:value={selectedOrderId}
										options={sampleOrders}
										style="h-8 text-xs"
										onchange={() => refreshPreview()}
									/>
								</div>
							{/if}
						</div>

						<div class="inline-flex rounded-lg border border-border/80 bg-muted/50 p-0.5">
							<button
								type="button"
								onclick={() => (previewDevice = 'desktop')}
								aria-label="Desktop preview"
								class="rounded-md px-2 py-1 text-xs transition-colors {previewDevice === 'desktop'
									? 'bg-card text-foreground shadow-2xs'
									: 'text-muted-foreground hover:text-foreground'}"
							>
								<Monitor class="h-3.5 w-3.5" />
							</button>
							<button
								type="button"
								onclick={() => (previewDevice = 'mobile')}
								aria-label="Mobile preview"
								class="rounded-md px-2 py-1 text-xs transition-colors {previewDevice === 'mobile'
									? 'bg-card text-foreground shadow-2xs'
									: 'text-muted-foreground hover:text-foreground'}"
							>
								<Smartphone class="h-3.5 w-3.5" />
							</button>
						</div>
					</div>

					{#if preview}
						<div class="rounded-lg border border-border/70 bg-muted/35 px-3.5 py-2 text-xs">
							<span class="text-muted-foreground">Subject: </span>
							<span class="font-semibold text-foreground">{preview.subject}</span>
						</div>
					{/if}

					<div class="flex flex-1 justify-center rounded-xl border border-border/70 bg-slate-100/70 p-3 dark:bg-slate-900/50">
						{#if preview}
							<iframe
								title="Rendered template preview"
								srcdoc={preview.html}
								sandbox="allow-popups allow-popups-to-escape-sandbox"
								class="min-h-[440px] rounded-lg border border-border/60 bg-white shadow-xs transition-all {previewDevice === 'mobile'
									? 'w-[375px]'
									: 'w-full'}"
							></iframe>
						{:else}
							<div class="flex items-center justify-center py-24">
								<Loader2 class="h-6 w-6 animate-spin text-primary" />
							</div>
						{/if}
					</div>

					<!-- Direct Email Send -->
					{#if activeKind === 'email' && canManage}
						<form
							onsubmit={handleSendEmail}
							class="flex flex-col gap-2.5 rounded-xl border border-border/80 bg-muted/30 p-3.5 sm:flex-row sm:items-end"
						>
							<div class="min-w-0 flex-1 space-y-1">
								<Label for="tpl-send-to" class="text-[11px]">Send Email to Recipient</Label>
								<Input
									id="tpl-send-to"
									type="email"
									bind:value={testToEmail}
									placeholder="person@example.com"
									class="h-9 bg-card text-xs"
									required
								/>
							</div>
							<div class="w-full space-y-1 sm:w-40">
								<Label for="tpl-send-name" class="text-[11px]">Recipient Name</Label>
								<Input
									id="tpl-send-name"
									type="text"
									bind:value={testRecipientName}
									oninput={() => schedulePreview()}
									placeholder="Optional"
									class="h-9 bg-card text-xs"
								/>
							</div>
							<Button type="submit" size="sm" disabled={sendingEmail} class="btn-soothe h-9 shrink-0 gap-1.5">
								{#if sendingEmail}
									<Loader2 class="h-3.5 w-3.5 animate-spin" />
									Sending…
								{:else}
									<Send class="h-3.5 w-3.5" />
									Send Email
								{/if}
							</Button>
						</form>
					{/if}
				</div>
			</div>
		{/if}
	{/if}
</div>
