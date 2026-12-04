import api from '$lib/api';
import type { PaginatedResponse } from '$lib/types';

export const ordersApi = {
    listOrders: async (params?: Record<string, unknown>) => {
        const response = await api.get<PaginatedResponse<any> & { data?: any[] }>('/sales/history', { params });
        const body = response.data;
        if (Array.isArray(body)) {
            return { data: body, orders: body, items: body, total: body.length };
        }
        const rows = Array.isArray(body?.data)
            ? body.data
            : Array.isArray((body as any)?.orders)
              ? (body as any).orders
              : [];
        return { ...body, data: rows, orders: rows, items: rows };
    },

    getOrder: async (orderNumber: string) => {
        const response = await api.get(`/sales/orders/${orderNumber}`);
        return response.data;
    }
};
