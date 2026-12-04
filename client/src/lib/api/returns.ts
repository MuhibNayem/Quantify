import api from '$lib/api';
import { invalidateCache } from '$lib/cache';

export const returnsApi = {
	// Request a customer return for an order (backend expects order_number)
	requestReturn: async (
		orderNumber: string,
		items: { order_item_id: number; quantity: number; reason: string; condition: string }[]
	) => {
		const response = await api.post('/returns/request', {
			order_number: orderNumber,
			items
		});
		return response.data;
	},

	// Process a customer return (Approve/Reject)
	processReturn: async (returnId: number, action: 'approve' | 'reject', notes?: string) => {
		const response = await api.post(`/returns/${returnId}/process`, {
			action,
			notes
		});
		invalidateCache('products:');
		invalidateCache('dashboard:');
		return response.data;
	},

	// Get full customer return details
	getReturn: async (returnId: number) => {
		const response = await api.get(`/returns/${returnId}`);
		return response.data;
	},

	// List customer returns with server-side filtering, sorting, and pagination
	listReturns: async (
		statusOrParams?:
			| string
			| {
					status?: string;
					scope?: string;
					q?: string;
					returnNumber?: string;
					customer?: string;
					loggedBy?: string;
					orderNumber?: string;
					items?: string;
					refund?: string;
					sortBy?: string;
					sortDir?: string;
					page?: number;
					limit?: number;
			  }
	) => {
		const params: Record<string, string | number> = {};
		if (typeof statusOrParams === 'string') {
			if (statusOrParams) params.status = statusOrParams;
		} else if (statusOrParams) {
			for (const [k, v] of Object.entries(statusOrParams)) {
				if (v !== undefined && String(v).trim() !== '') params[k] = v;
			}
		}
		const response = await api.get('/returns', { params });
		return response.data;
	}
};
