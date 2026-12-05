<!-- Settings workspace. Sections live in the sidebar sub-menu (?view=…).
     Edits are collected across sections and saved together from the
     floating save bar; nothing is written until "Save changes". -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto, beforeNavigate } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import {
		Building2,
		Globe2,
		Store,
		Percent,
		HandCoins,
		Tags,
		Crown,
		FileText,
		RotateCcw,
		ShieldCheck,
		Lock,
		ScrollText,
		BrainCircuit,
		Bell,
		Mail,
		Megaphone,
		Send,
		Loader2,
		KeyRound,
		Save,
		Undo2,
		Eye,
		Settings as SettingsIcon,
		ScanBarcode,
		CalendarClock,
		Printer,
		Layers,
		Scale,
		Wrench
	} from 'lucide-svelte';
	import { batchPricingApi } from '$lib/api/commerce';
	import { settingsApi } from '$lib/api/settings';
	import api from '$lib/api';
	import { notificationsApi } from '$lib/api/resources';
	import { optimistic } from '$lib/optimistic';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Textarea } from '$lib/components/ui/textarea';
	import { Switch } from '$lib/components/ui/switch';
	import { Select } from '$lib/components/ui/select';
	import * as Dialog from '$lib/components/ui/dialog';
	import WorkspaceHeader from '$lib/components/layout/WorkspaceHeader.svelte';
	import RoleManager from '$lib/components/settings/RoleManager.svelte';
	import SettingsCard from './components/SettingsCard.svelte';
	import SettingRow from './components/SettingRow.svelte';
	import AISettings from './components/AISettings.svelte';
	import BarcodeProvidersCard from './components/BarcodeProvidersCard.svelte';
	import TemplateStudio from './components/TemplateStudio.svelte';
	import { settings as systemSettings } from '$lib/stores/settings';
	import { auth } from '$lib/stores/auth';

	$effect(() => {
		if (!auth.hasPermission('settings.view')) {
			toast.error('Access Denied', { description: 'You do not have permission to view settings.' });
			goto('/');
		}
	});

	const VIEWS = {
		general: {
			label: 'Business Profile',
			description: 'How your business appears, and the currency, timezone and language it runs in.',
			icon: Building2
		},
		sales: {
			label: 'Sales & POS',
			description: 'Tax, price bargaining and discount guardrails applied at the till.',
			icon: Store
		},
		inventory: {
			label: 'Pricing & Costing',
			description: 'Batch-specific selling prices and MRP, and how stock cost flows into profit and the books.',
			icon: Layers
		},
		warranty: {
			label: 'Warranty & Serials',
			description: 'Warranty certificates on receipts, default cover, and serial/IMEI tracking.',
			icon: ShieldCheck
		},
		loyalty: {
			label: 'Loyalty Rules',
			description: 'How customers earn and redeem points, and when they move up a tier.',
			icon: Crown
		},
		policies: {
			label: 'Policies',
			description: 'Return window, privacy policy and terms shown to customers.',
			icon: FileText
		},
		reports: {
			label: 'Scheduled reports',
			description: 'Get a sales & purchase report every day, week or month, in the app and by email.',
			icon: CalendarClock
		},
		templates: {
			label: 'Email & Invoice Templates',
			description: 'Customize, preview, and send customer emails, supplier purchase orders, and printable invoice layouts.',
			icon: Mail
		},
		ai: {
			label: 'AI & Automation',
			description: 'Connect cloud or on-device AI, choose a fallback, and control each AI feature.',
			icon: BrainCircuit
		},
		notifications: {
			label: 'My Notifications',
			description: 'Choose which stock alerts reach you, and broadcast messages to your team.',
			icon: Bell
		},
		security: {
			label: 'Security & Access',
			description: 'Two-step verification and what each role is allowed to do.',
			icon: KeyRound
		}
	} as const;
	type View = keyof typeof VIEWS;

	const view = $derived.by<View>(() => {
		const v = $page.url.searchParams.get('view') as View | null;
		if (v === 'security' && !auth.hasPermission('roles.view')) return 'general';
		return v && v in VIEWS ? v : 'general';
	});
	const meta = $derived(VIEWS[view]);
	const canManage = $derived(auth.hasPermission('settings.manage'));

	// ---------- form state ----------
	const DEFAULTS: Record<string, string> = {
		business_name: '',
		currency_code: 'USD',
		currency_symbol: '$',
		timezone: 'UTC',
		locale: 'en-US',
		tax_rate_percentage: '0',
		price_override_enabled: 'true',
		price_override_require_reason: 'true',
		price_override_allow_below_cost: 'false',
		price_override_max_discount_percent: '25',
		price_override_min_margin_percent: '0',
		manual_discount_enabled: 'true',
		manual_discount_require_reason: 'true',
		manual_discount_max_percent: '10',
		loyalty_points_earning_rate: '1',
		loyalty_points_redemption_rate: '0.01',
		loyalty_tier_silver: '500',
		loyalty_tier_gold: '2500',
		loyalty_tier_platinum: '10000',
		return_window_days: '30',
		privacy_policy: '',
		terms_of_service: '',
		barcode_online_lookup: 'true',
		print_default_format: 'thermal',
		print_thermal_width: '80mm',
		print_pdf_paper_size: 'A4',
		print_auto_open_pos: 'true',
		print_show_sku: 'true',
		print_show_tax_breakdown: 'true',
		print_business_address: '',
		print_business_phone: '',
		print_tax_id: '',
		print_header_note: '',
		print_footer_note: 'Thank you for your business!',
		report_schedule_enabled: 'false',
		report_frequency: 'daily',
		report_send_time: '08:00',
		report_weekday: '1',
		report_month_day: '1',
		report_channel_in_app: 'true',
		report_channel_email: 'false',
		report_email_recipients: '',
		batch_pricing_mode: 'catalog',
		batch_price_enforce_mrp: 'true',
		batch_reprice_prompt: 'true',
		inventory_costing_method: 'fefo',
		inventory_costing_effective: '',
		warranty_enabled: 'true',
		warranty_default_days: '0',
		warranty_print_on_receipt: 'true',
		warranty_terms_footer: ''
	};
	// Keys the server knows how to validate and store.
	const KEYS = Object.keys(DEFAULTS);

	let loaded = $state(false);
	let form = $state<Record<string, string>>({ ...DEFAULTS });
	let saved = $state<Record<string, string>>({ ...DEFAULTS });
	let saving = $state(false);
	let aiDirty = $state(0);
	let aiPanel = $state<{ save: () => Promise<boolean>; discard: () => void } | null>(null);

	const changedKeys = $derived(KEYS.filter((k) => String(form[k] ?? '') !== String(saved[k] ?? '')));
	const isChanged = (k: string) => changedKeys.includes(k);
	const dirtyCount = $derived(changedKeys.filter((k) => k !== 'currency_symbol').length + aiDirty);

	onMount(async () => {
		try {
			const data = await settingsApi.getSettings();
			const values: Record<string, string> = { ...DEFAULTS };
			Object.values(data ?? {})
				.flat()
				.forEach((s: any) => {
					if (s?.Key in DEFAULTS && s.Value !== null && s.Value !== undefined) values[s.Key] = String(s.Value);
				});
			form = { ...values };
			saved = { ...values };
		} catch {
			toast.error('Could not load settings');
		} finally {
			loaded = true;
		}
		loadSubscriptions();
	});

	// ---------- validation ----------
	function num(k: string) {
		const v = Number(form[k]);
		return Number.isFinite(v) ? v : NaN;
	}
	function range(k: string, min: number, max: number, label: string) {
		if (form[k] === '' || form[k] === undefined) return `${label} is required.`;
		const v = num(k);
		if (Number.isNaN(v) || v < min || v > max) return `${label} must be between ${min} and ${max}.`;
		return '';
	}
	const errors = $derived.by(() => {
		const e: Record<string, string> = {};
		const set = (k: string, m: string) => m && (e[k] = m);
		set('tax_rate_percentage', range('tax_rate_percentage', 0, 100, 'Tax rate'));
		set('price_override_max_discount_percent', range('price_override_max_discount_percent', 0, 100, 'Line discount cap'));
		set('price_override_min_margin_percent', range('price_override_min_margin_percent', 0, 99, 'Margin floor'));
		set('manual_discount_max_percent', range('manual_discount_max_percent', 0, 100, 'Order discount cap'));
		set('loyalty_points_earning_rate', range('loyalty_points_earning_rate', 0, 1000, 'Earning rate'));
		set('loyalty_points_redemption_rate', range('loyalty_points_redemption_rate', 0, 1000, 'Point value'));
		set('loyalty_tier_silver', range('loyalty_tier_silver', 0, 100000000, 'Silver threshold'));
		set('loyalty_tier_gold', range('loyalty_tier_gold', 0, 100000000, 'Gold threshold'));
		set('loyalty_tier_platinum', range('loyalty_tier_platinum', 0, 100000000, 'Platinum threshold'));
		if (!e.loyalty_tier_gold && num('loyalty_tier_gold') <= num('loyalty_tier_silver'))
			e.loyalty_tier_gold = 'Gold must need more points than Silver.';
		if (!e.loyalty_tier_platinum && num('loyalty_tier_platinum') <= num('loyalty_tier_gold'))
			e.loyalty_tier_platinum = 'Platinum must need more points than Gold.';
		set('return_window_days', range('return_window_days', 0, 365, 'Return window'));
		if (form.business_name.length > 80) e.business_name = 'Keep the name under 80 characters.';
		const bad = (form.report_email_recipients || '')
			.split(',')
			.map((x) => x.trim())
			.filter((x) => x && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(x));
		if (bad.length) e.report_email_recipients = `Not a valid email: ${bad.join(', ')}`;
		if (form.report_channel_email === 'true' && !(form.report_email_recipients || '').trim())
			e.report_email_recipients = 'Add at least one email address, or turn email off.';
		return e;
	});
	const errorCount = $derived(Object.keys(errors).filter((k) => isChanged(k)).length);

	// ---------- save / discard ----------
	async function saveAll() {
		if (errorCount) {
			toast.error('Fix the highlighted fields first');
			return;
		}
		saving = true;
		const costingChanged = changedKeys.includes('inventory_costing_method');
		if (costingChanged) {
			form.inventory_costing_effective = new Date().toISOString().slice(0, 10);
		}
		const keys = KEYS.filter((k) => String(form[k] ?? '') !== String(saved[k] ?? '')).filter((k) => k !== 'currency_symbol');
		if (keys.includes('currency_code')) keys.push('currency_symbol');
		const failed: string[] = [];
		for (const k of keys) {
			try {
				await settingsApi.updateSetting(k, form[k]);
				saved[k] = form[k];
				systemSettings.update((s) => ({ ...s, [k]: form[k] }));
			} catch (e: any) {
				failed.push(e?.response?.data?.error || k);
			}
		}
		let aiOk = true;
		if (aiDirty && aiPanel) aiOk = await aiPanel.save();
		saving = false;
		if (failed.length) {
			toast.error('Some settings were not saved', { description: failed.join(' · ') });
		} else if (aiOk) {
			toast.success('Settings saved');
		}
		if (costingChanged && !failed.length && form.inventory_costing_method === 'wac') {
			try {
				const r = await batchPricingApi.poolWAC();
				toast.success('Stock re-valued at weighted-average cost', {
					description: `${r.products} product(s) now carry one average cost. Total inventory value is unchanged.`
				});
			} catch {
				toast.error('Could not re-value stock at average cost — try saving again.');
			}
		}
	}
	function discardAll() {
		form = { ...saved };
		aiPanel?.discard();
	}

	beforeNavigate((nav) => {
		if (dirtyCount === 0 || nav.to?.url.pathname === '/settings') return;
		if (!confirm('You have unsaved settings. Leave without saving?')) nav.cancel();
	});

	// ---------- options & previews ----------
	const currencyOptions = [
		{ value: 'BDT', label: 'BDT · Bangladeshi Taka', symbol: '৳' },
		{ value: 'USD', label: 'USD · US Dollar', symbol: '$' },
		{ value: 'EUR', label: 'EUR · Euro', symbol: '€' },
		{ value: 'GBP', label: 'GBP · British Pound', symbol: '£' },
		{ value: 'INR', label: 'INR · Indian Rupee', symbol: '₹' },
		{ value: 'PKR', label: 'PKR · Pakistani Rupee', symbol: '₨' },
		{ value: 'JPY', label: 'JPY · Japanese Yen', symbol: '¥' },
		{ value: 'CAD', label: 'CAD · Canadian Dollar', symbol: 'C$' },
		{ value: 'AUD', label: 'AUD · Australian Dollar', symbol: 'A$' }
	];
	const timezoneOptions = [
		{ value: 'Asia/Dhaka', label: 'Asia/Dhaka (GMT+6)' },
		{ value: 'Asia/Kolkata', label: 'Asia/Kolkata (GMT+5:30)' },
		{ value: 'Asia/Karachi', label: 'Asia/Karachi (GMT+5)' },
		{ value: 'Asia/Tokyo', label: 'Asia/Tokyo (GMT+9)' },
		{ value: 'Asia/Shanghai', label: 'Asia/Shanghai (GMT+8)' },
		{ value: 'Europe/London', label: 'Europe/London (GMT/BST)' },
		{ value: 'Europe/Paris', label: 'Europe/Paris (CET)' },
		{ value: 'America/New_York', label: 'America/New_York (ET)' },
		{ value: 'America/Los_Angeles', label: 'America/Los_Angeles (PT)' },
		{ value: 'Australia/Sydney', label: 'Australia/Sydney (AET)' },
		{ value: 'UTC', label: 'UTC' }
	];
	const localeOptions = [
		{ value: 'en-US', label: 'English' },
		{ value: 'bn-BD', label: 'বাংলা (Bengali)' },
		{ value: 'hi-IN', label: 'हिन्दी (Hindi)' },
		{ value: 'ar-SA', label: 'العربية (Arabic)' },
		{ value: 'es-ES', label: 'Español (Spanish)' },
		{ value: 'it-IT', label: 'Italiano (Italian)' },
		{ value: 'ja-JP', label: '日本語 (Japanese)' }
	];

	$effect(() => {
		const sym = currencyOptions.find((c) => c.value === form.currency_code)?.symbol;
		if (sym && form.currency_symbol !== sym) form.currency_symbol = sym;
	});

	function money(n: number, digits = 2) {
		try {
			return new Intl.NumberFormat(form.locale || 'en-US', {
				style: 'currency',
				currency: form.currency_code || 'USD',
				maximumFractionDigits: digits
			}).format(n);
		} catch {
			return `${form.currency_symbol}${n.toFixed(digits)}`;
		}
	}
	let now = $state(new Date());
	onMount(() => {
		const t = setInterval(() => (now = new Date()), 30_000);
		return () => clearInterval(t);
	});
	const localTime = $derived.by(() => {
		try {
			return now.toLocaleString(form.locale || 'en-US', {
				timeZone: form.timezone || 'UTC',
				weekday: 'short',
				hour: 'numeric',
				minute: '2-digit'
			});
		} catch {
			return '';
		}
	});
	const sampleNumber = $derived.by(() => {
		try {
			return new Intl.NumberFormat(form.locale || 'en-US').format(1234567.89);
		} catch {
			return '1,234,567.89';
		}
	});
	const bool = (k: string) => form[k] !== 'false' && form[k] !== '0';
	const setBool = (k: string, v: boolean) => (form[k] = v ? 'true' : 'false');

	// Loyalty example: what a typical basket earns and is worth.
	const loyaltyExample = $derived.by(() => {
		const spend = 1000;
		const pts = Math.floor(spend * (num('loyalty_points_earning_rate') || 0));
		const worth = pts * (num('loyalty_points_redemption_rate') || 0);
		const pct = spend ? (worth / spend) * 100 : 0;
		return { spend, pts, worth, pct };
	});
	const tiers = $derived([
		{ name: 'Bronze', pts: 0, tone: 'bronze' },
		{ name: 'Silver', pts: num('loyalty_tier_silver'), tone: 'silver', key: 'loyalty_tier_silver' },
		{ name: 'Gold', pts: num('loyalty_tier_gold'), tone: 'gold', key: 'loyalty_tier_gold' },
		{ name: 'Platinum', pts: num('loyalty_tier_platinum'), tone: 'platinum', key: 'loyalty_tier_platinum' }
	]);

	// ---------- notifications ----------
	const ALERT_TYPES = [
		{ value: 'LOW_STOCK', label: 'Low stock', help: 'A product falls to or below its reorder point.' },
		{ value: 'OUT_OF_STOCK', label: 'Out of stock', help: 'A product has no sellable units left.' },
		{ value: 'OVERSTOCK', label: 'Overstock', help: 'Stock is above the maximum you set for a product.' },
		{ value: 'EXPIRY_ALERT', label: 'Expiring soon', help: 'A batch is close to its expiry date.' }
	];
	let subscriptions = $state<Record<string, boolean>>({});
	let subsLoading = $state(false);

	async function loadSubscriptions() {
		if (!$auth.user) return;
		subsLoading = true;
		try {
			const data = await notificationsApi.getSubscriptions($auth.user.ID);
			const subs: Record<string, boolean> = {};
			if (Array.isArray(data)) data.forEach((s: any) => (subs[s.Type || s.type] = s.Enabled ?? s.enabled ?? true));
			else if (data && typeof data === 'object') Object.entries(data).forEach(([k, v]) => (subs[k] = Boolean(v)));
			ALERT_TYPES.forEach((t) => !(t.value in subs) && (subs[t.value] = true));
			subscriptions = subs;
		} catch {
			toast.error('Could not load your notification preferences');
		} finally {
			subsLoading = false;
		}
	}
	async function toggleSubscription(type: string, enabled: boolean) {
		if (!$auth.user) return;
		const userId = $auth.user.ID;
		const prev = subscriptions[type] ?? true;
		try {
			await optimistic(
				() => (subscriptions[type] = enabled),
				() => (subscriptions[type] = prev),
				() => notificationsApi.updateSubscription(userId, type, enabled),
				{ success: enabled ? 'You will get these alerts' : 'Alerts muted', error: 'Could not update' }
			);
		} catch {
			/* rolled back */
		}
	}

	let broadcastOpen = $state(false);
	let broadcastForm = $state({ title: '', message: '', type: 'SYSTEM' });
	let broadcastSending = $state(false);
	let sendingTest = $state(false);
	async function sendTestReport() {
		sendingTest = true;
		try {
			const r = await api.post('/reports/periodic/send-now', { frequency: form.report_frequency });
			toast.success(`Report sent: ${r.data.Label}`, { description: r.data.DeliveredVia ? `Delivered via ${r.data.DeliveredVia}` : 'Saved to report history (no channel is on).' });
		} catch (e: any) {
			toast.error('Could not send the report', { description: e?.response?.data?.error });
		} finally {
			sendingTest = false;
		}
	}

	async function sendBroadcast() {
		if (!broadcastForm.title.trim() || !broadcastForm.message.trim()) {
			toast.warning('Add a title and a message');
			return;
		}
		broadcastSending = true;
		try {
			await notificationsApi.broadcast(broadcastForm);
			toast.success('Broadcast sent to everyone');
			broadcastOpen = false;
			broadcastForm = { title: '', message: '', type: 'SYSTEM' };
		} catch (e: any) {
			toast.error('Broadcast failed', { description: e?.response?.data?.error || 'Unknown error' });
		} finally {
			broadcastSending = false;
		}
	}
