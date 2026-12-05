import { parseScan } from '$lib/scanner/codes';
import api, { API_BASE_URL } from '$lib/api';
import { getCached, setCache, invalidateCache } from '$lib/cache';
import type {
	Alert,
	ProductAlertRule,
	Batch,
	BulkImportJob,
	Category,
	SubCategory,
	DemandForecast,
	Location,
	Product,
	PurchaseOrder,
	Promotion,
	ReorderSuggestion,
	StockAdjustment,
	Supplier,
	SupplierPerformance,
	UserSummary,
	PaginatedUsers,
	PaginatedProducts,
	PaginatedResponse,
	Notification,
	NotificationPageResponse,
	DashboardSummary,
	LoyaltyAccount,
	TimeClock,
	BasketAnalysisItem,
	PaymentRequest,
	PaymentResponse,
	PurchaseReturn,
	CreatePromotionRequest,
	UpdatePromotionRequest,
	TeamStatus,
	TeamOverview,
	WeeklySummary,
	AuditLog,
	Unit,
	UnitDimension,
	ProductUnit,
	TrialBalanceRow,
	IncomeStatement,
	BalanceSheet,
	AccountsReceivable,
	ARAgingBucket,
	Payment,
	AccountsPayable,
	APAgingBucket,
	SupplierPayment,
	Account,
	AccountingPeriodRow,
	JournalEntryRow,
	Expense,
	TaxClass
} from '$lib/types';
import type { AxiosRequestConfig } from 'axios';

async function cachedGet<T>(key: string, url: string, config?: AxiosRequestConfig): Promise<T> {
	const cached = getCached<T>(key);
	if (cached) return cached;
	const response = await api.get<T>(url, config);
	setCache(key, response.data);
	return response.data;
}

export interface GlobalSearchHit {
	entity_type: string;
	entity_id: number;
	title: string;
	subtitle?: string;
	badge?: string;
	meta?: string;
	route: string;
	content?: string;
	entity?: Record<string, unknown>;
}

export const searchApi = {
	query: async (
		q: string,
		opts?: { types?: string[]; limit?: number; signal?: AbortSignal }
	): Promise<GlobalSearchHit[]> => {
		const params: Record<string, string | number> = { q };
		if (opts?.types && opts.types.length > 0) {
			params.types = opts.types.join(',');
		}
		if (opts?.limit) {
			params.limit = opts.limit;
		}
		return (await api.get<GlobalSearchHit[]>('/search', { params, signal: opts?.signal })).data;
	}
};

export const dashboardApi = {
	getSummary: async () => cachedGet<DashboardSummary>('dashboard:summary', '/dashboard/summary')
};

export const productsApi = {
	list: async (
		page: number = 1,
		limit: number = 100,
		search?: string,
		extraParams?: Record<string, string | number | undefined>
	) => {
		const params: Record<string, string | number> = { page, limit };
		if (search) params.search = search;
		if (extraParams) {
			for (const [k, v] of Object.entries(extraParams)) {
				if (v !== undefined && String(v).trim() !== '') params[k] = v;
			}
		}
		const cacheKey = `products:list:${JSON.stringify(params)}`;
		return cachedGet<PaginatedProducts>(cacheKey, '/products', { params });
	},
	get: async (id: number) => cachedGet<Product>(`products:get:${id}`, `/products/${id}`),
	getBySku: async (sku: string) =>
		cachedGet<Product>(`products:sku:${sku}`, `/products/sku/${encodeURIComponent(sku)}`),
	getByBarcode: async (barcode: string) =>
		(await api.get<Product>(`/products/barcode/${encodeURIComponent(barcode)}`)).data,
	create: async (payload: Record<string, unknown>) => {
		const data = (await api.post<Product>('/products', payload)).data;
		invalidateCache('products:');
		return data;
	},
	update: async (id: number, payload: Record<string, unknown>) => {
		const data = (await api.put<Product>(`/products/${id}`, payload)).data;
		invalidateCache('products:');
		return data;
	},
	remove: async (id: number) => {
		const data = (await api.delete(`/products/${id}`)).data;
		invalidateCache('products:');
		return data;
	},
	stock: async (id: number, params?: Record<string, string | number | undefined>) =>
		cachedGet<{ productId: number; currentQuantity: number; batches: Batch[] }>(
			`products:stock:${id}`,
			`/products/${id}/stock`,
			{ params }
		),
	stockHistory: async (id: number) =>
		cachedGet<StockAdjustment[]>(`products:history:${id}`, `/products/${id}/history`),
	createBatch: async (
		id: number,
		payload: {
			quantity: number;
			unitId?: number;
			unitCost?: number;
			batchNumber: string;
			expiryDate?: string | null;
			fundingSource?: 'opening_balance' | 'adjustment';
			sellingPrice?: number;
			mrp?: number;
			supplierId?: number;
			serialNumbers?: string[];
		}
	) => {
		const data = (await api.post<Batch>(`/products/${id}/stock/batches`, payload)).data;
		invalidateCache('products:');
		return data;
	},
	adjustStock: async (id: number, payload: Record<string, unknown>) => {
		const data = (await api.post(`/products/${id}/stock/adjustments`, payload)).data;
		invalidateCache('products:');
		return data;
	}
};

