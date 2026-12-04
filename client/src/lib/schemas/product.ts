import { z } from 'zod/v4';

export const productSchema = z.object({
	sku: z.string().min(1, 'SKU is required'),
	name: z.string().min(1, 'Name is required').max(255, 'Name is too long'),
	description: z.string().optional(),
	brand: z.string().max(100, 'Brand is too long').optional(),
	imageUrls: z.string().optional(),
	// The server requires these; validate here so the user sees it on the field.
	categoryId: z.string().min(1, 'Choose a category'),
	subCategoryId: z.string().optional(),
	supplierId: z.string().min(1, 'Choose a supplier'),
	locationId: z.string().min(1, 'Choose a stock location'),
	purchasePrice: z.coerce.number().min(0, 'Must be positive').optional(),
	sellingPrice: z.coerce
		.number({ error: 'Set a selling price' })
		.gt(0, 'Set a selling price above zero'),
	status: z.string().min(1, 'Status is required'),
	barCodeUPC: z.string().min(1, 'Barcode/UPC is required')
});

export type ProductFormData = z.infer<typeof productSchema>;
