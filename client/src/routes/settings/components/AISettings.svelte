<!-- Settings → AI & Automation. Edits stay local until the page's save bar
     calls save(); `dirty` reports how many things changed. API keys are
     write-only: the server only tells us whether one is stored. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import {
		BrainCircuit,
		Cloud,
		Cpu,
		Plug,
		CircleCheck,
		CircleAlert,
		CircleX,
		Loader2,
		KeyRound,
		ExternalLink,
		RefreshCw,
		Sparkles,
		LineChart,
		HeartPulse,
		Sunrise,
		Bot,
		ShieldCheck,
		SlidersHorizontal,
		Route,
		Trash2,
		Zap
	} from 'lucide-svelte';
	import { settingsApi } from '$lib/api/settings';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Switch } from '$lib/components/ui/switch';
	import { Select } from '$lib/components/ui/select';
	import * as Dialog from '$lib/components/ui/dialog';
	import SettingsCard from './SettingsCard.svelte';
	import SettingRow from './SettingRow.svelte';
	import type {
		AIConfig,
		AIFeatures,
		AIProviderConfig,
		AIProviderPreset,
		AIServiceStatus,
		AITestResult
	} from '$lib/ai-types';

	let {
		dirty = $bindable(0),
		canManage = false
	}: { dirty?: number; canManage?: boolean } = $props();

	let loading = $state(true);
	let loadError = $state('');
	let presets = $state<AIProviderPreset[]>([]);
	let service = $state<AIServiceStatus | null>(null);
	let cfg = $state<AIConfig | null>(null);
	let savedJSON = $state('');
	let wake = $state('07:00');
	let savedWake = $state('07:00');
	let pendingKeys = $state<Record<string, string>>({});
	let clearKeys = $state<string[]>([]);

	const FEATURES: { key: keyof AIFeatures; label: string; help: string; icon: any; off: string }[] = [
		{
			key: 'insights',
			label: 'Business insights',
			help: 'Plain-language answers and summaries on dashboards and reports.',
			icon: Sparkles,
			off: 'Insight panels stay hidden.'
		},
		{
			key: 'forecasting',
			label: 'Demand forecasting',
			help: 'Refines the statistical sales forecast with seasonality and recent momentum.',
			icon: LineChart,
			off: 'Forecasts still run on the statistical model.'
		},
		{
			key: 'churn',
			label: 'Customer churn prediction',
			help: 'Scores how likely a customer is to stop buying and suggests a retention offer.',
			icon: HeartPulse,
			off: 'Scores come from the built-in RFM rules.'
		},
		{
			key: 'briefing',
			label: 'Morning briefing',
			help: "Each morning, reviews yesterday's sales and open stock alerts and notifies managers.",
			icon: Sunrise,
			off: 'No briefing is sent.'
		},
		{
			key: 'agent',
			label: 'Inventory agent',
			help: 'Lets the assistant look up stock and suppliers and draft purchase orders on request.',
			icon: Bot,
			off: 'Agent requests are refused.'
		}
	];

	const presetOf = (kind: string) => presets.find((p) => p.kind === kind);
	const providerOf = (kind: string) => cfg?.providers.find((p) => p.kind === kind);
	const nameOf = (kind: string) => presetOf(kind)?.label ?? kind;

	function snapshot(c: AIConfig) {
		return JSON.stringify({
			enabled: c.enabled,
			primary: c.primary,
			fallback: c.fallback,
			providers: [...c.providers]
				.map(({ kind, baseUrl, model }) => ({ kind, baseUrl, model }))
				.sort((a, b) => a.kind.localeCompare(b.kind)),
			features: c.features,
			temperature: c.temperature,
			timeoutSeconds: c.timeoutSeconds
		});
	}

	$effect(() => {
		if (!cfg) {
			dirty = 0;
			return;
		}
		let n = snapshot(cfg) !== savedJSON ? 1 : 0;
		n += Object.values(pendingKeys).filter((v) => v.trim()).length;
		n += clearKeys.length;
		if (wake !== savedWake) n += 1;
		dirty = n;
	});

	async function load() {
		loading = true;
		loadError = '';
		try {
			const [data, all] = await Promise.all([settingsApi.getAI(), settingsApi.getSettings()]);
			presets = data.presets;
			service = data.service;
			applyConfig(data.config);
			const w = Object.values(all ?? {})
				.flat()
				.find((s: any) => s.Key === 'ai_wake_up_time') as any;
			wake = savedWake = w?.Value || '07:00';
		} catch (e: any) {
			loadError = e?.response?.data?.error || 'Could not load AI settings.';
		} finally {
			loading = false;
		}
	}

	function applyConfig(c: AIConfig) {
		const copy: AIConfig = JSON.parse(JSON.stringify(c));
		copy.providers ??= [];
		cfg = copy;
		savedJSON = snapshot(copy);
		pendingKeys = {};
		clearKeys = [];
	}

	let checking = $state(false);
	let check = $state<{ ok: boolean; provider?: string; latencyMs: number; reply?: string; error?: string } | null>(null);
	async function runLiveCheck() {
		checking = true;
		check = null;
		try {
			check = await settingsApi.checkAI();
		} catch (e: any) {
			check = { ok: false, latencyMs: 0, error: e?.response?.data?.error || 'Check failed' };
		} finally {
			checking = false;
			void refreshStatus();
		}
	}

	async function refreshStatus() {
		try {
			service = (await settingsApi.getAI()).service;
		} catch {
			/* keep last status */
		}
	}

	/** Persist everything. Called by the page save bar. */
	export async function save(): Promise<boolean> {
		if (!cfg || dirty === 0) return true;
		if (cfg.enabled && !providerOf(cfg.primary)) {
			toast.error('Choose a primary AI provider, or turn AI off.');
			return false;
		}
		try {
			if (snapshot(cfg) !== savedJSON || Object.keys(pendingKeys).length || clearKeys.length) {
				const keys = Object.fromEntries(
					Object.entries(pendingKeys).filter(([k, v]) => v.trim() && providerOf(k))
				);
				const res = await settingsApi.saveAI(cfg, keys, clearKeys);
				applyConfig(res.config);
			}
			if (wake !== savedWake) {
				await settingsApi.updateSetting('ai_wake_up_time', wake);
				savedWake = wake;
			}
			// The AI service reloads settings within a minute; refresh its status shortly.
			setTimeout(refreshStatus, 1500);
			return true;
		} catch (e: any) {
			toast.error('AI settings were not saved', {
				description: e?.response?.data?.error || e?.message
			});
			return false;
		}
	}

	export function discard() {
		if (!savedJSON) return;
		const c = JSON.parse(savedJSON);
		cfg = {
			...c,
			providers: c.providers.map((p: AIProviderConfig) => ({
				...p,
				hasKey: cfg?.providers.find((x) => x.kind === p.kind)?.hasKey,
				keyHint: cfg?.providers.find((x) => x.kind === p.kind)?.keyHint
			})),
			configured: cfg?.configured
		};
		pendingKeys = {};
		clearKeys = [];
		wake = savedWake;
	}

	onMount(load);

	// ---------- status ----------
	const live = $derived(service?.details);
	const usingEnv = $derived(cfg && !cfg.configured);
	const statusTone = $derived.by(() => {
		if (!cfg) return 'muted';
		if (!cfg.enabled) return 'muted';
		if (!service?.reachable) return 'danger';
		if (live?.lastCall && (!live.lastCall.ok || live.lastCall.fallback)) return 'warning';
		return 'success';
	});
	const statusTitle = $derived.by(() => {
		if (!cfg) return '';
		if (!cfg.enabled) return 'AI features are off';
		if (!service?.reachable) return 'AI service is not reachable';
		if (live?.lastCall && !live.lastCall.ok) return 'Last AI request failed';
		if (live?.lastCall?.fallback) return 'Running on the fallback provider';
		return 'AI is on and working';
	});

	function ago(iso?: string) {
		if (!iso) return '';
		const s = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000));
		if (s < 60) return `${s}s ago`;
		if (s < 3600) return `${Math.round(s / 60)} min ago`;
		if (s < 86400) return `${Math.round(s / 3600)} h ago`;
		return new Date(iso).toLocaleDateString();
	}
	function timeOf(iso?: string | null) {
		return iso ? new Date(iso).toLocaleString(undefined, { weekday: 'short', hour: 'numeric', minute: '2-digit' }) : '';
	}

	// ---------- providers ----------
	const groups = $derived([
		{ id: 'cloud', title: 'Cloud providers', sub: 'Hosted models. Data is sent to the provider.', icon: Cloud },
		{ id: 'local', title: 'On-device', sub: 'Runs on your own computer or server. Data stays here.', icon: Cpu },
		{ id: 'custom', title: 'Custom endpoint', sub: 'Any OpenAI-compatible server.', icon: Plug }
	]);
	const routeOptions = $derived(
		(cfg?.providers ?? []).map((p) => ({ value: p.kind, label: `${nameOf(p.kind)} · ${p.model}` }))
	);
	const fallbackOptions = $derived([
		{ value: '', label: 'No fallback' },
		...routeOptions.filter((o) => o.value !== cfg?.primary)
	]);

	function roleOf(kind: string): 'primary' | 'fallback' | null {
		if (cfg?.primary === kind) return 'primary';
		if (cfg?.fallback === kind) return 'fallback';
		return null;
	}
	function keyState(kind: string) {
		const p = providerOf(kind);
		if (pendingKeys[kind]?.trim()) return 'new';
		if (clearKeys.includes(kind)) return 'removed';
		return p?.hasKey ? 'stored' : 'none';
	}

	// ---------- provider dialog ----------
	let dlgOpen = $state(false);
	let draft = $state<AIProviderConfig>({ kind: '', baseUrl: '', model: '' });
	let draftKey = $state('');
	let draftRemoveKey = $state(false);
	let draftIsNew = $state(false);
	let testing = $state(false);
	let testResult = $state<AITestResult | null>(null);
	let models = $state<string[]>([]);
	let loadingModels = $state(false);
	let modelsNote = $state('');
	const draftPreset = $derived(presetOf(draft.kind));
	const draftExisting = $derived(providerOf(draft.kind));
	// A saved key is only ever used with the endpoint it was saved for, so
	// changing the endpoint needs the key entered again.
	const sameEndpoint = $derived(
		!!draftExisting && draftExisting.baseUrl.trim().replace(/\/+$/, '').toLowerCase() === draft.baseUrl.trim().replace(/\/+$/, '').toLowerCase()
	);
	const draftKeyMissing = $derived(
		!!draftPreset?.needsKey &&
			!draftKey.trim() &&
			(!draftExisting?.hasKey || draftRemoveKey || !sameEndpoint) &&
			!live?.environmentKeys?.includes(draft.kind)
	);

	const envKeyOnly = $derived(
		!!draftPreset?.needsKey &&
			!draftKey.trim() &&
			(!draftExisting?.hasKey || draftRemoveKey) &&
			!!live?.environmentKeys?.includes(draft.kind)
	);

	function openProvider(kind: string) {
		const preset = presetOf(kind)!;
		const existing = providerOf(kind);
		draftIsNew = !existing;
		draft = existing
			? { kind, baseUrl: existing.baseUrl, model: existing.model }
			: { kind, baseUrl: preset.baseUrl, model: preset.defaultModel };
		draftKey = pendingKeys[kind] ?? '';
		draftRemoveKey = clearKeys.includes(kind);
		testResult = null;
		models = preset.models ?? [];
		modelsNote = '';
		dlgOpen = true;
		if (preset.category === 'local') void loadModels();
	}

	async function runTest() {
		testing = true;
		testResult = null;
		try {
			testResult = await settingsApi.testAI(
				{ kind: draft.kind, baseUrl: draft.baseUrl, model: draft.model },
				draftRemoveKey ? '' : draftKey
			);
		} catch (e: any) {
			testResult = { ok: false, latencyMs: 0, model: draft.model, error: e?.response?.data?.error || 'Request failed' };
		} finally {
			testing = false;
		}
	}

	async function loadModels() {
		loadingModels = true;
		modelsNote = '';
		try {
			const res = await settingsApi.listAIModels(
				{ kind: draft.kind, baseUrl: draft.baseUrl, model: draft.model },
				draftKey
			);
			if (res.error) {
				modelsNote = res.error;
			} else if (res.models.length) {
				models = res.models;
				modelsNote = `${res.models.length} model${res.models.length === 1 ? '' : 's'} available`;
				if (draftIsNew && !res.models.includes(draft.model)) draft.model = res.models[0];
			} else {
				modelsNote = 'The endpoint returned no models.';
			}
		} catch {
			modelsNote = 'Could not read the model list.';
		} finally {
			loadingModels = false;
		}
	}

	function applyProvider() {
		if (!cfg) return;
		const entry: AIProviderConfig = {
			kind: draft.kind,
			baseUrl: draft.baseUrl.trim(),
			model: draft.model.trim(),
			hasKey: draftExisting?.hasKey,
			keyHint: draftExisting?.keyHint
		};
		const idx = cfg.providers.findIndex((p) => p.kind === draft.kind);
		if (idx >= 0) cfg.providers[idx] = entry;
		else cfg.providers = [...cfg.providers, entry];

		if (draftKey.trim()) pendingKeys = { ...pendingKeys, [draft.kind]: draftKey.trim() };
		else {
			const { [draft.kind]: _, ...rest } = pendingKeys;
			pendingKeys = rest;
		}
		clearKeys = draftRemoveKey
			? [...new Set([...clearKeys, draft.kind])]
			: clearKeys.filter((k) => k !== draft.kind);

		if (!cfg.primary || !providerOf(cfg.primary)) cfg.primary = draft.kind;
		dlgOpen = false;
	}

	function removeProvider() {
		if (!cfg) return;
		const kind = draft.kind;
		const hadKey = !!draftExisting?.hasKey;
		cfg.providers = cfg.providers.filter((p) => p.kind !== kind);
		if (cfg.primary === kind) cfg.primary = cfg.fallback && cfg.fallback !== kind ? cfg.fallback : (cfg.providers[0]?.kind ?? '');
		if (cfg.fallback === kind || cfg.fallback === cfg.primary) cfg.fallback = '';
		const { [kind]: _, ...rest } = pendingKeys;
		pendingKeys = rest;
		if (hadKey) clearKeys = [...new Set([...clearKeys, kind])];
		dlgOpen = false;
	}

	function makePrimary(kind: string) {
		if (!cfg) return;
		if (cfg.fallback === kind) cfg.fallback = cfg.primary;
		cfg.primary = kind;
	}
	function makeFallback(kind: string) {
		if (!cfg || cfg.primary === kind) return;
		cfg.fallback = cfg.fallback === kind ? '' : kind;
	}
	const tempLabel = $derived(
		!cfg ? '' : cfg.temperature <= 0.2 ? 'Precise' : cfg.temperature <= 0.6 ? 'Balanced' : 'Creative'
	);