export const promotionsApi = {
	list: async (active?: boolean) => {
		const params = active ? { active: true } : {};
		const response = await api.get<{ promotions: Promotion[] }>('/promotions', { params });
		return response.data.promotions;
	},
	create: async (data: CreatePromotionRequest) => {
		const response = await api.post<Promotion>('/promotions', data);
		return response.data;
	},
	update: async (id: number, data: UpdatePromotionRequest) => {
		const response = await api.put<Promotion>(`/promotions/${id}`, data);
		return response.data;
	},
	delete: async (id: number) => {
		await api.delete(`/promotions/${id}`);
	},
	listArchived: async () => {
		const response = await api.get<{ promotions: Promotion[] }>('/promotions', {
			params: { archived: true }
		});
		return response.data.promotions;
	},
	archive: async (id: number) => (await api.post<Promotion>(`/promotions/${id}/archive`)).data,
	restore: async (id: number) => (await api.post<Promotion>(`/promotions/${id}/restore`)).data
};

export const categoriesApi = {
	list: async () => cachedGet<Category[]>('categories:list', '/categories'),
	get: async (id: number) => cachedGet<Category>(`categories:get:${id}`, `/categories/${id}`),
	getByName: async (name: string) =>
		cachedGet<Category>(`categories:name:${name}`, `/categories/name/${name}`),
	create: async (payload: { name: string }) => {
		const data = (await api.post<Category>('/categories', payload)).data;
		invalidateCache('categories:');
		return data;
	},
	update: async (id: number, payload: { name: string }) => {
		const data = (await api.put<Category>(`/categories/${id}`, payload)).data;
		invalidateCache('categories:');
		return data;
	},
	remove: async (id: number) => {
		const data = (await api.delete(`/categories/${id}`)).data;
		invalidateCache('categories:');
		return data;
	}
};

export const subCategoriesApi = {
	list: async (categoryId: number) =>
		cachedGet<SubCategory[]>(
			`subcategories:list:${categoryId}`,
			`/categories/${categoryId}/sub-categories`
		),
	get: async (id: number) =>
		cachedGet<SubCategory>(`subcategories:get:${id}`, `/sub-categories/${id}`),
	create: async (data: { name: string }, categoryId: number) => {
		const result = (await api.post<SubCategory>(`/categories/${categoryId}/sub-categories`, data))
			.data;
		invalidateCache('subcategories:');
		return result;
	},
	update: async (id: number, data: { name: string }) => {
		const result = (await api.put<SubCategory>(`/sub-categories/${id}`, data)).data;
		invalidateCache('subcategories:');
		return result;
	},
	remove: async (id: number) => {
		const result = (await api.delete(`/sub-categories/${id}`)).data;
		invalidateCache('subcategories:');
		return result;
	}
};

export const suppliersApi = {
	list: async () => cachedGet<Supplier[]>('suppliers:list', '/suppliers'),
	get: async (id: number) => cachedGet<Supplier>(`suppliers:get:${id}`, `/suppliers/${id}`),
	getByName: async (name: string) =>
		cachedGet<Supplier>(`suppliers:name:${name}`, `/suppliers/name/${name}`),
	create: async (payload: Record<string, unknown>) => {
		const data = (await api.post<Supplier>('/suppliers', payload)).data;
		invalidateCache('suppliers:');
		return data;
	},
	update: async (id: number, payload: Record<string, unknown>) => {
		const data = (await api.put<Supplier>(`/suppliers/${id}`, payload)).data;
		invalidateCache('suppliers:');
		return data;
	},
	remove: async (id: number) => {
		const data = (await api.delete(`/suppliers/${id}`)).data;
		invalidateCache('suppliers:');
		return data;
	},
	performance: async (id: number) =>
		cachedGet<SupplierPerformance>(`suppliers:perf:${id}`, `/suppliers/${id}/performance`)
};

export const locationsApi = {
	list: async () => cachedGet<Location[]>('locations:list', '/locations'),
	get: async (id: number) => cachedGet<Location>(`locations:get:${id}`, `/locations/${id}`),
	create: async (payload: Record<string, unknown>) => {
		const data = (await api.post<Location>('/locations', payload)).data;
		invalidateCache('locations:');
		return data;
	},
	update: async (id: number, payload: Record<string, unknown>) => {
		const data = (await api.put<Location>(`/locations/${id}`, payload)).data;
		invalidateCache('locations:');
		return data;
	},
	remove: async (id: number) => {
		const data = (await api.delete(`/locations/${id}`)).data;
		invalidateCache('locations:');
		return data;
	}
};

export const barcodeApi = {
	lookup: async (barcode: string, params?: Record<string, string>) =>
		(await api.get<Product>('/barcode/lookup', { params: { barcode, ...params } })).data,
	/** Resolve a product barcode, SKU, or selling-unit barcode. */
	resolve: async (barcode: string) =>
		(
			await api.get<{ product: Product; unit: ProductUnit | null }>('/barcode/resolve', {
				// Normalise scanner output (AIM prefixes, GS1 links, non-ASCII digits…).
				params: { barcode: parseScan(barcode).code }
			})
		).data,
	/** Label generation is keyed by SKU, never by database ID. */
	generate: async (params: { sku: string; format?: 'code128' | 'qr'; unitId?: number }) =>
		(await api.get('/barcode/generate', { params, responseType: 'blob' })).data as Blob
};

