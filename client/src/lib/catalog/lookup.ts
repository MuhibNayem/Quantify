// Global product lookup (GET /barcode/catalog-lookup) and the store's
// global-category -> local category mappings.
import api from '$lib/api';
import { invalidateCache } from '$lib/cache';
import type { Category, SubCategory } from '$lib/types';

export interface GlobalProduct {
	found: boolean;
	code: string;
	name: string;
	brand?: string;
	size?: string;
	description?: string;
	imageUrl?: string;
	categories?: string[];
	globalPath?: string[];
	globalCategory?: string;
	globalSubCategory?: string;
	suggestedSku?: string;
	sources: { name: string; url: string }[];
	cached?: boolean;
}

export interface LocalCategoryMatch {
	source: 'mapping' | 'suggested' | 'none';
	mappingId?: number;
	categoryId?: number;
	categoryName?: string;
	subCategoryId?: number;
	subCategoryName?: string;
	createCategoryName?: string;
	createSubCategoryName?: string;
}

export interface CategoryMapping {
	ID: number;
	GlobalKey: string;
	GlobalCategory: string;
	GlobalSub: string;
	GlobalPath: string;
	CategoryID: number | null;
	Category?: Category | null;
	SubCategoryID: number | null;
	SubCategory?: SubCategory | null;
	SeenCount: number;
	LastSeenAt: string;
	ExampleProduct: string;
}

export interface CommercialProviderInfo {
	id: 'barcodelookup' | 'goupc' | 'eansearch';
	name: string;
	description: string;
	docsUrl: string;
	envVar: string;
	configured: boolean;
	source: 'settings' | 'env' | 'none';
	keyHint?: string;
}

export interface BarcodeCacheStats {
	cachedProducts: number;
	totalCacheHits: number;
	savedExternalCalls: number;
}

export interface BarcodeLookupProvidersResponse {
	providers: CommercialProviderInfo[];
	priorityOrder: string[];
	cacheStats: BarcodeCacheStats;
	encryptionReady: boolean;
}

export async function lookupBarcode(code: string): Promise<{ product: GlobalProduct; local: LocalCategoryMatch; disabled?: boolean }> {
	return (await api.get('/barcode/catalog-lookup', { params: { code } })).data;
}

export async function getLookupProviders(): Promise<BarcodeLookupProvidersResponse> {
	return (await api.get<BarcodeLookupProvidersResponse>('/barcode/lookup-providers')).data;
}

export async function updateLookupProviders(payload: {
	apiKeys?: Record<string, string>;
	clearKeys?: string[];
	priorityOrder?: string[];
}): Promise<BarcodeLookupProvidersResponse> {
	return (await api.put<BarcodeLookupProvidersResponse>('/barcode/lookup-providers', payload)).data;
}

export const categoryMappingsApi = {
	list: async (status: 'all' | 'unmapped' | 'mapped' = 'all') =>
		(await api.get<CategoryMapping[]>('/catalog/category-mappings', { params: { status } })).data,
	/** Map by IDs, or by names to create/reuse the category and sub-category. */
	save: async (
		id: number,
		body: { categoryId?: number | null; subCategoryId?: number | null; categoryName?: string; subCategoryName?: string }
	) => {
		const data = (await api.put<CategoryMapping>(`/catalog/category-mappings/${id}`, body)).data;
		// Names may have created categories / sub-categories.
		invalidateCache('categories:');
		invalidateCache('subcategories:');
		return data;
	},
	remove: async (id: number) => {
		await api.delete(`/catalog/category-mappings/${id}`);
	}
};
