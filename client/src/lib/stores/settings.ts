import { writable } from 'svelte/store';
import api from '$lib/api';

export interface SystemSettings {
    currency_symbol: string;
    currency_code: string;
    timezone: string;
    locale: string;
    business_name: string;
    return_window_days: number;
    tax_rate_percentage: number;
    loyalty_points_earning_rate: number;
    loyalty_points_redemption_rate: number;
    loyalty_tier_silver: number;
    loyalty_tier_gold: number;
    loyalty_tier_platinum: number;
    manual_discount_enabled: string;
    manual_discount_max_percent: string;
    manual_discount_max_amount: string;
    manual_discount_require_reason: string;
    price_override_enabled: string;
    price_override_require_reason: string;
    price_override_max_discount_percent: string;
    price_override_min_margin_percent: string;
    price_override_allow_below_cost: string;
}

const defaultSettings: SystemSettings = {
    currency_symbol: '$',
    currency_code: 'USD',
    timezone: 'UTC',
    locale: 'en-US',
    business_name: 'Quantify Business',
    return_window_days: 30,
    tax_rate_percentage: 0,
    loyalty_points_earning_rate: 1,
    loyalty_points_redemption_rate: 0.01,
    loyalty_tier_silver: 500,
    loyalty_tier_gold: 2500,
    loyalty_tier_platinum: 10000,
    manual_discount_enabled: 'false',
    manual_discount_max_percent: '10',
    manual_discount_max_amount: '0',
    manual_discount_require_reason: 'true',
    price_override_enabled: 'true',
    price_override_require_reason: 'true',
    price_override_max_discount_percent: '25',
    price_override_min_margin_percent: '0',
    price_override_allow_below_cost: 'false'
};

function createSettingsStore() {
    const { subscribe, set, update } = writable<SystemSettings>(defaultSettings);

    return {
        subscribe,
        set,
        update,
        load: async () => {
            try {
                const response = await api.get('/settings/configurations');
                const data = response.data;

                const newSettings: SystemSettings = {
                    currency_symbol: data.currency_symbol || defaultSettings.currency_symbol,
                    currency_code: data.currency_code || defaultSettings.currency_code,
                    timezone: data.timezone || defaultSettings.timezone,
                    locale: data.locale || defaultSettings.locale,
                    business_name: data.business_name || defaultSettings.business_name,
                    return_window_days: parseFloat(data.return_window_days) || defaultSettings.return_window_days,
                    tax_rate_percentage: parseFloat(data.tax_rate_percentage) || defaultSettings.tax_rate_percentage,
                    loyalty_points_earning_rate: parseFloat(data.loyalty_points_earning_rate) || defaultSettings.loyalty_points_earning_rate,
                    loyalty_points_redemption_rate: parseFloat(data.loyalty_points_redemption_rate) || defaultSettings.loyalty_points_redemption_rate,
                    loyalty_tier_silver: parseFloat(data.loyalty_tier_silver) || defaultSettings.loyalty_tier_silver,
                    loyalty_tier_gold: parseFloat(data.loyalty_tier_gold) || defaultSettings.loyalty_tier_gold,
                    loyalty_tier_platinum: parseFloat(data.loyalty_tier_platinum) || defaultSettings.loyalty_tier_platinum,
                    manual_discount_enabled: data.manual_discount_enabled ?? defaultSettings.manual_discount_enabled,
                    manual_discount_max_percent: data.manual_discount_max_percent ?? defaultSettings.manual_discount_max_percent,
                    manual_discount_max_amount: data.manual_discount_max_amount ?? defaultSettings.manual_discount_max_amount,
                    manual_discount_require_reason: data.manual_discount_require_reason ?? defaultSettings.manual_discount_require_reason,
                    price_override_enabled: data.price_override_enabled ?? defaultSettings.price_override_enabled,
                    price_override_require_reason: data.price_override_require_reason ?? defaultSettings.price_override_require_reason,
                    price_override_max_discount_percent: data.price_override_max_discount_percent ?? defaultSettings.price_override_max_discount_percent,
                    price_override_min_margin_percent: data.price_override_min_margin_percent ?? defaultSettings.price_override_min_margin_percent,
                    price_override_allow_below_cost: data.price_override_allow_below_cost ?? defaultSettings.price_override_allow_below_cost
                };

                set(newSettings);

                // Update global config for utils
                updateGlobalConfig(newSettings);

            } catch (error) {
                console.error('Failed to load settings:', error);
            }
        }
    };
}

export const settings = createSettingsStore();

// -- Integration with Utils --
// We expose a way for utils.ts to read the current settings without subscribing
// This acts as a synchronous cache
export let globalConfig = { ...defaultSettings };

function updateGlobalConfig(newSettings: SystemSettings) {
    globalConfig = { ...newSettings };
}