export const inventoryApi = {
	transfer: async (payload: Record<string, unknown>) => {
		const data = (await api.post('/inventory/transfers', payload)).data;
		invalidateCache('products:');
		invalidateCache('dashboard:');
		return data;
	},
	batches: async (params?: {
		locationId?: number;
		productId?: number;
		expiry?: string;
		search?: string;
		batchNumber?: string;
		product?: string;
		location?: string;
		sortBy?: string;
		sortDir?: string;
		includeEmpty?: boolean;
		page?: number;
		limit?: number;
	}) =>
		(
			await api.get<{
				batches: {
					ID: number;
					ProductID: number;
					ProductName: string;
					ProductSKU: string;
					BaseUnitSymbol: string;
					LocationID: number;
					LocationName: string;
					BatchNumber: string;
					Quantity: number;
					UnitCost: number;
					Value: number;
					ExpiryDate?: string | null;
					CreatedAt: string;
				}[];
				summary: {
					activeBatches: number;
					totalUnits: number;
					totalValue: number;
					expiredCount: number;
					expiringSoonCount: number;
				};
				total?: number;
				page?: number;
				limit?: number;
			}>('/inventory/batches', { params })
		).data,
	movements: async (params?: {
		locationId?: number;
		productId?: number;
		type?: string;
		reasonCode?: string;
		search?: string;
		product?: string;
		location?: string;
		sortBy?: string;
		sortDir?: string;
		page?: number;
		limit?: number;
	}) =>
		(
			await api.get<{
				movements: {
					ID: number;
					ProductID: number;
					ProductName: string;
					ProductSKU: string;
					BaseUnitSymbol: string;
					LocationID: number;
					LocationName: string;
					Type: string;
					Quantity: number;
					UnitCost: number;
					ReasonCode: string;
					Notes: string;
					AdjustedBy: number;
					AdjustedByName: string;
					AdjustedAt: string;
					PreviousQuantity: number;
					NewQuantity: number;
				}[];
				total: number;
				page?: number;
				limit?: number;
			}>('/inventory/movements', { params })
		).data
};

export const replenishmentApi = {
	generateForecast: async (payload: Record<string, unknown>) =>
		(await api.post('/replenishment/forecast/generate', payload)).data,
	getForecast: async (id: number) =>
		(await api.get<DemandForecast>(`/replenishment/forecast/${id}`)).data,
	getPO: async (id: number) =>
		(await api.get<PurchaseOrder>(`/replenishment/purchase-orders/${id}`)).data,
	listSuggestions: async (params?: Record<string, unknown>) =>
		(await api.get<ReorderSuggestion[]>('/replenishment/suggestions', { params })).data,
	generateSuggestions: async () => (await api.post('/replenishment/suggestions/generate')).data,
	createPO: async (payload: {
		supplierId: number;
		orderDate: string;
		expectedDeliveryDate?: string;
		items: { productId: number; orderedQuantity: number; unitPrice: number; unitId?: number }[];
	}) => (await api.post<PurchaseOrder>('/replenishment/purchase-orders', payload)).data,
	createPOFromSuggestion: async (suggestionId: number) =>
		(await api.post<PurchaseOrder>(`/replenishment/suggestions/${suggestionId}/create-po`)).data,
	approvePO: async (poId: number) =>
		(await api.post(`/replenishment/purchase-orders/${poId}/approve`)).data,
	sendPO: async (poId: number) =>
		(await api.post(`/replenishment/purchase-orders/${poId}/send`)).data,
	updatePO: async (poId: number, payload: Record<string, unknown>) =>
		(await api.put(`/replenishment/purchase-orders/${poId}`, payload)).data,
	receivePO: async (
		poId: number,
		payload: {
			items: {
				purchaseOrderItemId: number;
				receivedQuantity: number;
				batchNumber: string;
				sellingPrice?: number;
				mrp?: number;
				serialNumbers?: string[];
				expiryDate?: string | null;
			}[];
			inputVatAmount?: number;
			landedCostAmount?: number;
			landedCostMethod?: 'ap' | 'cash' | 'bank';
		}
	) => {
		const data = (await api.post<PurchaseOrder>(`/replenishment/purchase-orders/${poId}/receive`, payload)).data;
		invalidateCache('products:');
		invalidateCache('dashboard:');
		return data;
	},
	cancelPO: async (poId: number) =>
		(await api.post(`/replenishment/purchase-orders/${poId}/cancel`)).data,
	getDashboard: async () => (await api.get('/replenishment/dashboard')).data
};