</script>

<svelte:head><title>{meta.label} · Settings</title></svelte:head>

<div class="mx-auto w-full max-w-5xl px-4 pt-8 pb-32 sm:px-6 lg:px-8 lg:pt-10">
	<WorkspaceHeader
		workspace="Settings"
		workspaceHref="/settings"
		section={meta.label}
		description={meta.description}
		icon={meta.icon}
	>
		{#snippet actions()}
			{#if view === 'notifications' && auth.hasPermission('notifications.broadcast')}
				<Button class="h-10 gap-1.5 px-4" onclick={() => (broadcastOpen = true)}>
					<Megaphone class="h-4 w-4" /> Broadcast
				</Button>
			{/if}
		{/snippet}
	</WorkspaceHeader>

	{#if !canManage && ['general', 'sales', 'inventory', 'warranty', 'loyalty', 'policies', 'ai', 'reports'].includes(view)}
		<div class="ro-banner">
			<Eye class="h-4 w-4" /> You can view these settings. Ask an administrator to change them.
		</div>
	{/if}

	<div class="mt-6 space-y-5">
		{#if !loaded && view !== 'ai' && view !== 'notifications' && view !== 'security'}
			<div class="panel flex items-center justify-center gap-2 py-20 text-sm text-muted-foreground">
				<Loader2 class="h-4 w-4 animate-spin" /> Loading settings…
			</div>
		{:else if view === 'general'}
			<SettingsCard title="Business identity" description="Shown in the sidebar, browser tab and on printed receipts." icon={Building2}>
				<SettingRow label="Business name" forId="s-name" changed={isChanged('business_name')}>
					<Input id="s-name" class="h-10" bind:value={form.business_name} placeholder="e.g. Matin Enterprise" disabled={!canManage} aria-invalid={!!errors.business_name} />
					{#snippet hint()}
						{#if errors.business_name}<span class="field-err">{errors.business_name}</span>
						{:else}Receipts will read “{form.business_name || 'Your business'}”.{/if}
					{/snippet}
				</SettingRow>
			</SettingsCard>

			<SettingsCard title="Region & language" description="Applied to prices, receipts, reports and every date in the app." icon={Globe2}>
				<SettingRow label="Currency" help="Used for prices, invoices, POS checkout and financial statements." changed={isChanged('currency_code')}>
					<Select options={currencyOptions} bind:value={form.currency_code} disabled={!canManage} />
					{#snippet hint()}Prices look like <span class="num-mono text-foreground">{money(1250.5)}</span>{/snippet}
				</SettingRow>
				<SettingRow label="Timezone" help="Sets day boundaries for orders, reports, audit logs and the AI morning briefing." changed={isChanged('timezone')}>
					<Select options={timezoneOptions} bind:value={form.timezone} disabled={!canManage} />
					{#snippet hint()}It is now <span class="text-foreground">{localTime}</span> there.{/snippet}
				</SettingRow>
				<SettingRow label="Language & number format" help="Interface language and how numbers and dates are written." changed={isChanged('locale')}>
					<Select options={localeOptions} bind:value={form.locale} disabled={!canManage} />
					{#snippet hint()}Numbers look like <span class="num-mono text-foreground">{sampleNumber}</span>{/snippet}
				</SettingRow>
			</SettingsCard>
		{:else if view === 'sales'}
			<SettingsCard title="Tax" description="Default tax applied to taxable items at checkout." icon={Percent}>
				<SettingRow label="Default tax rate" help="Products can override this with their own tax category." forId="s-tax" changed={isChanged('tax_rate_percentage')}>
					<div class="unit-input">
						<Input id="s-tax" type="number" min="0" max="100" step="0.01" class="h-10 num-mono" bind:value={form.tax_rate_percentage} disabled={!canManage} aria-invalid={!!errors.tax_rate_percentage} />
						<span>%</span>
					</div>
					{#snippet hint()}
						{#if errors.tax_rate_percentage}<span class="field-err">{errors.tax_rate_percentage}</span>
						{:else}On a {money(1000, 0)} sale, tax is <span class="num-mono text-foreground">{money((1000 * (num('tax_rate_percentage') || 0)) / 100)}</span>.{/if}
					{/snippet}
				</SettingRow>
			</SettingsCard>

			<SettingsCard title="Price bargaining" description="Lets cashiers change a line's price at the till, within limits." icon={HandCoins}>
				<SettingRow label="Allow bargaining" help="Cashiers can edit the unit price of a line in the cart." changed={isChanged('price_override_enabled')}>
					<div class="toggle-line">
						<Switch checked={bool('price_override_enabled')} disabled={!canManage} onCheckedChange={(v) => setBool('price_override_enabled', v)} aria-label="Allow bargaining" />
						<span>{bool('price_override_enabled') ? 'Cashiers can bargain' : 'Prices are fixed at the till'}</span>
					</div>
				</SettingRow>
				{#if bool('price_override_enabled')}
					<SettingRow label="Cashier limit per line" help="A bigger discount needs a manager's approval or a one-time override code." forId="s-ovr-max" changed={isChanged('price_override_max_discount_percent')}>
						<div class="unit-input">
							<Input id="s-ovr-max" type="number" min="0" max="100" step="1" class="h-10 num-mono" bind:value={form.price_override_max_discount_percent} disabled={!canManage} aria-invalid={!!errors.price_override_max_discount_percent} />
							<span>% off</span>
						</div>
						{#snippet hint()}
							{#if errors.price_override_max_discount_percent}<span class="field-err">{errors.price_override_max_discount_percent}</span>
							{:else}A {money(500, 0)} item can go down to <span class="num-mono text-foreground">{money(500 * (1 - (num('price_override_max_discount_percent') || 0) / 100))}</span> without approval.{/if}
						{/snippet}
					</SettingRow>
					<SettingRow label="Minimum margin" help="Never sell below cost plus this margin, measured against the batch's landed cost." forId="s-ovr-margin" changed={isChanged('price_override_min_margin_percent')}>
						<div class="unit-input">
							<Input id="s-ovr-margin" type="number" min="0" max="99" step="0.5" class="h-10 num-mono" bind:value={form.price_override_min_margin_percent} disabled={!canManage} aria-invalid={!!errors.price_override_min_margin_percent} />
							<span>%</span>
						</div>
						{#snippet hint()}
							{#if errors.price_override_min_margin_percent}<span class="field-err">{errors.price_override_min_margin_percent}</span>
							{:else if num('price_override_min_margin_percent') === 0}No margin floor. Prices can go down to cost.
							{:else}An item costing {money(400, 0)} can't sell below <span class="num-mono text-foreground">{money(400 / (1 - num('price_override_min_margin_percent') / 100))}</span>.{/if}
						{/snippet}
					</SettingRow>
					<SettingRow label="Require a reason" help="The cashier must note why the price changed; it's kept in the audit log." changed={isChanged('price_override_require_reason')}>
						<div class="toggle-line">
							<Switch checked={bool('price_override_require_reason')} disabled={!canManage} onCheckedChange={(v) => setBool('price_override_require_reason', v)} aria-label="Require a reason for price changes" />
							<span>{bool('price_override_require_reason') ? 'Reason required' : 'Optional'}</span>
						</div>
					</SettingRow>
					<SettingRow label="Below-cost sales" help="Allow selling under cost, e.g. to clear damaged stock. Always needs a manager." changed={isChanged('price_override_allow_below_cost')}>
						<div class="toggle-line">
							<Switch checked={form.price_override_allow_below_cost === 'true'} disabled={!canManage} onCheckedChange={(v) => setBool('price_override_allow_below_cost', v)} aria-label="Allow below-cost sales" />
							<span>{form.price_override_allow_below_cost === 'true' ? 'Managers can approve' : 'Never allowed'}</span>
						</div>
					</SettingRow>
				{/if}
			</SettingsCard>

			<SettingsCard title="Product lookup" description="Identify new products when their barcode is scanned." icon={ScanBarcode}>
				<SettingRow
					label="Look up unknown barcodes online"
					help="Fills the name, brand, size, image and category from public product databases (Open Food / Beauty / Products Facts, UPCitemdb) plus optional commercial APIs. Only the barcode number is sent."
					changed={isChanged('barcode_online_lookup')}
				>
					<div class="toggle-line">
						<Switch checked={bool('barcode_online_lookup')} disabled={!canManage} onCheckedChange={(v) => setBool('barcode_online_lookup', v)} aria-label="Look up unknown barcodes online" />
						<span>{bool('barcode_online_lookup') ? 'On' : 'Off — new products are entered by hand'}</span>
					</div>
					{#snippet hint()}Map global categories to yours in <a href="/catalog?tab=mappings" class="text-primary hover:underline">Catalog → Barcode categories</a>.{/snippet}
				</SettingRow>
				{#if bool('barcode_online_lookup')}
					<BarcodeProvidersCard {canManage} />
				{/if}
			</SettingsCard>

			<SettingsCard title="Receipt & invoice printing" description="Configure both Thermal receipt printers (58mm / 80mm) and standard A4 / Letter PDF invoices." icon={Printer}>
				<SettingRow label="Default print format" help="Which layout opens first in the print preview. Cashiers can always switch between Thermal and Normal PDF on the fly." changed={isChanged('print_default_format')}>
					<div class="seg" role="radiogroup" aria-label="Default print format">
						<button type="button" role="radio" aria-checked={form.print_default_format !== 'pdf'} class:seg-on={form.print_default_format !== 'pdf'} disabled={!canManage} onclick={() => (form.print_default_format = 'thermal')}>
							Thermal Receipt
						</button>
						<button type="button" role="radio" aria-checked={form.print_default_format === 'pdf'} class:seg-on={form.print_default_format === 'pdf'} disabled={!canManage} onclick={() => (form.print_default_format = 'pdf')}>
							Normal / PDF Invoice
						</button>
					</div>
				</SettingRow>
				<SettingRow label="Thermal roll width" help="Default paper width for thermal POS receipt printers." changed={isChanged('print_thermal_width')}>
					<div class="seg" role="radiogroup" aria-label="Thermal paper width">
						<button type="button" role="radio" aria-checked={form.print_thermal_width === '58mm'} class:seg-on={form.print_thermal_width === '58mm'} disabled={!canManage} onclick={() => (form.print_thermal_width = '58mm')}>
							58mm (Mobile)
						</button>
						<button type="button" role="radio" aria-checked={form.print_thermal_width !== '58mm'} class:seg-on={form.print_thermal_width !== '58mm'} disabled={!canManage} onclick={() => (form.print_thermal_width = '80mm')}>
							80mm (Counter)
						</button>
					</div>
				</SettingRow>
				<SettingRow label="Normal / PDF paper size" help="Standard sheet size for laser/inkjet printing and Save as PDF." changed={isChanged('print_pdf_paper_size')}>
					<div class="seg" role="radiogroup" aria-label="PDF paper size">
						<button type="button" role="radio" aria-checked={form.print_pdf_paper_size !== 'Letter'} class:seg-on={form.print_pdf_paper_size !== 'Letter'} disabled={!canManage} onclick={() => (form.print_pdf_paper_size = 'A4')}>
							A4 (210 × 297 mm)
						</button>
						<button type="button" role="radio" aria-checked={form.print_pdf_paper_size === 'Letter'} class:seg-on={form.print_pdf_paper_size === 'Letter'} disabled={!canManage} onclick={() => (form.print_pdf_paper_size = 'Letter')}>
							US Letter
						</button>
					</div>
				</SettingRow>
				<SettingRow label="Auto-open print preview after POS sale" help="Open the receipt / invoice print dialog immediately after checkout completes." changed={isChanged('print_auto_open_pos')}>
					<div class="toggle-line">
						<Switch checked={bool('print_auto_open_pos')} disabled={!canManage} onCheckedChange={(v) => setBool('print_auto_open_pos', v)} aria-label="Auto-open print preview after POS sale" />
						<span>{bool('print_auto_open_pos') ? 'Auto-open after checkout' : 'Manual only (print from Orders)'}</span>
					</div>
				</SettingRow>
				<SettingRow label="Invoice line details" help="Control whether SKU codes and VAT/tax percentages appear on printed lines." changed={isChanged('print_show_sku') || isChanged('print_show_tax_breakdown')}>
					<div class="flex flex-wrap items-center gap-5">
						<div class="toggle-line">
							<Switch checked={bool('print_show_sku')} disabled={!canManage} onCheckedChange={(v) => setBool('print_show_sku', v)} aria-label="Show SKU on receipts and invoices" />
							<span>Show SKU</span>
						</div>
						<div class="toggle-line">
							<Switch checked={bool('print_show_tax_breakdown')} disabled={!canManage} onCheckedChange={(v) => setBool('print_show_tax_breakdown', v)} aria-label="Show tax breakdown" />
							<span>Show Tax / VAT lines</span>
						</div>
					</div>
				</SettingRow>
				<SettingRow label="Store address" help="Printed in the header of both thermal receipts and A4/Letter PDF invoices." forId="s-print-addr" changed={isChanged('print_business_address')}>
					<Input id="s-print-addr" class="h-10" placeholder="e.g. 42 Nawabpur Road, Dhaka 1100" bind:value={form.print_business_address} disabled={!canManage} />
				</SettingRow>
				<SettingRow label="Store phone & Tax / BIN ID" help="Contact number and optional BIN / TIN / VAT registration shown on official tax invoices." forId="s-print-phone" changed={isChanged('print_business_phone') || isChanged('print_tax_id')}>
					<div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
						<Input id="s-print-phone" class="h-10" placeholder="Phone: +880 17..." bind:value={form.print_business_phone} disabled={!canManage} />
						<Input class="h-10 num-mono" placeholder="BIN / VAT / Tax ID (optional)" bind:value={form.print_tax_id} disabled={!canManage} />
					</div>
				</SettingRow>
				<SettingRow label="Header & footer notes" help="Optional tagline at the top and return policy / thank-you message at the bottom." forId="s-print-footer" changed={isChanged('print_header_note') || isChanged('print_footer_note')}>
					<div class="space-y-2">
						<Input class="h-10" placeholder="Header tagline (optional, e.g. Authorized Electrical & Hardware Distributor)" bind:value={form.print_header_note} disabled={!canManage} />
						<Textarea id="s-print-footer" class="min-h-[72px] text-sm" placeholder="Thank you for your business! Goods sold can be returned within 7 days with original invoice." bind:value={form.print_footer_note} disabled={!canManage} />
					</div>
				</SettingRow>
			</SettingsCard>

			<SettingsCard title="Order discounts" description="A discount on the whole cart (F4 at the till)." icon={Tags}>
				<SettingRow label="Allow order discounts" changed={isChanged('manual_discount_enabled')}>
					<div class="toggle-line">
						<Switch checked={bool('manual_discount_enabled')} disabled={!canManage} onCheckedChange={(v) => setBool('manual_discount_enabled', v)} aria-label="Allow order discounts" />
						<span>{bool('manual_discount_enabled') ? 'Cashiers can discount the cart' : 'Turned off'}</span>
					</div>
				</SettingRow>
				{#if bool('manual_discount_enabled')}
					<SettingRow label="Maximum discount" help="The largest cart discount a cashier can give." forId="s-md-max" changed={isChanged('manual_discount_max_percent')}>
						<div class="unit-input">
							<Input id="s-md-max" type="number" min="0" max="100" step="1" class="h-10 num-mono" bind:value={form.manual_discount_max_percent} disabled={!canManage} aria-invalid={!!errors.manual_discount_max_percent} />
							<span>% off</span>
						</div>
						{#snippet hint()}
							{#if errors.manual_discount_max_percent}<span class="field-err">{errors.manual_discount_max_percent}</span>
							{:else}Up to <span class="num-mono text-foreground">{money((2000 * (num('manual_discount_max_percent') || 0)) / 100)}</span> off a {money(2000, 0)} order.{/if}
						{/snippet}
					</SettingRow>
					<SettingRow label="Require a reason" changed={isChanged('manual_discount_require_reason')}>
						<div class="toggle-line">
							<Switch checked={bool('manual_discount_require_reason')} disabled={!canManage} onCheckedChange={(v) => setBool('manual_discount_require_reason', v)} aria-label="Require a reason for order discounts" />
							<span>{bool('manual_discount_require_reason') ? 'Reason required' : 'Optional'}</span>
						</div>
					</SettingRow>
				{/if}
			</SettingsCard>
		{:else if view === 'inventory'}
			<SettingsCard title="Selling price per batch" description="Different deliveries can carry different prices. Choose whether the till charges one catalog price or the price of the batch being handed over." icon={Tags}>
				<SettingRow label="Pricing mode" help="Batch pricing is how pharmacies and FMCG shops honour old stock at its old price (and printed MRP) while new stock sells at the new price." changed={isChanged('batch_pricing_mode')}>
					<div class="choice-grid">
						{#each [{ v: 'catalog', t: 'One catalog price', d: 'Every unit sells at the product price, whichever batch it came from.' }, { v: 'batch', t: 'Price by batch', d: 'Each batch keeps its own price. A sale across two batches is charged each at its price.' }] as o (o.v)}
							<button type="button" class="choice {form.batch_pricing_mode === o.v ? 'on' : ''}" disabled={!canManage} onclick={() => (form.batch_pricing_mode = o.v)}>
								<span class="choice-t">{o.t}</span><span class="choice-d">{o.d}</span>
							</button>
						{/each}
					</div>
					{#snippet hint()}
						{#if form.batch_pricing_mode === 'batch'}Example: 2 bags left at {money(120, 0)} and a new delivery at {money(130, 0)} — selling 3 charges <span class="num-mono text-foreground">{money(2 * 120 + 130, 0)}</span>, and profit uses each batch's real cost.{:else}Batches without their own price always use the catalog price.{/if}
					{/snippet}
				</SettingRow>
				<SettingRow label="Never above MRP" help="If a batch carries a printed MRP, the till will not charge more — even if the catalog price is higher. Manual prices above MRP are refused." changed={isChanged('batch_price_enforce_mrp')}>
					<div class="toggle-line">
						<Switch checked={bool('batch_price_enforce_mrp')} disabled={!canManage} onCheckedChange={(v) => setBool('batch_price_enforce_mrp', v)} aria-label="Cap price at MRP" />
						<span>{bool('batch_price_enforce_mrp') ? 'MRP is a hard ceiling' : 'MRP is shown only'}</span>
					</div>
				</SettingRow>
				<SettingRow label="Ask to reprice on receiving" help="When a delivery's cost differs from the last one, offer to set a new selling price for that batch (and optionally the catalog)." changed={isChanged('batch_reprice_prompt')}>
					<div class="toggle-line">
						<Switch checked={bool('batch_reprice_prompt')} disabled={!canManage} onCheckedChange={(v) => setBool('batch_reprice_prompt', v)} aria-label="Prompt to reprice" />
						<span>{bool('batch_reprice_prompt') ? 'Suggest a new price when cost changes' : 'Off'}</span>
					</div>
				</SettingRow>
			</SettingsCard>

			<SettingsCard title="Inventory costing" description="How the cost of what you sell is measured. This drives COGS, gross profit and the stock value on your balance sheet." icon={Scale}>
				<SettingRow label="Costing method" help="Allowed under IFRS (IAS 2) and BFRS. Switching applies from today; past sales keep the cost they were booked at." changed={isChanged('inventory_costing_method')}>
					<div class="choice-grid three">
						{#each [{ v: 'fefo', t: 'FEFO (FIFO cost)', d: 'Earliest-expiry stock leaves first and is costed at what that batch cost. Best for food, medicine, cosmetics.' }, { v: 'fifo', t: 'FIFO', d: 'Oldest delivery leaves first at its own cost. Best for non-perishables.' }, { v: 'wac', t: 'Weighted average', d: 'Every unit carries one moving average cost, recalculated on each delivery. Smooths price swings.' }] as o (o.v)}
							<button type="button" class="choice {form.inventory_costing_method === o.v ? 'on' : ''}" disabled={!canManage} onclick={() => (form.inventory_costing_method = o.v)}>
								<span class="choice-t">{o.t}</span><span class="choice-d">{o.d}</span>
							</button>
						{/each}
					</div>
					{#snippet hint()}
						<span class="block">Why no LIFO? IAS 2 (and BFRS, which adopts it) has banned LIFO since 2005 because it understates stock value; it is only allowed under US GAAP.</span>
						{#if form.inventory_costing_effective}<span class="block">Current method in effect since {form.inventory_costing_effective}.</span>{/if}
						{#if isChanged('inventory_costing_method') && form.inventory_costing_method === 'wac'}<span class="block text-amber-600">On save, all open batches are re-valued to one average cost per product. Total stock value does not change, and each batch's original buying price stays on record.</span>{/if}
					{/snippet}
				</SettingRow>
			</SettingsCard>
		{:else if view === 'warranty'}
			<SettingsCard title="Warranty" description="Certificates are issued automatically for every product with a warranty policy and can be looked up by invoice, serial/IMEI or phone." icon={ShieldCheck}>
				<SettingRow label="Issue warranties" help="Turn off to stop issuing new certificates. Existing ones stay valid." changed={isChanged('warranty_enabled')}>
					<div class="toggle-line">
						<Switch checked={bool('warranty_enabled')} disabled={!canManage} onCheckedChange={(v) => setBool('warranty_enabled', v)} aria-label="Issue warranties" />
						<span>{bool('warranty_enabled') ? 'Issued at checkout' : 'Paused'}</span>
					</div>
				</SettingRow>
				<SettingRow label="Default cover for new products" help="Pre-fills the warranty period when you create a product. Each product can change it." forId="s-wdays" changed={isChanged('warranty_default_days')}>
					<div class="unit-input">
						<Input id="s-wdays" type="number" min="0" max="3650" step="1" class="h-10 num-mono" bind:value={form.warranty_default_days} disabled={!canManage} />
						<span>days</span>
					</div>
				</SettingRow>
				<SettingRow label="Print on receipts & invoices" help="Adds the serial/IMEI, warranty number and expiry date under each covered item." changed={isChanged('warranty_print_on_receipt')}>
					<div class="toggle-line">
						<Switch checked={bool('warranty_print_on_receipt')} disabled={!canManage} onCheckedChange={(v) => setBool('warranty_print_on_receipt', v)} aria-label="Print warranty on receipts" />
						<span>{bool('warranty_print_on_receipt') ? 'Printed' : 'Not printed'}</span>
					</div>
				</SettingRow>
				<SettingRow label="Warranty terms" help="Printed at the bottom of receipts that include a covered item." forId="s-wterms" changed={isChanged('warranty_terms_footer')}>
					<Textarea id="s-wterms" rows={4} bind:value={form.warranty_terms_footer} disabled={!canManage} placeholder="e.g. Warranty void if seal is broken or the unit is physically/liquid damaged. Keep this receipt." />
				</SettingRow>
			</SettingsCard>
			<SettingsCard title="Claims desk" description="Run repairs and replacements from intake to hand-over." icon={Wrench}>
				<p class="px-1 text-sm text-muted-foreground">
					Replacements are issued from stock and booked to <strong>Warranty expense (5450)</strong>, or to <strong>Vendor claims receivable (1310)</strong> when the brand or supplier will reimburse you.
					<a class="text-primary hover:underline" href="/warranty?tab=claims">Open the claims desk →</a>
				</p>
			</SettingsCard>
		{:else if view === 'loyalty'}
			<SettingsCard title="Points" description="Customers with a profile earn points on every purchase." icon={HandCoins}>
				<SettingRow label="Points earned" help="Points per 1 unit of currency spent." forId="s-earn" changed={isChanged('loyalty_points_earning_rate')}>
					<div class="unit-input">
						<Input id="s-earn" type="number" min="0" step="0.1" class="h-10 num-mono" bind:value={form.loyalty_points_earning_rate} disabled={!canManage} aria-invalid={!!errors.loyalty_points_earning_rate} />
						<span>pts per {form.currency_symbol}1</span>
					</div>
					{#snippet hint()}{#if errors.loyalty_points_earning_rate}<span class="field-err">{errors.loyalty_points_earning_rate}</span>{/if}{/snippet}
				</SettingRow>
				<SettingRow label="Value of one point" help="How much one point is worth when a customer redeems it at checkout." forId="s-redeem" changed={isChanged('loyalty_points_redemption_rate')}>
					<div class="unit-input">
						<span class="pre">{form.currency_symbol}</span>
						<Input id="s-redeem" type="number" min="0" step="0.01" class="h-10 num-mono" bind:value={form.loyalty_points_redemption_rate} disabled={!canManage} aria-invalid={!!errors.loyalty_points_redemption_rate} />
						<span>per point</span>
					</div>
					{#snippet hint()}{#if errors.loyalty_points_redemption_rate}<span class="field-err">{errors.loyalty_points_redemption_rate}</span>{/if}{/snippet}
				</SettingRow>
				<div class="example">
					<span class="example-k">Example</span>
					A customer spends <strong>{money(loyaltyExample.spend, 0)}</strong>, earns
					<strong>{loyaltyExample.pts.toLocaleString()} points</strong>, worth
					<strong>{money(loyaltyExample.worth)}</strong> off a later visit
					<span class="text-muted-foreground">({loyaltyExample.pct.toFixed(1)}% back).</span>
				</div>
			</SettingsCard>

			<SettingsCard title="Tiers" description="Lifetime points needed to reach each tier." icon={Crown}>
				<div class="ladder" aria-label="Tier ladder">
					{#each tiers as tier, i (tier.name)}
						<div class="rung" data-tone={tier.tone}>
							<span class="rung-badge"><Crown class="h-4 w-4" /></span>
							<p class="rung-name">{tier.name}</p>
							{#if tier.key}
								<div class="unit-input mt-2">
									<Input type="number" min="0" step="50" class="h-9 num-mono" bind:value={form[tier.key]} disabled={!canManage} aria-label="{tier.name} threshold" aria-invalid={!!errors[tier.key]} />
									<span>pts</span>
								</div>
								{#if errors[tier.key]}<p class="field-err mt-1.5">{errors[tier.key]}</p>
								{:else if isChanged(tier.key)}<p class="mt-1.5 text-xs text-warning">Unsaved</p>{/if}
							{:else}
								<p class="mt-2 flex h-9 items-center text-sm text-muted-foreground">Everyone starts here</p>
							{/if}
							{#if i < tiers.length - 1}<span class="rung-arrow" aria-hidden="true"></span>{/if}
						</div>
					{/each}
				</div>
			</SettingsCard>
		{:else if view === 'policies'}
			<SettingsCard title="Returns" description="Applies to every new return request." icon={RotateCcw}>
				<SettingRow label="Return window" help="How many days after purchase an item can be returned. Use 0 for no returns." forId="s-ret" changed={isChanged('return_window_days')}>
					<div class="flex flex-wrap items-center gap-2">
						<div class="unit-input w-40">
							<Input id="s-ret" type="number" min="0" max="365" class="h-10 num-mono" bind:value={form.return_window_days} disabled={!canManage} aria-invalid={!!errors.return_window_days} />
							<span>days</span>
						</div>
						{#each [7, 14, 30, 60] as d (d)}
							<button type="button" class="chip" class:chip-on={num('return_window_days') === d} disabled={!canManage} onclick={() => (form.return_window_days = String(d))}>{d} days</button>
						{/each}
					</div>
					{#snippet hint()}
						{#if errors.return_window_days}<span class="field-err">{errors.return_window_days}</span>
						{:else if num('return_window_days') === 0}Returns are not accepted.
						{:else}A sale made today can be returned until <span class="text-foreground">{new Date(Date.now() + num('return_window_days') * 86400000).toLocaleDateString(form.locale || undefined, { day: 'numeric', month: 'long', year: 'numeric' })}</span>.{/if}
					{/snippet}
				</SettingRow>
			</SettingsCard>

			<SettingsCard title="Privacy policy" description="Published on the customer storefront." icon={Lock}>
				<div class="p-5 sm:p-6">
					<Textarea class="min-h-[220px] text-sm leading-relaxed" placeholder="Explain what customer data you collect and how you use it…" bind:value={form.privacy_policy} disabled={!canManage} />
					<p class="mt-2 flex justify-between text-xs text-muted-foreground">
						<span>{#if isChanged('privacy_policy')}<span class="text-warning">Unsaved changes</span>{/if}</span>
						<span class="num-mono">{form.privacy_policy.length.toLocaleString()} / 50,000</span>
					</p>
				</div>
			</SettingsCard>

			<SettingsCard title="Terms of service" description="Shown at checkout and printed on invoices." icon={ScrollText}>
				<div class="p-5 sm:p-6">
					<Textarea class="min-h-[220px] text-sm leading-relaxed" placeholder="Your terms of sale, warranty and liability…" bind:value={form.terms_of_service} disabled={!canManage} />
					<p class="mt-2 flex justify-between text-xs text-muted-foreground">
						<span>{#if isChanged('terms_of_service')}<span class="text-warning">Unsaved changes</span>{/if}</span>
						<span class="num-mono">{form.terms_of_service.length.toLocaleString()} / 50,000</span>
					</p>
				</div>
			</SettingsCard>
		{/if}

		{#if view === 'reports' && loaded}
			<SettingsCard title="Schedule" description="Each report covers the last full day, week (Mon–Sun) or month, in your business timezone." icon={CalendarClock}>
				<SettingRow label="Send scheduled reports" help="Sales (revenue, profit, orders, items, top products, payments) and purchases (stock received, purchase orders), compared with the previous period." changed={isChanged('report_schedule_enabled')}>
					<div class="toggle-line">
						<Switch checked={form.report_schedule_enabled === 'true'} disabled={!canManage} onCheckedChange={(v) => setBool('report_schedule_enabled', v)} aria-label="Send scheduled reports" />
						<span>{form.report_schedule_enabled === 'true' ? 'On' : 'Off'}</span>
					</div>
				</SettingRow>
				<SettingRow label="How often" changed={isChanged('report_frequency')}>
					<div class="seg" role="radiogroup" aria-label="Report frequency">
						{#each [['daily', 'Every day'], ['weekly', 'Every week'], ['monthly', 'Every month']] as [v, l] (v)}
							<button type="button" role="radio" aria-checked={form.report_frequency === v} class:seg-on={form.report_frequency === v} disabled={!canManage} onclick={() => (form.report_frequency = v)}>{l}</button>
						{/each}
					</div>
					{#snippet hint()}
						{#if form.report_frequency === 'daily'}Covers yesterday.{:else if form.report_frequency === 'weekly'}Covers last Monday to Sunday.{:else}Covers last calendar month.{/if}
					{/snippet}
				</SettingRow>
				{#if form.report_frequency === 'weekly'}
					<SettingRow label="Send on" changed={isChanged('report_weekday')}>
						<Select options={[['1', 'Monday'], ['2', 'Tuesday'], ['3', 'Wednesday'], ['4', 'Thursday'], ['5', 'Friday'], ['6', 'Saturday'], ['7', 'Sunday']].map(([value, label]) => ({ value, label }))} bind:value={form.report_weekday} disabled={!canManage} />
					</SettingRow>
				{:else if form.report_frequency === 'monthly'}
					<SettingRow label="Send on day" help="Days 29–31 aren't offered so every month gets a report." changed={isChanged('report_month_day')}>
						<Select options={Array.from({ length: 28 }, (_, i) => ({ value: String(i + 1), label: `Day ${i + 1}` }))} bind:value={form.report_month_day} disabled={!canManage} />
					</SettingRow>
				{/if}
				<SettingRow label="Send at" help="Business time ({form.timezone})." forId="rep-time" changed={isChanged('report_send_time')}>
					<Input id="rep-time" type="time" class="h-10 w-36 num-mono" bind:value={form.report_send_time} disabled={!canManage} />
				</SettingRow>
			</SettingsCard>

			<SettingsCard title="Delivery" description="Choose how reports reach you." icon={Send}>
				<SettingRow label="In the app" help="A notification for everyone who can view sales reports. It opens the full report." changed={isChanged('report_channel_in_app')}>
					<div class="toggle-line">
						<Switch checked={form.report_channel_in_app === 'true'} disabled={!canManage} onCheckedChange={(v) => setBool('report_channel_in_app', v)} aria-label="Deliver in the app" />
						<span>{form.report_channel_in_app === 'true' ? 'Notify in the app' : 'Off'}</span>
					</div>
				</SettingRow>
				<SettingRow label="By email" changed={isChanged('report_channel_email')}>
					<div class="toggle-line">
						<Switch checked={form.report_channel_email === 'true'} disabled={!canManage} onCheckedChange={(v) => setBool('report_channel_email', v)} aria-label="Deliver by email" />
						<span>{form.report_channel_email === 'true' ? 'Email the report' : 'Off'}</span>
					</div>
				</SettingRow>
				{#if form.report_channel_email === 'true'}
					<SettingRow label="Email to" help="Separate addresses with commas." forId="rep-mail" changed={isChanged('report_email_recipients')} wide>
						<Input id="rep-mail" class="h-10" placeholder="owner@shop.com, manager@shop.com" bind:value={form.report_email_recipients} disabled={!canManage} aria-invalid={!!errors.report_email_recipients} />
						{#snippet hint()}{#if errors.report_email_recipients}<span class="field-err">{errors.report_email_recipients}</span>{/if}{/snippet}
					</SettingRow>
				{/if}
				<SettingRow label="Try it" help="Generates the report for the last full period and sends it with the saved settings.">
					<div class="flex flex-wrap items-center gap-2">
						<Button variant="outline" class="h-9 gap-1.5" disabled={!canManage || sendingTest || dirtyCount > 0} onclick={sendTestReport}>
							{#if sendingTest}<Loader2 class="h-4 w-4 animate-spin" />{:else}<Send class="h-4 w-4" />{/if} Send a {form.report_frequency === 'daily' ? 'daily' : form.report_frequency === 'weekly' ? 'weekly' : 'monthly'} report now
						</Button>
						<a href="/reports?view=periodic" class="text-sm text-primary hover:underline">Report history →</a>
					</div>
					{#snippet hint()}{#if dirtyCount > 0}Save your changes first.{/if}{/snippet}
				</SettingRow>
			</SettingsCard>
		{/if}

		<!-- Kept mounted so AI edits survive moving between sections. -->
		<div class:hidden={view !== 'ai'}>
			<AISettings bind:this={aiPanel} bind:dirty={aiDirty} {canManage} />
		</div>

		{#if view === 'templates'}
			<TemplateStudio {canManage} />
		{/if}

		{#if view === 'notifications'}
			<SettingsCard title="Stock alerts I receive" description="Changes apply to your account only and save straight away." icon={Bell}>
				{#if subsLoading}
					<div class="flex items-center justify-center gap-2 py-12 text-sm text-muted-foreground"><Loader2 class="h-4 w-4 animate-spin" /> Loading…</div>
				{:else}
					{#each ALERT_TYPES as a (a.value)}
						<SettingRow label={a.label} help={a.help}>
							<div class="toggle-line">
								<Switch checked={subscriptions[a.value] ?? true} onCheckedChange={(v) => toggleSubscription(a.value, v)} aria-label="{a.label} alerts" />
								<span>{(subscriptions[a.value] ?? true) ? 'Notify me' : 'Muted'}</span>
							</div>
						</SettingRow>
					{/each}
				{/if}
			</SettingsCard>
			<p class="px-1 text-sm text-muted-foreground">
				Which roles receive each alert type, and per-product thresholds, are set in
				<a href="/alerts?view=routing" class="text-primary hover:underline">Notifications → Alert Routing</a>.
			</p>
		{:else if view === 'security'}
			<SettingsCard title="Two-step verification" description="Protect your account with an authenticator app code after your password." icon={ShieldCheck}>
				{#snippet actions()}
					<Button variant="outline" class="h-9 px-4" onclick={() => goto('/mfa/setup')}>Manage</Button>
				{/snippet}
				<p class="px-6 py-4 text-sm text-muted-foreground">
					Works with Google Authenticator, Microsoft Authenticator, 1Password and similar apps.
				</p>
			</SettingsCard>
			<RoleManager />
		{/if}
	</div>
</div>

{#if canManage && dirtyCount > 0}
	<div class="savebar" role="region" aria-label="Unsaved changes">
		<div class="savebar-inner">
			<span class="savebar-dot" aria-hidden="true"></span>
			<p class="min-w-0 flex-1 text-sm">
				<strong>{dirtyCount} unsaved {dirtyCount === 1 ? 'change' : 'changes'}</strong>
				{#if errorCount}<span class="ml-1 text-destructive">· {errorCount} to fix</span>{/if}
			</p>
			<Button variant="ghost" class="h-9 gap-1.5 px-3" onclick={discardAll} disabled={saving}>
				<Undo2 class="h-4 w-4" /> Discard
			</Button>
			<Button class="h-9 gap-1.5 px-4" onclick={saveAll} disabled={saving || errorCount > 0}>
				{#if saving}<Loader2 class="h-4 w-4 animate-spin" />{:else}<Save class="h-4 w-4" />{/if}
				Save changes
			</Button>
		</div>
	</div>
{/if}

<Dialog.Root bind:open={broadcastOpen}>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header>
			<Dialog.Title class="flex items-center gap-2"><Megaphone class="h-5 w-5 text-primary" /> Broadcast to everyone</Dialog.Title>
			<Dialog.Description>Appears in every user's notification centre straight away.</Dialog.Description>
		</Dialog.Header>
		<div class="space-y-4 py-2">
			<div class="space-y-1.5">
				<label for="b-title" class="text-sm font-medium">Title</label>
				<Input id="b-title" class="h-10" bind:value={broadcastForm.title} placeholder="e.g. Stock count on Friday" />
			</div>
			<div class="space-y-1.5">
				<label for="b-msg" class="text-sm font-medium">Message</label>
				<Textarea id="b-msg" bind:value={broadcastForm.message} rows={4} placeholder="What does everyone need to know?" />
			</div>
			<div class="space-y-1.5">
				<span class="text-sm font-medium">Type</span>
				<Select options={[{ value: 'SYSTEM', label: 'System' }, { value: 'ALERT', label: 'Alert' }, { value: 'INFO', label: 'Info' }]} bind:value={broadcastForm.type} />
			</div>
		</div>
		<Dialog.Footer>
			<Button variant="outline" onclick={() => (broadcastOpen = false)}>Cancel</Button>
			<Button class="gap-1.5" onclick={sendBroadcast} disabled={broadcastSending}>
				{#if broadcastSending}<Loader2 class="h-4 w-4 animate-spin" />{:else}<Send class="h-4 w-4" />{/if}
				Send
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<style>
	.ro-banner {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin-top: 1rem;
		padding: 0.625rem 0.875rem;
		border-radius: var(--radius-md);
		font-size: 0.8125rem;
		color: hsl(var(--info));
		background: hsl(var(--info) / 0.08);
	}
	.seg {
		display: inline-flex;
		gap: 0.25rem;
		padding: 0.25rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.7);
	}
	.seg button {
		height: 2rem;
		padding: 0 0.875rem;
		border-radius: var(--radius-sm);
		font-size: 0.8125rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
	}
	.seg .seg-on {
		color: hsl(var(--foreground));
		background: hsl(var(--card));
		box-shadow: var(--shadow-sm);
	}
	.unit-input {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	.unit-input > span {
		flex: none;
		font-size: 0.8125rem;
		color: hsl(var(--muted-foreground));
		white-space: nowrap;
	}
	.unit-input :global(input) {
		max-width: 9rem;
	}
	.choice-grid {
		display: grid;
		gap: 0.5rem;
		grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr));
	}
	.choice {
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
		text-align: left;
		border: 1px solid hsl(var(--border));
		border-radius: 0.75rem;
		padding: 0.7rem 0.85rem;
		background: hsl(var(--background));
		transition: border-color 0.15s, box-shadow 0.15s, background 0.15s;
	}
	.choice:hover:not(:disabled) {
		border-color: hsl(var(--primary) / 0.5);
	}
	.choice.on {
		border-color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.06);
		box-shadow: 0 0 0 3px hsl(var(--primary) / 0.12);
	}
	.choice:disabled {
		opacity: 0.6;
		cursor: not-allowed;
	}
	.choice-t {
		font-size: 0.85rem;
		font-weight: 600;
	}
	.choice-d {
		font-size: 0.75rem;
		line-height: 1.35;
		color: hsl(var(--muted-foreground));
	}
	.toggle-line {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		min-height: 2.5rem;
		font-size: 0.875rem;
		color: hsl(var(--muted-foreground));
	}
	.field-err {
		color: hsl(var(--destructive));
	}
	.example {
		margin: 0 1.5rem 1.25rem;
		padding: 0.875rem 1rem;
		border-radius: var(--radius-md);
		font-size: 0.875rem;
		background: hsl(var(--primary) / 0.05);
		box-shadow: inset 0 0 0 1px hsl(var(--primary) / 0.14);
	}
	.example-k {
		margin-right: 0.375rem;
		font-size: 0.6875rem;
		font-weight: 700;
		letter-spacing: 0.05em;
		text-transform: uppercase;
		color: hsl(var(--primary));
	}
	.ladder {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 0.875rem;
		padding: 1.25rem 1.5rem 1.5rem;
	}
	.rung {
		position: relative;
		padding: 1rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--background) / 0.6);
		box-shadow: inset 0 0 0 1px hsl(var(--border));
	}
	.rung-badge {
		display: grid;
		place-items: center;
		width: 2rem;
		height: 2rem;
		border-radius: 999px;
		color: var(--tier);
		background: color-mix(in srgb, var(--tier) 16%, transparent);
	}
	.rung[data-tone='bronze'] {
		--tier: #b87333;
	}
	.rung[data-tone='silver'] {
		--tier: #8a94a6;
	}
	.rung[data-tone='gold'] {
		--tier: #c9a227;
	}
	.rung[data-tone='platinum'] {
		--tier: #6d7fd1;
	}
	.rung-name {
		margin-top: 0.625rem;
		font-size: 0.875rem;
		font-weight: 650;
	}
	.rung-arrow {
		position: absolute;
		top: 50%;
		right: -0.6875rem;
		width: 0.5rem;
		height: 0.5rem;
		border-top: 2px solid hsl(var(--border));
		border-right: 2px solid hsl(var(--border));
		transform: translateY(-50%) rotate(45deg);
	}
	.chip {
		height: 2rem;
		padding: 0 0.75rem;
		border-radius: 999px;
		font-size: 0.75rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
		box-shadow: inset 0 0 0 1px hsl(var(--border));
	}
	.chip:hover:not(:disabled) {
		color: hsl(var(--foreground));
		background: hsl(var(--muted));
	}
	.chip-on {
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
		box-shadow: inset 0 0 0 1px hsl(var(--primary) / 0.35);
	}
	.savebar {
		position: fixed;
		inset: auto 0 1.25rem 0;
		z-index: 60;
		display: flex;
		justify-content: center;
		padding: 0 1rem;
		pointer-events: none;
		animation: savebar-in 220ms cubic-bezier(0.2, 0.8, 0.2, 1);
	}
	.savebar-inner {
		display: flex;
		align-items: center;
		gap: 0.625rem;
		width: min(40rem, 100%);
		padding: 0.5rem 0.5rem 0.5rem 1rem;
		border-radius: 999px;
		background: hsl(var(--popover));
		box-shadow:
			var(--shadow-lg),
			0 0 0 1px hsl(var(--border));
		pointer-events: auto;
	}
	.savebar-dot {
		width: 0.5rem;
		height: 0.5rem;
		flex: none;
		border-radius: 999px;
		background: hsl(var(--warning));
		box-shadow: 0 0 0 4px hsl(var(--warning) / 0.2);
	}
	@keyframes savebar-in {
		from {
			opacity: 0;
			transform: translateY(12px);
		}
	}
	@media (max-width: 767px) {
		.ladder {
			grid-template-columns: repeat(2, minmax(0, 1fr));
			padding: 1rem 1.125rem 1.25rem;
		}
		.rung-arrow {
			display: none;
		}
		.example {
			margin: 0 1.125rem 1rem;
		}
		.savebar-inner {
			border-radius: var(--radius-lg);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.savebar {
			animation: none;
		}
	}
</style>
