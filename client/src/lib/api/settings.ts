import api from '$lib/api';
import type { AIConfig, AIConfigResponse, AIProviderConfig, AITestResult } from '$lib/ai-types';

export const settingsApi = {
    getSettings: async () => {
        const response = await api.get('/settings');
        return response.data;
    },

    updateSetting: async (key: string, value: string) => {
        const response = await api.put('/settings', { key, value });
        return response.data;
    },

    getAI: async (): Promise<AIConfigResponse> => {
        const response = await api.get('/settings/ai');
        return response.data;
    },

    saveAI: async (
        config: AIConfig,
        apiKeys: Record<string, string> = {},
        clearKeys: string[] = []
    ): Promise<{ config: AIConfig }> => {
        const response = await api.put('/settings/ai', { ...config, apiKeys, clearKeys });
        return response.data;
    },

    testAI: async (provider: AIProviderConfig, apiKey = ''): Promise<AITestResult> => {
        const response = await api.post('/settings/ai/test', { provider, apiKey });
        return response.data;
    },

    listAIModels: async (
        provider: AIProviderConfig,
        apiKey = ''
    ): Promise<{ models: string[]; error?: string }> => {
        const response = await api.post('/settings/ai/models', { provider, apiKey });
        return response.data;
    },

    checkAI: async (): Promise<{ ok: boolean; provider?: string; latencyMs: number; reply?: string; error?: string }> => {
        const response = await api.post('/settings/ai/check');
        return response.data;
    },

    getAllPermissions: async () => {
        const response = await api.get('/permissions');
        return response.data;
    },

    getRolePermissions: async (role: string) => {
        const response = await api.get(`/permissions/${role}`);
        return response.data;
    },

    updateRolePermissions: async (role: string, permissionIds: number[]) => {
        const response = await api.put(`/permissions/${role}`, { permissionIds });
        return response.data;
    }
};