export const reportsApi = {
	salesTrends: async (payload: Record<string, unknown>) =>
		(await api.post('/reports/sales-trends', payload)).data,
	inventoryTurnover: async (payload: Record<string, unknown>) =>
		(await api.post('/reports/inventory-turnover', payload)).data,
	profitMargin: async (payload: Record<string, unknown>) =>
		(await api.post('/reports/profit-margin', payload)).data,
	// New Real-Time Reports
	stockAging: async () => (await api.get('/reports/stock-aging')).data,
	deadStock: async () => (await api.get('/reports/dead-stock')).data,
	supplierPerformance: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/supplier-performance', { params })).data,
	hourlyHeatmap: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/heatmap', { params })).data,
	salesByEmployee: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/employee-sales', { params })).data,
	categoryDrilldown: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/category-drilldown', { params })).data,
	gmroi: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/gmroi', { params })).data,
	voidAudit: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/audit/voids', { params })).data,
	taxLiability: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/tax-liability', { params })).data,
	cashReconciliation: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/cash-reconciliation', { params })).data,
	customerInsights: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/customer-insights', { params })).data,
	shrinkage: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/shrinkage', { params })).data,
	returnsAnalysis: async (params?: Record<string, unknown>) =>
		(await api.get('/reports/returns-analysis', { params })).data,
	basketAnalysis: async (params?: Record<string, unknown>) =>
		(await api.get<PaginatedResponse<BasketAnalysisItem>>('/reports/basket-analysis', { params }))
			.data,
	exportReport: async (params: { format: string; startDate?: string; endDate?: string }) =>
		(
			await api.post(
				'/reports/sales-trends/export',
				{
					startDate: params.startDate,
					endDate: params.endDate,
					groupBy: 'daily'
				},
				{ params: { format: params.format } }
			)
		).data,
	getJobStatus: async (jobId: string) => (await api.get(`/reports/jobs/${jobId}`)).data,
	getDownloadUrl: (jobId: string) => `${API_BASE_URL}/reports/download/${jobId}`
};

export const alertsApi = {
	list: async (params?: Record<string, unknown>) =>
		(await api.get<Alert[]>('/alerts', { params })).data,
	get: async (id: number) => (await api.get<Alert>(`/alerts/${id}`)).data,
	resolve: async (id: number) => (await api.patch(`/alerts/${id}/resolve`)).data,
	updateProductSettings: async (productId: number, payload: Record<string, unknown>) =>
		(await api.put(`/alerts/products/${productId}/settings`, payload)).data,
	listRules: async () =>
		(await api.get<{ rules: ProductAlertRule[] }>('/alerts/rules')).data.rules ?? [],
	getProductSettings: async (productId: number) =>
		(await api.get<ProductAlertRule>(`/alerts/products/${productId}/settings`)).data,
	deleteProductSettings: async (productId: number) =>
		(await api.delete(`/alerts/products/${productId}/settings`)).data,
	updateUserNotifications: async (userId: number, payload: Record<string, unknown>) =>
		(await api.put(`/alerts/users/${userId}/notification-settings`, payload)).data,
	triggerCheck: async () => (await api.post('/alerts/check')).data,
	getRoleSubscriptions: async () => (await api.get('/alerts/subscriptions')).data,
	createRoleSubscription: async (data: { alertType: string; role: string }) =>
		(await api.post('/alerts/subscriptions', data)).data,
	deleteRoleSubscription: async (id: number) =>
		(await api.delete(`/alerts/subscriptions/${id}`)).data
};

export const notificationsApi = {
	list: async (userId: number, params?: Record<string, unknown>) =>
		(await api.get<Notification[]>(`/users/${userId}/notifications`, { params })).data,
	listPage: async (
		userId: number,
		params?: { isRead?: boolean; type?: string; search?: string; limit?: number; offset?: number }
	) =>
		(
			await api.get<NotificationPageResponse>(`/users/${userId}/notifications`, {
				params: { ...params, includeMeta: true }
			})
		).data,
	unreadCount: async (userId: number) =>
		(await api.get<{ count: number }>(`/users/${userId}/notifications/unread/count`)).data.count,
	markRead: async (userId: number, notificationId: number) =>
		(await api.patch(`/users/${userId}/notifications/${notificationId}/read`)).data,
	markUnread: async (userId: number, notificationId: number) =>
		(await api.patch(`/users/${userId}/notifications/${notificationId}/unread`)).data,
	markAllRead: async (userId: number) =>
		(await api.patch(`/users/${userId}/notifications/read-all`)).data,
	remove: async (userId: number, notificationId: number) =>
		(await api.delete(`/users/${userId}/notifications/${notificationId}`)).data,
	clearRead: async (userId: number) =>
		(await api.delete<{ message: string; deleted: number }>(`/users/${userId}/notifications/read`))
			.data,
	getSubscriptions: async (userId: number) =>
		(await api.get(`/users/${userId}/notifications/subscriptions`)).data,
	updateSubscription: async (userId: number, type: string, enabled: boolean) =>
		(await api.put(`/users/${userId}/notifications/subscriptions/${type}`, { enabled })).data,
	broadcast: async (data: { title: string; message: string; type: string; permission?: string }) =>
		(
			await api.post('/notifications/broadcast', {
				...data,
				permission: data.permission || 'notifications.read'
			})
		).data
};

export const bulkApi = {
	downloadTemplate: async () =>
		(await api.get('/bulk/products/template', { responseType: 'blob' })).data as Blob,
	uploadImport: async (formData: FormData) =>
		(await api.post<BulkImportJob>('/bulk/products/import', formData)).data,
	status: async (jobId: number | string) =>
		(await api.get<BulkImportJob>(`/bulk/products/import/${jobId}/status`)).data,
	confirm: async (jobId: number | string) =>
		(await api.post(`/bulk/products/import/${jobId}/confirm`)).data,
	exportProducts: async (params: Record<string, string | number | undefined>) =>
		(await api.get('/bulk/products/export', { params, responseType: 'blob' })).data as Blob,
	listJobs: async () => (await api.get<BulkImportJob[]>('/bulk/jobs')).data
};