</script>

{#if loading}
	<div class="panel flex items-center justify-center gap-2 py-20 text-sm text-muted-foreground">
		<Loader2 class="h-4 w-4 animate-spin" /> Loading AI settings…
	</div>
{:else if loadError || !cfg}
	<div class="panel flex flex-col items-center gap-3 py-16 text-center">
		<CircleAlert class="h-6 w-6 text-destructive" />
		<p class="text-sm text-muted-foreground">{loadError}</p>
		<Button variant="outline" onclick={load}>Try again</Button>
	</div>
{:else}
	<div class="space-y-5">
		<!-- Status -->
		<section class="ai-hero panel" data-tone={statusTone}>
			<div class="ai-hero-main">
				<span class="ai-hero-icon"><BrainCircuit class="h-6 w-6" /></span>
				<div class="min-w-0 flex-1">
					<p class="ai-hero-title">
						<span class="ai-pulse" aria-hidden="true"></span>
						{statusTitle}
					</p>
					{#if cfg.enabled && providerOf(cfg.primary)}
						<p class="mt-1 text-sm text-muted-foreground">
							Answers come from <strong class="text-foreground">{nameOf(cfg.primary)}</strong>
							<span class="num-mono">({providerOf(cfg.primary)?.model})</span>{#if cfg.fallback && providerOf(cfg.fallback)}, falling back to
								<strong class="text-foreground">{nameOf(cfg.fallback)}</strong> if it fails{/if}.
						</p>
					{:else if cfg.enabled}
						<p class="mt-1 text-sm text-muted-foreground">Set up a provider below to start using AI.</p>
					{:else}
						<p class="mt-1 text-sm text-muted-foreground">
							Forecasts and churn scores use built-in statistical models. No data leaves this system.
						</p>
					{/if}
					{#if usingEnv}
						<p class="ai-env">
							<KeyRound class="h-3.5 w-3.5" /> Currently using the Z.AI key from the server's environment
							file. Save here to manage providers from this screen.
						</p>
					{/if}
				</div>
				<label class="ai-master">
					<span class="text-sm font-medium">{cfg.enabled ? 'On' : 'Off'}</span>
					<Switch
						checked={cfg.enabled}
						disabled={!canManage}
						aria-label="Enable AI features"
						onCheckedChange={(v) => cfg && (cfg.enabled = v)}
					/>
				</label>
			</div>
			<dl class="ai-stats">
				<div>
					<dt>AI service</dt>
					<dd class:text-destructive={!service?.reachable}>
						{#if service?.reachable}<CircleCheck class="h-3.5 w-3.5 text-success" /> Connected{:else}<CircleX class="h-3.5 w-3.5" /> {service?.error || 'Unreachable'}{/if}
					</dd>
				</div>
				<div>
					<dt>Last request</dt>
					<dd>
						{#if live?.lastCall}
							{#if live.lastCall.ok}<CircleCheck class="h-3.5 w-3.5 text-success" />{:else}<CircleX class="h-3.5 w-3.5 text-destructive" />{/if}
							<span class="truncate">{live.lastCall.feature} · {(live.lastCall.latency_ms / 1000).toFixed(1)}s · {ago(live.lastCall.at)}</span>
						{:else}
							<span class="text-muted-foreground">None since restart</span>
						{/if}
					</dd>
				</div>
				<div>
					<dt>Next briefing</dt>
					<dd>
						{#if cfg.enabled && cfg.features.briefing && live?.nextBriefing}{timeOf(live.nextBriefing)}{:else}<span class="text-muted-foreground">Off</span>{/if}
					</dd>
				</div>
				<button type="button" class="ai-refresh" onclick={refreshStatus} aria-label="Refresh status">
					<RefreshCw class="h-3.5 w-3.5" />
				</button>
			</dl>
			<div class="ai-check">
				<Button
					variant="outline"
					class="h-8 gap-1.5 px-3 text-xs"
					onclick={runLiveCheck}
					disabled={checking || !canManage || dirty > 0}
					title={dirty > 0 ? 'Save your changes first' : 'Send a test prompt through the saved route'}
				>
					{#if checking}<Loader2 class="h-3.5 w-3.5 animate-spin" />{:else}<Zap class="h-3.5 w-3.5" />{/if}
					Run live check
				</Button>
				<p class="min-w-0 flex-1 text-xs">
					{#if checking}
						<span class="text-muted-foreground">Sending a test prompt through your saved providers…</span>
					{:else if check?.ok}
						<span class="text-success">Answered by <strong>{check.provider}</strong> in {(check.latencyMs / 1000).toFixed(1)}s.</span>
						{#if check.reply}<span class="text-muted-foreground"> Reply: “{check.reply}”</span>{/if}
					{:else if check}
						<span class="break-words text-destructive">{check.error}</span>
					{:else if dirty > 0}
						<span class="text-muted-foreground">Save your changes to check them live.</span>
					{:else}
						<span class="text-muted-foreground">Checks the real route the AI service uses, including fallback.</span>
					{/if}
				</p>
			</div>
			{#if live?.lastCall && live.lastCall.error && (!live.lastCall.ok || live.lastCall.fallback)}
				<p class="ai-error"><CircleAlert class="h-3.5 w-3.5 shrink-0" /> {live.lastCall.fallback ? 'Primary provider failed: ' : ''}{live.lastCall.error}</p>
			{/if}
		</section>

		<!-- Providers -->
		<SettingsCard
			title="Providers"
			description="Connect one or more AI providers. Cloud and on-device models work the same way."
			icon={Zap}
		>
			<div class="space-y-6 p-5 sm:p-6">
				{#each groups as g (g.id)}
					{@const items = presets.filter((p) => p.category === g.id)}
					{#if items.length}
						<div>
							<div class="mb-2.5 flex items-center gap-2">
								<g.icon class="h-4 w-4 text-muted-foreground" />
								<h3 class="text-sm font-semibold text-foreground">{g.title}</h3>
								<span class="text-xs text-muted-foreground">· {g.sub}</span>
							</div>
							<div class="pv-grid">
								{#each items as preset (preset.kind)}
									{@const p = providerOf(preset.kind)}
									{@const role = roleOf(preset.kind)}
									{@const ks = keyState(preset.kind)}
									<div class="pv" class:pv-on={!!p} class:pv-primary={role === 'primary'}>
										<div class="flex items-start justify-between gap-2">
											<div class="min-w-0">
												<p class="pv-name">{preset.label}</p>
												<p class="pv-model num-mono">{p ? p.model : preset.defaultModel || 'Any model'}</p>
											</div>
											{#if role === 'primary'}<span class="pv-badge pv-badge-primary">Primary</span>
											{:else if role === 'fallback'}<span class="pv-badge">Fallback</span>
											{:else if p}<span class="pv-badge pv-badge-muted">Standby</span>{/if}
										</div>
										<p class="pv-meta">
											{#if !p}
												Not set up
											{:else if ks === 'none' && live?.environmentKeys?.includes(preset.kind)}
												<KeyRound class="h-3 w-3" /> Key from server environment
											{:else if preset.needsKey && (ks === 'none' || ks === 'removed')}
												<CircleAlert class="h-3 w-3 text-warning" /> API key needed
											{:else if ks === 'new'}
												<KeyRound class="h-3 w-3" /> New key, not saved yet
											{:else if ks === 'stored'}
												<KeyRound class="h-3 w-3" /> Key {p.keyHint}
											{:else}
												<Cpu class="h-3 w-3" /> No key required
											{/if}
										</p>
										<div class="pv-actions">
											<Button
												size="sm"
												variant={p ? 'outline' : 'default'}
												class="h-8 px-3 text-xs"
												disabled={!canManage}
												onclick={() => openProvider(preset.kind)}
											>
												{p ? 'Configure' : 'Set up'}
											</Button>
											{#if p && role !== 'primary'}
												<button type="button" class="pv-link" disabled={!canManage} onclick={() => makePrimary(preset.kind)}>Make primary</button>
												<button type="button" class="pv-link" disabled={!canManage} onclick={() => makeFallback(preset.kind)}>
													{role === 'fallback' ? 'Remove fallback' : 'Use as fallback'}
												</button>
											{/if}
										</div>
									</div>
								{/each}
							</div>
						</div>
					{/if}
				{/each}
			</div>
		</SettingsCard>

		<!-- Routing & features -->
		<SettingsCard
			title="Routing"
			description="Which provider answers first, and what happens when it fails."
			icon={Route}
		>
			<SettingRow
				label="Primary provider"
				help="Handles every AI request while it is healthy."
			>
				{#if routeOptions.length}
					<Select options={routeOptions} bind:value={cfg.primary} disabled={!canManage} />
				{:else}
					<p class="pt-2 text-sm text-muted-foreground">Set up a provider first.</p>
				{/if}
			</SettingRow>
			<SettingRow
				label="Fallback provider"
				help="Used automatically when the primary times out or errors. An on-device model makes a good offline fallback."
			>
				<Select
					options={fallbackOptions}
					bind:value={cfg.fallback}
					disabled={!canManage || routeOptions.length < 2}
				/>
			</SettingRow>
		</SettingsCard>

		<SettingsCard
			title="Features"
			description="Turn individual AI features on or off. Everything keeps working without AI."
			icon={Sparkles}
		>
			{#each FEATURES as f (f.key)}
				<SettingRow label={f.label} help={f.help}>
					<div class="feat">
						<Switch
							checked={cfg.features[f.key]}
							disabled={!canManage || !cfg.enabled}
							aria-label={f.label}
							onCheckedChange={(v) => cfg && (cfg.features[f.key] = v)}
						/>
						<span class="text-sm text-muted-foreground">
							{#if !cfg.enabled}AI is off.{:else if cfg.features[f.key]}On{:else}{f.off}{/if}
						</span>
					</div>
					{#if f.key === 'briefing' && cfg.enabled && cfg.features.briefing}
						<div class="mt-3 flex items-center gap-2.5">
							<label for="ai-wake" class="text-sm text-muted-foreground">Send at</label>
							<Input
								id="ai-wake"
								type="time"
								class="h-9 w-32 num-mono"
								bind:value={wake}
								disabled={!canManage}
							/>
						</div>
					{/if}
				</SettingRow>
			{/each}
		</SettingsCard>

		<SettingsCard title="Advanced" description="Fine-tune how models respond." icon={SlidersHorizontal}>
			<SettingRow
				label="Response style"
				help="Lower values give consistent, factual answers. Forecasts and churn scores always use a precise setting."
				forId="ai-temp"
			>
				<div class="flex items-center gap-3">
					<input
						id="ai-temp"
						type="range"
						min="0"
						max="1"
						step="0.1"
						class="ai-range flex-1"
						bind:value={cfg.temperature}
						disabled={!canManage}
					/>
					<span class="w-24 text-right text-sm font-medium">{tempLabel} <span class="num-mono text-muted-foreground">{Number(cfg.temperature).toFixed(1)}</span></span>
				</div>
			</SettingRow>
			<SettingRow
				label="Request timeout"
				help="How long to wait for a provider before trying the fallback. Local models on slower hardware may need longer."
				forId="ai-timeout"
			>
				<div class="flex items-center gap-2">
					<Input
						id="ai-timeout"
						type="number"
						min="5"
						max="300"
						class="h-10 w-28 num-mono"
						bind:value={cfg.timeoutSeconds}
						disabled={!canManage}
					/>
					<span class="text-sm text-muted-foreground">seconds</span>
				</div>
			</SettingRow>
		</SettingsCard>

		<div class="ai-privacy">
			<ShieldCheck class="h-5 w-5 shrink-0 text-primary" />
			<p>
				<strong>Your data.</strong> With a cloud provider, sales totals, product names, stock levels and
				anonymised purchase summaries are sent to that provider to generate answers. API keys are
				encrypted at rest and never shown again after saving. Choose an on-device provider to keep
				everything on your own hardware.
			</p>
		</div>
	</div>

	<Dialog.Root bind:open={dlgOpen}>
		<Dialog.Content class="sm:max-w-lg">
			<Dialog.Header>
				<Dialog.Title class="flex items-center gap-2">
					{#if draftPreset?.category === 'local'}<Cpu class="h-5 w-5 text-primary" />{:else if draftPreset?.category === 'custom'}<Plug class="h-5 w-5 text-primary" />{:else}<Cloud class="h-5 w-5 text-primary" />{/if}
					{draftIsNew ? 'Set up' : 'Configure'} {draftPreset?.label}
				</Dialog.Title>
				{#if draftPreset?.note}<Dialog.Description>{draftPreset.note}</Dialog.Description>{/if}
			</Dialog.Header>

			<div class="space-y-4 py-2">
				{#if draftPreset?.needsKey}
					<div class="space-y-1.5">
						<div class="flex items-center justify-between">
							<label for="ai-key" class="text-sm font-medium">API key</label>
							{#if draftPreset.keyUrl}
								<a href={draftPreset.keyUrl} target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-1 text-xs text-primary hover:underline">
									Get a key <ExternalLink class="h-3 w-3" />
								</a>
							{/if}
						</div>
						{#if !draftExisting?.hasKey && !draftKey && live?.environmentKeys?.includes(draft.kind)}
							<p class="text-xs text-muted-foreground">The server's environment file already has a key for this provider. Leave this empty to keep using it.</p>
						{/if}
						{#if draftExisting?.hasKey && !draftRemoveKey && !draftKey}
							<div class="key-stored">
								<KeyRound class="h-4 w-4 text-success" />
								<span class="flex-1 text-sm">Key saved <span class="num-mono text-muted-foreground">{draftExisting.keyHint}</span></span>
								<button type="button" class="pv-link" onclick={() => (draftKey = ' ')}>Replace</button>
								<button type="button" class="pv-link text-destructive" onclick={() => (draftRemoveKey = true)}>Remove</button>
							</div>
						{:else}
							<Input
								id="ai-key"
								type="password"
								autocomplete="off"
								placeholder={draftRemoveKey ? 'Key will be removed. Paste a new one to replace it.' : 'Paste your API key'}
								class="h-10 num-mono"
								value={draftKey.trim()}
								oninput={(e) => {
									draftKey = (e.currentTarget as HTMLInputElement).value;
									if (draftKey.trim()) draftRemoveKey = false;
								}}
							/>
							<p class="text-xs text-muted-foreground">Encrypted when you save. It can't be viewed again.</p>
						{/if}
					</div>
				{/if}

				<div class="space-y-1.5">
					<div class="flex items-center justify-between">
						<label for="ai-model" class="text-sm font-medium">Model</label>
						<button type="button" class="pv-link inline-flex items-center gap-1" onclick={loadModels} disabled={loadingModels || !draft.baseUrl}>
							{#if loadingModels}<Loader2 class="h-3 w-3 animate-spin" />{:else}<RefreshCw class="h-3 w-3" />{/if}
							Load available models
						</button>
					</div>
					<Input id="ai-model" list="ai-model-list" class="h-10 num-mono" bind:value={draft.model} placeholder="model name" />
					<datalist id="ai-model-list">
						{#each models as m (m)}<option value={m}></option>{/each}
					</datalist>
					{#if modelsNote}<p class="text-xs text-muted-foreground">{modelsNote}</p>{/if}
				</div>

				<div class="space-y-1.5">
					<label for="ai-url" class="text-sm font-medium">Endpoint URL</label>
					<Input id="ai-url" class="h-10 num-mono text-xs" bind:value={draft.baseUrl} placeholder="https://…/v1" />
					{#if draftPreset?.category === 'local'}
						<p class="text-xs text-muted-foreground">
							The AI service runs in Docker, so <span class="num-mono">host.docker.internal</span> means
							this computer. Use the machine's address if the model runs elsewhere on your network.
						</p>
					{/if}
				</div>

				<div class="test-box">
					<Button variant="outline" class="h-9 gap-1.5" onclick={runTest} disabled={testing || !draft.baseUrl || !draft.model || draftKeyMissing || envKeyOnly}>
						{#if testing}<Loader2 class="h-4 w-4 animate-spin" />{:else}<Zap class="h-4 w-4" />{/if}
						Test connection
					</Button>
					<div class="min-w-0 flex-1 text-sm">
						{#if testing}
							<span class="text-muted-foreground">Sending a test prompt…</span>
						{:else if testResult?.ok}
							<span class="flex items-center gap-1.5 text-success"><CircleCheck class="h-4 w-4" /> Connected in {(testResult.latencyMs / 1000).toFixed(1)}s</span>
							{#if testResult.reply}<span class="block truncate text-xs text-muted-foreground">Model replied: “{testResult.reply}”</span>{/if}
						{:else if testResult}
							<span class="flex items-start gap-1.5 text-destructive"><CircleX class="mt-0.5 h-4 w-4 shrink-0" /> <span class="break-words">{testResult.error}</span></span>
						{:else if envKeyOnly}
							<span class="text-muted-foreground">This provider uses the server's key. Save, then use “Run live check”.</span>
						{:else if draftKeyMissing}
							<span class="text-muted-foreground">{draftExisting?.hasKey && !sameEndpoint ? 'The endpoint changed: enter the API key again to test it.' : 'Add an API key to test.'}</span>
						{:else}
							<span class="text-muted-foreground">Check the settings before saving.</span>
						{/if}
					</div>
				</div>
			</div>

			<Dialog.Footer class="gap-2 sm:justify-between">
				{#if !draftIsNew}
					<Button variant="ghost" class="gap-1.5 text-destructive hover:text-destructive" onclick={removeProvider}>
						<Trash2 class="h-4 w-4" /> Remove provider
					</Button>
				{:else}<span></span>{/if}
				<div class="flex gap-2">
					<Button variant="outline" onclick={() => (dlgOpen = false)}>Cancel</Button>
					<Button onclick={applyProvider} disabled={!draft.baseUrl.trim() || !draft.model.trim()}>
						{draftIsNew ? 'Add provider' : 'Apply'}
					</Button>
				</div>
			</Dialog.Footer>
		</Dialog.Content>
	</Dialog.Root>
{/if}

<style>
	.ai-hero {
		overflow: hidden;
		background:
			radial-gradient(120% 140% at 0% 0%, hsl(var(--primary) / 0.09), transparent 55%),
			hsl(var(--card));
	}
	.ai-hero-main {
		display: flex;
		align-items: flex-start;
		gap: 1rem;
		padding: 1.375rem 1.5rem 1.125rem;
	}
	.ai-hero-icon {
		display: grid;
		place-items: center;
		width: 3rem;
		height: 3rem;
		flex: none;
		border-radius: var(--radius-lg);
		color: hsl(var(--primary));
		background: linear-gradient(145deg, hsl(var(--primary) / 0.18), hsl(var(--primary) / 0.06));
		box-shadow: inset 0 0 0 1px hsl(var(--primary) / 0.18);
	}
	.ai-hero-title {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-size: 1.0625rem;
		font-weight: 650;
		color: hsl(var(--foreground));
	}
	.ai-pulse {
		width: 0.5rem;
		height: 0.5rem;
		border-radius: 999px;
		background: hsl(var(--muted-foreground));
	}
	[data-tone='success'] .ai-pulse {
		background: hsl(var(--success));
		box-shadow: 0 0 0 4px hsl(var(--success) / 0.18);
		animation: ai-pulse 2.4s ease-out infinite;
	}
	[data-tone='warning'] .ai-pulse {
		background: hsl(var(--warning));
		box-shadow: 0 0 0 4px hsl(var(--warning) / 0.18);
	}
	[data-tone='danger'] .ai-pulse {
		background: hsl(var(--destructive));
		box-shadow: 0 0 0 4px hsl(var(--destructive) / 0.18);
	}
	@keyframes ai-pulse {
		0%,
		100% {
			box-shadow: 0 0 0 3px hsl(var(--success) / 0.22);
		}
		50% {
			box-shadow: 0 0 0 6px hsl(var(--success) / 0.06);
		}
	}
	.ai-env {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		margin-top: 0.625rem;
		padding: 0.3rem 0.625rem;
		border-radius: 999px;
		font-size: 0.75rem;
		color: hsl(var(--info));
		background: hsl(var(--info) / 0.1);
	}
	.ai-master {
		display: flex;
		align-items: center;
		gap: 0.625rem;
		padding: 0.5rem 0.75rem;
		border-radius: var(--radius-md);
		background: hsl(var(--background) / 0.7);
		box-shadow: inset 0 0 0 1px hsl(var(--border));
		cursor: pointer;
	}
	.ai-stats {
		position: relative;
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		border-top: 1px solid hsl(var(--border) / 0.6);
	}
	.ai-stats > div {
		min-width: 0;
		padding: 0.75rem 1.5rem;
	}
	.ai-stats > div + div {
		border-left: 1px solid hsl(var(--border) / 0.6);
	}
	.ai-stats dt {
		font-size: 0.6875rem;
		font-weight: 600;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: hsl(var(--muted-foreground));
	}
	.ai-stats dd {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		margin-top: 0.25rem;
		font-size: 0.8125rem;
		font-weight: 500;
		min-width: 0;
	}
	.ai-refresh {
		position: absolute;
		top: 0.5rem;
		right: 0.625rem;
		display: grid;
		place-items: center;
		width: 1.75rem;
		height: 1.75rem;
		border-radius: var(--radius-sm);
		color: hsl(var(--muted-foreground));
	}
	.ai-refresh:hover {
		background: hsl(var(--muted));
		color: hsl(var(--foreground));
	}
	.ai-check {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.625rem 1.5rem;
		border-top: 1px solid hsl(var(--border) / 0.6);
		background: hsl(var(--muted) / 0.3);
	}
	.ai-error {
		display: flex;
		align-items: flex-start;
		gap: 0.375rem;
		padding: 0.625rem 1.5rem;
		font-size: 0.75rem;
		color: hsl(var(--destructive));
		background: hsl(var(--destructive) / 0.06);
		border-top: 1px solid hsl(var(--destructive) / 0.15);
		word-break: break-word;
	}
	.pv-grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(14.5rem, 1fr));
		gap: 0.75rem;
	}
	.pv {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		padding: 0.875rem 1rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--background) / 0.6);
		box-shadow: inset 0 0 0 1px hsl(var(--border));
		transition: box-shadow 150ms ease-out;
	}
	.pv:hover {
		box-shadow: inset 0 0 0 1px hsl(var(--ring) / 0.45);
	}
	.pv-on {
		background: hsl(var(--card));
	}
	.pv-primary {
		box-shadow:
			inset 0 0 0 1.5px hsl(var(--primary) / 0.65),
			0 4px 14px -6px hsl(var(--primary) / 0.35);
	}
	.pv-name {
		font-size: 0.875rem;
		font-weight: 600;
		color: hsl(var(--foreground));
	}
	.pv-model {
		margin-top: 0.125rem;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.pv-meta {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}
	.pv-badge {
		flex: none;
		padding: 0.125rem 0.5rem;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 600;
		color: hsl(var(--info));
		background: hsl(var(--info) / 0.12);
	}
	.pv-badge-primary {
		color: hsl(var(--primary-foreground));
		background: hsl(var(--primary));
	}
	.pv-badge-muted {
		color: hsl(var(--muted-foreground));
		background: hsl(var(--muted));
	}
	.pv-actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.25rem 0.75rem;
		margin-top: auto;
		padding-top: 0.25rem;
	}
	.pv-link {
		font-size: 0.75rem;
		font-weight: 500;
		color: hsl(var(--primary));
	}
	.pv-link:hover:not(:disabled) {
		text-decoration: underline;
	}
	.pv-link:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}
	.feat {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		min-height: 2.5rem;
	}
	.ai-range {
		accent-color: hsl(var(--primary));
		height: 1.25rem;
	}
	.ai-privacy {
		display: flex;
		gap: 0.875rem;
		padding: 1rem 1.25rem;
		border-radius: var(--radius-lg);
		font-size: 0.8125rem;
		line-height: 1.5;
		color: hsl(var(--muted-foreground));
		background: hsl(var(--primary) / 0.05);
		box-shadow: inset 0 0 0 1px hsl(var(--primary) / 0.14);
	}
	.ai-privacy strong {
		color: hsl(var(--foreground));
	}
	.key-stored {
		display: flex;
		align-items: center;
		gap: 0.625rem;
		height: 2.5rem;
		padding: 0 0.75rem;
		border-radius: var(--radius-md);
		background: hsl(var(--success) / 0.07);
		box-shadow: inset 0 0 0 1px hsl(var(--success) / 0.25);
	}
	.test-box {
		display: flex;
		align-items: flex-start;
		gap: 0.875rem;
		padding: 0.75rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.45);
	}
	@media (max-width: 767px) {
		.ai-hero-main {
			flex-wrap: wrap;
			padding: 1.125rem;
		}
		.ai-stats {
			grid-template-columns: minmax(0, 1fr);
		}
		.ai-stats > div + div {
			border-left: none;
			border-top: 1px solid hsl(var(--border) / 0.6);
		}
		.ai-stats > div {
			padding: 0.625rem 1.125rem;
		}
		.ai-check {
			flex-wrap: wrap;
			padding: 0.625rem 1.125rem;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		[data-tone='success'] .ai-pulse {
			animation: none;
		}
	}
</style>
