import test from 'node:test';
import assert from 'node:assert/strict';
import { checkUserPermission, extractRoleName } from '../src/lib/stores/permissions.ts';

test('extractRoleName handles object Role, string Role, and fallback role field', () => {
	assert.equal(extractRoleName({ Role: { Name: 'Admin' } }), 'Admin');
	assert.equal(extractRoleName({ Role: 'Manager' }), 'Manager');
	assert.equal(extractRoleName({ Role: { Name: '' }, role: 'Admin' }), 'Admin');
	assert.equal(extractRoleName(null), '');
	assert.equal(extractRoleName(undefined), '');
});

test('Admin role bypasses all permission checks even with empty permissions list', () => {
	assert.equal(checkUserPermission({ Role: { Name: 'Admin' } }, [], 'pos.price_override'), true);
	assert.equal(checkUserPermission({ Role: 'Admin' }, [], 'finance.manage'), true);
	assert.equal(checkUserPermission({ role: 'Admin' }, [], 'pricing.write'), true);
});

test('Manager, Staff, and Customer remain strictly permission-gated', () => {
	for (const roleName of ['Manager', 'Staff', 'Customer']) {
		assert.equal(
			checkUserPermission({ Role: { Name: roleName } }, [], 'pos.price_override'),
			false,
			`${roleName} without explicit permission must be denied`
		);
		assert.equal(
			checkUserPermission({ Role: { Name: roleName } }, ['pos.view'], 'pos.price_override'),
			false,
			`${roleName} with unrelated permission must be denied`
		);
		assert.equal(
			checkUserPermission(
				{ Role: { Name: roleName } },
				['pos.price_override'],
				'pos.price_override'
			),
			true,
			`${roleName} with explicit permission must be allowed`
		);
	}
});

test('unauthenticated user or non-exact casing does not bypass', () => {
	assert.equal(checkUserPermission(null, [], 'pos.view'), false);
	assert.equal(checkUserPermission({ Role: { Name: 'admin' } }, [], 'pos.view'), false);
});