export const usersApi = {
	list: async (params?: Record<string, unknown>) =>
		(await api.get<PaginatedUsers>('/users', { params })).data,
	get: async (id: number) => (await api.get<UserSummary>(`/users/${id}`)).data,
	update: async (id: number, payload: Record<string, unknown>) =>
		(await api.put(`/users/${id}`, payload)).data,
	resetPassword: async (id: number, password: string) =>
		(await api.put(`/users/${id}/password`, { password })).data,
	requestPasswordReset: async (email: string) =>
		(await api.post('/auth/forgot-password', { email })).data,
	approve: async (id: number) => (await api.put(`/users/${id}/approve`)).data,
	remove: async (id: number) => (await api.delete(`/users/${id}`)).data
};

export const crmApi = {
	listCustomers: async (params?: Record<string, unknown>) =>
		(await api.get<PaginatedUsers>('/crm/customers', { params })).data,
	createCustomer: async (payload: Record<string, unknown>) =>
		(await api.post<UserSummary>('/crm/customers', payload)).data,
	/** Explicit ID lookup (admin workflows). */
	getCustomer: async (id: number) => (await api.get<UserSummary>(`/crm/customers/id/${id}`)).data,
	/** Natural-key lookup: email, phone, or username only. */
	lookupCustomer: async (query: string) =>
		(await api.get<UserSummary>('/crm/customers/lookup', { params: { q: query } })).data,
	updateCustomer: async (id: number, payload: Record<string, unknown>) =>
		(await api.put<UserSummary>(`/crm/customers/id/${id}`, payload)).data,
	deleteCustomer: async (id: number) => (await api.delete(`/crm/customers/id/${id}`)).data,
	getLoyalty: async (id: number) => (await api.get<LoyaltyAccount>(`/crm/loyalty/${id}`)).data,
	addPoints: async (id: number, points: number) =>
		(await api.post<LoyaltyAccount>(`/crm/loyalty/${id}/points`, { points })).data,
	redeemPoints: async (userId: number, points: number) =>
		(await api.post<LoyaltyAccount>(`/crm/loyalty/${userId}/redeem`, { points })).data,
	getChurnRisk: async (userId: number) =>
		(await api.get(`/crm/customers/id/${userId}/churn-risk`)).data
};

export const purchaseOrdersApi = {
	list: async (params?: Record<string, unknown>) =>
		(await api.get<PaginatedResponse<PurchaseOrder>>('/replenishment/purchase-orders', { params }))
			.data,
	get: async (id: number) =>
		(await api.get<PurchaseOrder>(`/replenishment/purchase-orders/${id}`)).data,
	create: async (data: Record<string, unknown>) =>
		(await api.post<PurchaseOrder>('/replenishment/purchase-orders', data)).data,
	approve: async (id: number) =>
		(await api.post(`/replenishment/purchase-orders/${id}/approve`)).data,
	share: async (id: number) =>
		(
			await api.post<{
				share_token: string;
				share_url: string;
				purchase_order: PurchaseOrder;
			}>(`/replenishment/purchase-orders/${id}/share`)
		).data,
	send: async (
		id: number,
		payload?: {
			to_email?: string;
			template_code?: string;
			subject?: string;
			body_html?: string;
			notes?: string;
			base_url?: string;
			send_email?: boolean;
		}
	) =>
		(
			await api.post<{
				purchase_order: PurchaseOrder;
				share_token: string;
				share_url: string;
				email_sent: boolean;
				email_error?: string;
				sent_to?: string;
			}>(`/replenishment/purchase-orders/${id}/send`, payload ?? {})
		).data,
	receive: async (
		id: number,
		data: {
			items: {
				purchaseOrderItemId: number;
				receivedQuantity: number;
				batchNumber: string;
				expiryDate?: string | null;
			}[];
			inputVatAmount?: number;
			landedCostAmount?: number;
			landedCostMethod?: 'ap' | 'cash' | 'bank';
		}
	) => {
		const res = (await api.post<PurchaseOrder>(`/replenishment/purchase-orders/${id}/receive`, data)).data;
		invalidateCache('products:');
		invalidateCache('dashboard:');
		return res;
	},
	cancel: async (id: number) => (await api.post(`/replenishment/purchase-orders/${id}/cancel`)).data
};

