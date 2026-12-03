export interface RoleCarrier {
	Role?: { Name: string; Permissions?: { Name: string }[] } | string;
	role?: string;
}

export function extractRoleName(user: RoleCarrier | null | undefined): string {
	if (!user) return '';
	if (typeof user.Role === 'string' && user.Role.length > 0) {
		return user.Role;
	}
	if (
		user.Role &&
		typeof user.Role === 'object' &&
		typeof user.Role.Name === 'string' &&
		user.Role.Name.length > 0
	) {
		return user.Role.Name;
	}
	if (typeof user.role === 'string' && user.role.length > 0) {
		return user.role;
	}
	return '';
}

export function checkUserPermission(
	user: RoleCarrier | null | undefined,
	permissions: string[],
	permission: string
): boolean {
	if (extractRoleName(user) === 'Admin') {
		return true;
	}
	return permissions.includes(permission);
}
