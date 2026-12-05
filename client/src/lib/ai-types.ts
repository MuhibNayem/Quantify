// AI & Automation settings (GET/PUT /settings/ai). API keys are write-only:
// reads only say whether a key is stored and its last four characters.

export type AIProviderCategory = 'cloud' | 'local' | 'custom';

export interface AIProviderPreset {
	kind: string;
	label: string;
	category: AIProviderCategory;
	baseUrl: string;
	defaultModel: string;
	models?: string[];
	needsKey: boolean;
	keyUrl?: string;
	note?: string;
}

export interface AIProviderConfig {
	kind: string;
	baseUrl: string;
	model: string;
	hasKey?: boolean;
	keyHint?: string;
}

export interface AIFeatures {
	insights: boolean;
	forecasting: boolean;
	churn: boolean;
	briefing: boolean;
	agent: boolean;
}

export interface AIConfig {
	enabled: boolean;
	primary: string;
	fallback: string;
	providers: AIProviderConfig[];
	features: AIFeatures;
	temperature: number;
	timeoutSeconds: number;
	configured?: boolean;
}

export interface AIServiceStatus {
	reachable: boolean;
	error?: string;
	details?: {
		source?: 'settings' | 'environment' | null;
		enabled?: boolean | null;
		providers?: { kind: string; model: string }[];
		configError?: string | null;
		environmentKeys?: string[];
		nextBriefing?: string | null;
		lastCall?: {
			ok: boolean;
			provider: string;
			latency_ms: number;
			feature: string;
			at: string;
			error?: string;
			fallback?: boolean;
		} | null;
	};
}

export interface AIConfigResponse {
	config: AIConfig;
	presets: AIProviderPreset[];
	service: AIServiceStatus;
}

export interface AITestResult {
	ok: boolean;
	latencyMs: number;
	model: string;
	reply?: string;
	error?: string;
}