export const templatesApi = {
	list: async (kind?: 'email' | 'invoice') =>
		(
			await api.get<{ templates: import('$lib/types').DocumentTemplate[] }>('/templates', {
				params: kind ? { kind } : undefined
			})
		).data.templates,
	get: async (code: string) =>
		(await api.get<import('$lib/types').DocumentTemplate>(`/templates/${code}`)).data,
	update: async (
		code: string,
		data: Partial<{
			name: string;
			description: string;
			subject: string;
			body_html: string;
			accent_color: string;
			config_json: string;
			is_active: boolean;
		}>
	) => (await api.put<import('$lib/types').DocumentTemplate>(`/templates/${code}`, data)).data,
	reset: async (code: string) =>
		(await api.post<import('$lib/types').DocumentTemplate>(`/templates/${code}/reset`)).data,
	preview: async (data: {
		code?: string;
		subject?: string;
		body_html?: string;
		accent_color?: string;
		config_json?: string;
		po_id?: number;
		order_id?: number;
		recipient_name?: string;
		notes?: string;
		base_url?: string;
	}) => (await api.post<import('$lib/types').RenderedTemplate>('/templates/preview', data)).data,
	send: async (data: {
		to_email: string;
		template_code: string;
		subject?: string;
		body_html?: string;
		accent_color?: string;
		config_json?: string;
		po_id?: number;
		order_id?: number;
		recipient_name?: string;
		notes?: string;
		base_url?: string;
	}) =>
		(
			await api.post<{ sent: boolean; to: string; subject: string; public_url?: string }>(
				'/templates/send',
				data
			)
		).data,
	smtpStatus: async () =>
		(await api.get<import('$lib/types').SMTPStatus>('/templates/smtp-status')).data,
	updateSender: async (data: { sender_name: string; sender_email: string }) =>
		(await api.put<import('$lib/types').SMTPStatus>('/templates/sender', data)).data
};

export const publicPoApi = {
	get: async (token: string) =>
		(
			await api.get<import('$lib/types').PublicPurchaseOrder>(
				`/public/po/${encodeURIComponent(token)}`
			)
		).data,
	acknowledge: async (
		token: string,
		data: { note?: string; expected_delivery_date?: string }
	) =>
		(
			await api.post<{
				acknowledged: boolean;
				supplier_acknowledged_at: string;
				supplier_note: string;
			}>(`/public/po/${encodeURIComponent(token)}/acknowledge`, data)
		).data
};

export const timeTrackingApi = {
	clockIn: async (userId: number, notes?: string) =>
		(await api.post<TimeClock>(`/time-tracking/clock-in/${userId}`, { notes })).data,
	clockOut: async (userId: number, notes?: string) =>
		(await api.post<TimeClock>(`/time-tracking/clock-out/${userId}`, { notes })).data,
	startBreak: async (userId: number) =>
		(await api.post<TimeClock>(`/time-tracking/break-start/${userId}`)).data,
	endBreak: async (userId: number) =>
		(await api.post<TimeClock>(`/time-tracking/break-end/${userId}`)).data,
	getLastEntry: async (userId: number) =>
		(await api.get<TimeClock>(`/time-tracking/last-entry/${userId}`)).data,
	getHistory: async (userId: number) =>
		(await api.get<{ history: TimeClock[] }>(`/time-tracking/history/${userId}`)).data.history,
	getTeamStatus: async () => (await api.get<TeamStatus[]>('/time-tracking/team-status')).data,
	getRecentActivities: async () => (await api.get<TimeClock[]>('/time-tracking/activities')).data,
	getWeeklySummary: async (userId: number) =>
		(await api.get<WeeklySummary>(`/time-tracking/weekly-summary/${userId}`)).data,
	getTeamOverview: async () => (await api.get<TeamOverview>('/time-tracking/team-overview')).data
};

export const paymentApi = {
	create: async (data: PaymentRequest) =>
		(await api.post<PaymentResponse>('/payment/create', data)).data
};

export const purchaseReturnsApi = {
	list: async (params?: Record<string, unknown>) =>
		(await api.get<PaginatedResponse<PurchaseReturn>>('/replenishment/returns', { params })).data,
	create: async (data: Record<string, unknown>) =>
		(await api.post<PurchaseReturn>('/replenishment/returns', data)).data,
	approve: async (id: number) => (await api.post(`/replenishment/returns/${id}/approve`)).data,
	complete: async (id: number) => (await api.post(`/replenishment/returns/${id}/complete`)).data,
	cancel: async (id: number) => (await api.post(`/replenishment/returns/${id}/cancel`)).data
};

export const auditApi = {
	list: (params?: {
		action?: string;
		entity?: string;
		entityId?: string;
		q?: string;
		user?: string;
		userId?: number;
		start?: string;
		end?: string;
		sortBy?: string;
		sortDir?: string;
		page?: number;
		limit?: number;
	}) => api.get<PaginatedResponse<AuditLog>>('/audit-logs', { params }).then((r) => r.data)
};

export const unitsApi = {
	list: () => api.get<Unit[]>('/units').then((r) => r.data),
	dimensions: () => api.get<UnitDimension[]>('/units/dimensions').then((r) => r.data),
	create: (data: {
		code: string;
		name: string;
		symbol?: string;
		dimensionId?: number;
		dimensionCode?: string;
		factor?: number;
	}) => api.post<Unit>('/units', data).then((r) => r.data),
	update: (
		id: number,
		data: { name?: string; symbol?: string; dimensionId?: number; factor?: number }
	) => api.put<Unit>(`/units/${id}`, data).then((r) => r.data),
	remove: (id: number) => api.delete(`/units/${id}`).then((r) => r.data),
	productUnits: (productId: number, opts?: { includeCompatible?: boolean }) =>
		api
			.get<ProductUnit[]>(`/products/${productId}/units`, {
				params: opts?.includeCompatible ? { includeCompatible: true } : undefined
			})
			.then((r) => r.data),
	saveProductUnit: (productId: number, data: Record<string, unknown>) =>
		api.post<ProductUnit>(`/products/${productId}/units`, data).then((r) => r.data),
	deleteProductUnit: (productId: number, unitId: number) =>
		api.delete(`/products/${productId}/units/${unitId}`).then((r) => r.data)
};

