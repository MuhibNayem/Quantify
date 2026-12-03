import { z } from 'zod/v4';

export const loginSchema = z.object({
	username: z.string().min(1, 'Username is required'),
	password: z.string().min(1, 'Password is required'),
	otp: z.string().optional()
});

export const registerSchema = z.object({
	username: z.string().min(3, 'Username must be at least 3 characters'),
	role: z.enum(['Staff', 'Customer']),
	firstName: z.string().min(1, 'First name is required'),
	lastName: z.string().min(1, 'Last name is required'),
	email: z.string().email('Enter a valid email address'),
	phoneNumber: z.string().min(1, 'Phone number is required'),
	address: z.string().optional()
});

export type LoginFormData = z.infer<typeof loginSchema>;
export type RegisterFormData = z.infer<typeof registerSchema>;