export const pricingApi = {
	listBooks: () => api.get<{ priceBooks: any[] }>('/pricing/books').then((r) => r.data.priceBooks || []),
	createBook: (data: Record<string, unknown>) => api.post('/pricing/books', data).then((r) => r.data),
	updateBook: (id: number, data: Record<string, unknown>) =>
		api.put(`/pricing/books/${id}`, data).then((r) => r.data),
	deleteBook: (id: number) => api.delete(`/pricing/books/${id}`).then((r) => r.data),
	listRules: (bookId: number) =>
		api.get<{ rules: any[] }>(`/pricing/books/${bookId}/rules`).then((r) => r.data.rules || []),
	createRule: (bookId: number, data: Record<string, unknown>) =>
		api.post(`/pricing/books/${bookId}/rules`, data).then((r) => r.data),
	updateRule: (ruleId: number, data: Record<string, unknown>) =>
		api.put(`/pricing/rules/${ruleId}`, data).then((r) => r.data),
	deleteRule: (ruleId: number) => api.delete(`/pricing/rules/${ruleId}`).then((r) => r.data),
	listBookCustomers: (bookId: number) =>
		api
			.get<{ assignments: any[] }>(`/pricing/books/${bookId}/customers`)
			.then((r) => r.data.assignments || []),
	assignCustomerBook: (customerId: number, data: Record<string, unknown>) =>
		api.post(`/pricing/customers/${customerId}/books`, data).then((r) => r.data),
	deleteCustomerBook: (assignmentId: number) =>
		api.delete(`/pricing/customer-books/${assignmentId}`).then((r) => r.data),
	listAllCustomerPrices: (customerId?: number) =>
		api
			.get<{ prices: any[] }>('/pricing/customer-prices', {
				params: customerId ? { customerId } : undefined
			})
			.then((r) => r.data.prices || []),
	createCustomerPrice: (customerId: number, data: Record<string, unknown>) =>
		api.post(`/pricing/customers/${customerId}/prices`, data).then((r) => r.data),
	updateCustomerPrice: (priceId: number, data: Record<string, unknown>) =>
		api.put(`/pricing/customer-prices/${priceId}`, data).then((r) => r.data),
	deleteCustomerPrice: (priceId: number) =>
		api.delete(`/pricing/customer-prices/${priceId}`).then((r) => r.data),
	quote: (data: {
		customerId?: number | null;
		currency?: string;
		items: Array<{ productId: number; quantity: number; unitId?: number }>;
	}) =>
		api
			.post<{
				currency: string;
				items: Array<{
					productId: number;
					unitId?: number;
					unitFactor: number;
					quantity: number;
					baseQuantity: number;
					unitPrice: number;
					catalogUnitPrice: number;
					source: string;
					label: string;
					promotionId?: number;
					promotionName?: string;
					priceBookId?: number;
					priceRuleId?: number;
					customerPriceId?: number;
				}>;
			}>('/pricing/quote', data)
			.then((r) => r.data),
	approvePriceOverride: (data: {
		productId: number;
		unitId?: number;
		customerId?: number;
		approvedUnitPrice: string;
		reason?: string;
		ttlMinutes?: number;
	}) =>
		api
			.post<{
				ID: number;
				Code: string;
				ApprovedUnitPrice: number;
				ExpiresAt: string;
			}>('/sales/price-override/approve', data)
			.then((r) => r.data)
};

export const cashDrawerApi = {
	current: () =>
		api
			.get<{ session: Record<string, unknown> | null }>('/pos/cash-drawer/current')
			.then((r) => r.data),
	open: (startingCash: number, locationId = 0) =>
		api.post('/pos/cash-drawer/open', { startingCash, locationId }).then((r) => r.data),
	drop: (amount: number, reason = 'Safe drop') =>
		api.post('/pos/cash-drawer/drop', { amount, reason }).then((r) => r.data),
	close: (endingCash: number, notes = '') =>
		api.post('/pos/cash-drawer/close', { endingCash, notes }).then((r) => r.data),
	sessions: () =>
		api.get<{ sessions: Record<string, unknown>[] }>('/pos/cash-drawer/sessions').then((r) => r.data)
};

export const financeApi = {
	trialBalance: (params?: { from?: string; to?: string }) =>
		api.get<{ rows: TrialBalanceRow[] }>('/finance/trial-balance', { params }).then((r) => r.data),
	incomeStatement: (params?: { from?: string; to?: string }) =>
		api.get<IncomeStatement>('/finance/income-statement', { params }).then((r) => r.data),
	balanceSheet: (params?: { asOf?: string; from?: string; to?: string }) =>
		api.get<BalanceSheet>('/finance/balance-sheet', { params }).then((r) => r.data),
	arAging: () => api.get<{ buckets: ARAgingBucket[] }>('/finance/ar-aging').then((r) => r.data),
	receivables: (params?: { customerId?: number; includePaid?: boolean }) =>
		api
			.get<{ receivables: AccountsReceivable[] }>('/finance/receivables', { params })
			.then((r) => r.data),
	recordPayment: (data: {
		customerId: number;
		amount: number;
		method: string;
		notes?: string;
		allocations?: { AccountsReceivableID: number; Amount: number }[];
	}) => api.post<Payment>('/finance/payments', data).then((r) => r.data),
	writeOffReceivable: (id: number, reason?: string) =>
		api.post<AccountsReceivable>(`/finance/receivables/${id}/write-off`, { reason }).then((r) => r.data),
	customerAdvanceBalance: (customerId: number) =>
		api
			.get<{ customerId: number; available: string }>('/finance/advances', {
				params: { customerId }
			})
			.then((r) => r.data),
	applyAdvanceToAR: (data: {
		customerId: number;
		amount: number;
		accountsReceivableId?: number;
		notes?: string;
	}) => api.post('/finance/advances/apply', data).then((r) => r.data),
	apAging: () => api.get<{ buckets: APAgingBucket[] }>('/finance/ap-aging').then((r) => r.data),
	payables: (params?: { supplierId?: number; includePaid?: boolean }) =>
		api.get<{ payables: AccountsPayable[] }>('/finance/payables', { params }).then((r) => r.data),
	recordSupplierPayment: (data: {
		supplierId: number;
		amount: number;
		method: string;
		notes?: string;
		allocations?: { AccountsPayableID: number; Amount: number }[];
	}) => api.post<SupplierPayment>('/finance/supplier-payments', data).then((r) => r.data),
	accounts: (params?: { active?: boolean }) =>
		api.get<{ accounts: Account[] }>('/finance/accounts', { params }).then((r) => r.data),
	createAccount: (data: { code: string; name: string; type: string; description?: string }) =>
		api.post<Account>('/finance/accounts', data).then((r) => r.data),
	updateAccount: (id: number, data: { name?: string; description?: string; isActive?: boolean }) =>
		api.put<Account>(`/finance/accounts/${id}`, data).then((r) => r.data),
	deleteAccount: (id: number) =>
		api.delete<{ deleted: boolean }>(`/finance/accounts/${id}`).then((r) => r.data),
	periods: () => api.get<{ periods: AccountingPeriodRow[] }>('/finance/periods').then((r) => r.data),
	createPeriod: (data: { name?: string; startDate: string; endDate: string; notes?: string }) =>
		api.post<AccountingPeriodRow>('/finance/periods', data).then((r) => r.data),
	closePeriod: (id: number) =>
		api.post<AccountingPeriodRow>(`/finance/periods/${id}/close`).then((r) => r.data),
	closeFiscalYear: (id: number) =>
		api
			.post<{ period: AccountingPeriodRow; closingEntry: JournalEntryRow }>(
				`/finance/periods/${id}/close-year`
			)
			.then((r) => r.data),
	reopenPeriod: (id: number) =>
		api.post<AccountingPeriodRow>(`/finance/periods/${id}/reopen`).then((r) => r.data),
	journalEntries: (params?: Record<string, unknown>) =>
		api
			.get<{ entries: JournalEntryRow[]; total: number }>('/finance/journal-entries', { params })
			.then((r) => r.data),
	createJournalEntry: (data: {
		date?: string;
		reference?: string;
		description: string;
		lines: { accountId: number; debit: string; credit: string; description?: string }[];
	}) => api.post<JournalEntryRow>('/finance/journal-entries', data).then((r) => r.data),
	reverseJournalEntry: (id: number, reason?: string) =>
		api
			.post<JournalEntryRow>(`/finance/journal-entries/${id}/reverse`, { reason })
			.then((r) => r.data),
	postOpeningBalances: (data: {
		date?: string;
		reference?: string;
		description?: string;
		balances: { accountId?: number; accountCode?: string; amount: string; description?: string }[];
	}) => api.post<JournalEntryRow>('/finance/opening-balances', data).then((r) => r.data),
	expenses: (params?: {
		from?: string;
		to?: string;
		category?: string;
		status?: string;
		page?: number;
		limit?: number;
	}) =>
		api
			.get<{ expenses: Expense[]; total: number; page: number; limit: number }>('/finance/expenses', {
				params
			})
			.then((r) => r.data),
	createExpense: (data: {
		date?: string;
		category?: string;
		accountId?: number;
		paymentMethod?: string;
		amount: number;
		vendorName?: string;
		notes?: string;
		fromCashDrawer?: boolean;
	}) => api.post<Expense>('/finance/expenses', data).then((r) => r.data),
	voidExpense: (id: number, reason?: string) =>
		api.post<Expense>(`/finance/expenses/${id}/void`, { reason }).then((r) => r.data),
	taxClasses: () =>
		api.get<{ taxClasses: TaxClass[] }>('/finance/tax-classes').then((r) => r.data),
	createTaxClass: (data: {
		code: string;
		name: string;
		rate: number;
		isInclusive?: boolean;
		isDefault?: boolean;
		isActive?: boolean;
	}) => api.post<TaxClass>('/finance/tax-classes', data).then((r) => r.data),
	updateTaxClass: (
		id: number,
		data: {
			code?: string;
			name?: string;
			rate: number;
			isInclusive?: boolean;
			isDefault?: boolean;
			isActive?: boolean;
		}
	) => api.put<TaxClass>(`/finance/tax-classes/${id}`, data).then((r) => r.data),
	deleteTaxClass: (id: number) =>
		api.delete<{ deleted: boolean }>(`/finance/tax-classes/${id}`).then((r) => r.data)
};
