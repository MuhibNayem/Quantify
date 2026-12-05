import type { ComponentType } from 'svelte';
import {
	LayoutDashboard,
	Boxes,
	Workflow,
	Activity,
	ActivitySquare,
	ArrowRightLeft,
	Barcode,
	Bell,
	UploadCloud,
	Users2,
	Sparkles,
	Clock,
	Users,
	Settings,
	ShoppingBag,
	ShoppingCart,
	PackageMinus,
	PackagePlus,
	BadgeDollarSign,
	ShieldCheck,
	Landmark,
	Undo2,
	BarChart3,
	Scissors,
	ClipboardCheck,
	Archive,
	Crown,
	Contact,
	Siren,
	SlidersHorizontal,
	Route,
	FileChartColumn,
	ScrollText,
	HandCoins,
	Receipt,
	Wallet,
	CalendarRange,
	Settings2,
	Megaphone,
	Building2,
	Store,
	FileText,
	BrainCircuit,
	KeyRound,
	PackageSearch,
	CalendarClock,
	Mail,
	Layers,
	ListOrdered
} from 'lucide-svelte';

export type NavSubItem = {
	label: string;
	description?: string;
	href: string;
	icon?: ComponentType;
	permission?: string;
	/** Grants visibility if the user has ANY of the listed permissions. */
	anyPermission?: string[];
	/** When true, only exact pathname matches mark this link active. */
	exact?: boolean;
	/** When true, also matches the bare pathname when no query params are set. */
	defaultForPath?: boolean;
};

export type NavItem = {
	id: string;
	label: string;
	description?: string;
	/** Target URL for direct links. Omit for pure collapsible submenu groups. */
	href?: string;
	icon: ComponentType;
	permission?: string;
	/** Grants visibility if the user has ANY of the listed permissions. */
	anyPermission?: string[];
	/** When true, only exact pathname matches mark this link active. */
	exact?: boolean;
	/** Nested submenu items rendered inside an accessible collapsible tree. */
	children?: NavSubItem[];
	/** Default expanded state when no saved user preference exists. */
	defaultOpen?: boolean;
};

export type NavSection = {
	title: string;
	items: NavItem[];
};

export const navSections: NavSection[] = [
	{
		title: 'Core',
		items: [
			{
				id: 'overview',
				label: 'Overview',
				description: 'Live metrics and health',
				href: '/',
				icon: LayoutDashboard,
				exact: true
			},
			{
				id: 'pos',
				label: 'POS',
				description: 'Checkout & payments',
				href: '/pos',
				icon: Sparkles,
				permission: 'pos.view'
			}
		]
	},
	{
		title: 'Commerce',
		items: [
			{
				id: 'sales',
				label: 'Sales & Orders',
				description: 'Orders & customer returns',
				icon: ShoppingBag,
				defaultOpen: true,
				children: [
					{
						label: 'Orders',
						description: 'Sales & order history',
						href: '/orders',
						icon: ShoppingBag,
						permission: 'pos.view'
					},
					{
						label: 'Customer Returns',
						description: 'Return requests & refunds',
						href: '/returns',
						icon: Undo2,
						anyPermission: ['returns.manage', 'returns.request']
					},
					{
						label: 'Warranty & Service',
						description: 'Lookup by serial/IMEI, claims & repairs',
						href: '/warranty',
						icon: ShieldCheck,
						anyPermission: ['pos.access', 'returns.manage']
					}
				]
			},
			{
				id: 'crm',
				label: 'CRM & Loyalty',
				description: 'Customers, tiers & rewards',
				icon: Users,
				permission: 'crm.view',
				children: [
					{
						label: 'Customers',
						description: 'Profiles, contacts & purchase history',
						href: '/crm?view=customers',
						icon: Contact,
						permission: 'crm.view',
						defaultForPath: true
					},
					{
						label: 'Loyalty Program',
						description: 'Tiers, points economy & top members',
						href: '/crm?view=loyalty',
						icon: Crown,
						permission: 'loyalty.read'
					}
				]
			},
			{
				id: 'inventory',
				label: 'Inventory',
				description: 'Catalog & bulk imports',
				icon: Boxes,
				defaultOpen: true,
				children: [
					{
						label: 'Products',
						description: 'Catalog items, pricing & scan-to-add',
						href: '/catalog?tab=products',
						icon: Boxes,
						permission: 'products.read',
						defaultForPath: true
					},
					{
						label: 'Categories',
						description: 'Top-level product categories',
						href: '/catalog?tab=categories',
						icon: Boxes,
						permission: 'products.read'
					},
					{
						label: 'Sub-categories',
						description: 'Nested category tree',
						href: '/catalog?tab=sub-categories',
						icon: Boxes,
						permission: 'products.read'
					},
					{
						label: 'Suppliers',
						description: 'Vendors, price lists & lead times',
						href: '/catalog?tab=suppliers',
						icon: Boxes,
						permission: 'products.read'
					},
					{
						label: 'Locations',
						description: 'Stores & warehouses',
						href: '/catalog?tab=locations',
						icon: Boxes,
						permission: 'products.read'
					},
					{
						label: 'Global category mapping',
						description: 'Map marketplace categories to yours',
						href: '/catalog?tab=mappings',
						icon: Boxes,
						permission: 'categories.read'
					},
					{
						label: 'Bulk Ops',
						description: 'Imports, exports & automation',
						href: '/bulk',
						icon: UploadCloud,
						permission: 'bulk.import'
					}
				]
			},
			{
				id: 'operations',
				label: 'Operations',
				description: 'Control tower, batches, transfers, counts & labels',
				icon: Workflow,
				permission: 'inventory.view',
				defaultOpen: true,
				children: [
					{
						label: 'Overview',
						description: 'Live control tower, expiry watch & stock movements',
						href: '/operations?task=overview',
						icon: LayoutDashboard,
						permission: 'inventory.view',
						defaultForPath: true
					},
					{
						label: 'Batches & Lots',
						description: 'Global FEFO batch explorer & expiry management',
						href: '/operations?task=batches',
						icon: Boxes,
						permission: 'inventory.view'
					},
					{
						label: 'Adjust Stock',
						description: 'Correct on-hand stock with reason codes',
						href: '/operations?task=adjust',
						icon: Activity,
						permission: 'products.write'
					},
					{
						label: 'Receive Batch',
						description: 'Post a new traceable inventory batch',
						href: '/operations?task=receive',
						icon: PackagePlus,
						permission: 'products.write'
					},
					{
						label: 'Stock Transfers',
						description: 'Move stock between locations',
						href: '/operations?task=transfer',
						icon: ArrowRightLeft,
						permission: 'products.write'
					},
					{
						label: 'Split Batch',
						description: 'Cut coils, spools or bulk packs into remnants',
						href: '/operations?task=split',
						icon: Scissors,
						permission: 'inventory.write'
					},
					{
						label: 'Cycle Count',
						description: 'Location stocktake & variance posting',
						href: '/operations?task=count',
						icon: ClipboardCheck,
						permission: 'inventory.write'
					},
					{
						label: 'Labels & Barcodes',
						description: 'Barcode lookup, Code 128 & QR printing',
						href: '/operations?task=labels',
						icon: Barcode,
						permission: 'inventory.view'
					}
				]
			},
			{
				id: 'procurement',
				label: 'Procurement',
				description: 'Replenishment & supplier returns',
				icon: ShoppingCart,
				children: [
					{
						label: 'Purchase Orders',
						description: 'Replenishment & receiving',
						href: '/purchase-orders',
						icon: ShoppingCart,
						permission: 'inventory.view'
					},
					{
						label: 'Purchase Returns',
						description: 'Supplier returns & credit notes',
						href: '/purchase-returns',
						icon: PackageMinus,
						permission: 'inventory.view'
					}
				]
			},
			{
				id: 'pricing-offers',
				label: 'Pricing & Offers',
				description: 'Price books, contracts & deals',
				icon: BadgeDollarSign,
				children: [
					{
						label: 'Pricing',
						description: 'Contracts & price books',
						href: '/pricing',
						icon: BadgeDollarSign,
						permission: 'pricing.read'
					},
					{
						label: 'Promotions',
						description: 'Live, scheduled & paused campaigns',
						href: '/promotions?view=campaigns',
						icon: Megaphone,
						permission: 'products.write',
						defaultForPath: true
					},
					{
						label: 'Promotion Archive',
						description: 'Retired campaigns you can restore',
						href: '/promotions?view=archive',
						icon: Archive,
						permission: 'products.write'
					}
				]
			}
		]
	},
	{
		title: 'Finance & Insights',
		items: [
			{
				id: 'finance',
				label: 'Finance',
				description: 'Ledger, statements, AR & AP',
				icon: Landmark,
				permission: 'reports.financial',
				children: [
					{
						label: 'Statements',
						description: 'P&L, balance sheet & trial balance',
						href: '/finance?view=statements',
						icon: FileChartColumn,
						permission: 'reports.financial',
						defaultForPath: true
					},
					{
						label: 'Journal Entries',
						description: 'Double-entry postings & reversals',
						href: '/finance?view=journals',
						icon: ScrollText,
						permission: 'reports.financial'
					},
					{
						label: 'Receivables',
						description: 'Customer credit & collections',
						href: '/finance?view=receivables',
						icon: HandCoins,
						permission: 'reports.financial'
					},
					{
						label: 'Payables',
						description: 'Supplier bills & payments',
						href: '/finance?view=payables',
						icon: Receipt,
						permission: 'reports.financial'
					},
					{
						label: 'Expenses',
						description: 'Shop operating expenses',
						href: '/finance?view=expenses',
						icon: Wallet,
						permission: 'reports.financial'
					},
					{
						label: 'Periods',
						description: 'Open & close accounting periods',
						href: '/finance?view=periods',
						icon: CalendarRange,
						permission: 'reports.financial'
					},
					{
						label: 'Accounting Setup',
						description: 'Chart of accounts & tax classes',
						href: '/finance?view=setup',
						icon: Settings2,
						permission: 'reports.financial'
					}
				]
			},
			{
				id: 'analytics',
				label: 'Analytics',
				description: 'Forecasting & performance reports',
				icon: BarChart3,
				children: [
					{
						label: 'Overview',
						description: 'Sales, profit & what needs attention',
						href: '/reports?view=overview',
						icon: LayoutDashboard,
						permission: 'reports.view',
						defaultForPath: true
					},
					{
						label: 'Sales',
						description: 'Busy hours, staff, categories, customers',
						href: '/reports?view=sales',
						icon: BarChart3,
						permission: 'reports.view'
					},
					{
						label: 'Items sold',
						description: 'Every product: qty, avg sell & buy, profit',
						href: '/reports?view=items',
						icon: ListOrdered,
						permission: 'reports.sales'
					},
					{
						label: 'Inventory',
						description: 'Stock value, age, slow movers, losses',
						href: '/reports?view=inventory',
						icon: Boxes,
						permission: 'reports.view'
					},
					{
						label: 'Finance',
						description: 'Margins, tax, cash drawers, till audit',
						href: '/reports?view=financial',
						icon: Landmark,
						permission: 'reports.view'
					},
					{
						label: 'Product performance',
						description: 'Sales by batch, buy vs sell price',
						href: '/reports?view=products',
						icon: PackageSearch,
						permission: 'reports.view'
					},
					{
						label: 'Scheduled reports',
						description: 'Daily / weekly / monthly reports',
						href: '/reports?view=periodic',
						icon: CalendarClock,
						permission: 'reports.view'
					},
					{
						label: 'AI Forecasts',
						description: 'Demand forecasts, churn & reorders',
						href: '/intelligence',
						icon: ActivitySquare,
						permission: 'reports.sales'
					}
				]
			}
		]
	},
	{
		title: 'Control',
		items: [
			{
				id: 'notifications-group',
				label: 'Notifications',
				description: 'Inbox history & alert rules',
				icon: Bell,
				children: [
					{
						label: 'Notification Center',
						description: 'Inbox & past notification history',
						href: '/notifications',
						icon: Bell,
						permission: 'notifications.read'
					},
					{
						label: 'Live Alerts',
						description: 'Stock, expiry & overstock incidents',
						href: '/alerts?view=live',
						icon: Siren,
						permission: 'alerts.view',
						defaultForPath: true
					},
					{
						label: 'Stock Thresholds',
						description: 'Per-product alert levels',
						href: '/alerts?view=thresholds',
						icon: SlidersHorizontal,
						permission: 'alerts.manage'
					},
					{
						label: 'Alert Routing',
						description: 'Who gets which alert, and how',
						href: '/alerts?view=routing',
						icon: Route,
						permission: 'alerts.manage'
					}
				]
			},
			{
				id: 'team-access',
				label: 'Team & Access',
				description: 'Shifts, roles & audit trail',
				icon: Users2,
				children: [
					{
						label: 'Time Tracking',
						description: 'Clock in/out and manage shifts',
						href: '/time-tracking',
						icon: Clock
					},
					{
						label: 'User Access',
						description: 'Approvals & roles',
						href: '/users',
						icon: Users2,
						permission: 'users.view'
					},
					{
						label: 'Audit Trail',
						description: 'Activity & change history',
						href: '/audit',
						icon: ShieldCheck,
						permission: 'reports.financial'
					}
				]
			},
			{
				id: 'settings',
				label: 'Settings',
				description: 'Configuration & RBAC',
				href: '/settings',
				icon: Settings,
				permission: 'settings.view',
				children: [
					{
						label: 'Business Profile',
						description: 'Name, currency, timezone & language',
						href: '/settings?view=general',
						icon: Building2,
						permission: 'settings.view',
						defaultForPath: true
					},
					{
						label: 'Sales & POS',
						description: 'Tax, bargaining & discount guardrails',
						href: '/settings?view=sales',
						icon: Store,
						permission: 'settings.view'
					},
					{
						label: 'Pricing & Costing',
						description: 'Batch prices, MRP & FIFO/WAC costing',
						href: '/settings?view=inventory',
						icon: Layers,
						permission: 'settings.view'
					},
					{
						label: 'Warranty & Serials',
						description: 'Cover, receipts & claims',
						href: '/settings?view=warranty',
						icon: ShieldCheck,
						permission: 'settings.view'
					},
					{
						label: 'Loyalty Rules',
						description: 'Points earning, redemption & tiers',
						href: '/settings?view=loyalty',
						icon: Crown,
						permission: 'settings.view'
					},
					{
						label: 'Policies',
						description: 'Returns, privacy & terms',
						href: '/settings?view=policies',
						icon: FileText,
						permission: 'settings.view'
					},
					{
						label: 'Scheduled reports',
						description: 'Sales & purchase reports by day, week or month',
						href: '/settings?view=reports',
						icon: CalendarClock,
						permission: 'settings.view'
					},
					{
						label: 'Email & Templates',
						description: 'Customer emails, PO portal & invoice layouts',
						href: '/settings?view=templates',
						icon: Mail,
						permission: 'settings.view'
					},
					{
						label: 'AI & Automation',
						description: 'Providers, on-device AI & features',
						href: '/settings?view=ai',
						icon: BrainCircuit,
						permission: 'settings.view'
					},
					{
						label: 'My Notifications',
						description: 'Alerts you receive & broadcasts',
						href: '/settings?view=notifications',
						icon: Bell,
						permission: 'settings.view'
					},
					{
						label: 'Security & Access',
						description: 'Two-step verification & roles',
						href: '/settings?view=security',
						icon: KeyRound,
						permission: 'roles.view'
					}
				]
			}
		]
	}
];

export function isNavRouteActive(
	href: string,
	pathname: string,
	search = '',
	exact = false,
	defaultForPath = false
): boolean {
	const [targetPath, targetQuery] = href.split('?');
	const pathMatches =
		exact || targetPath === '/'
			? pathname === targetPath
			: pathname === targetPath || pathname.startsWith(`${targetPath}/`);

	if (!pathMatches) return false;
	if (!targetQuery) return true;

	const currentParams = new URLSearchParams(search);
	const targetParams = new URLSearchParams(targetQuery);

	let allMatch = true;
	let anyPresent = false;
	for (const [k, v] of targetParams.entries()) {
		const actual = currentParams.get(k);
		if (actual !== null) anyPresent = true;
		if (actual !== v) allMatch = false;
	}

	if (allMatch) return true;
	if (defaultForPath && !anyPresent && pathname === targetPath) return true;
	return false;
}

export function flattenNavLinks(
	sections: NavSection[]
): { label: string; href: string; exact?: boolean; defaultForPath?: boolean }[] {
	const links: { label: string; href: string; exact?: boolean; defaultForPath?: boolean }[] = [];
	for (const section of sections) {
		for (const item of section.items) {
			if (item.href) {
				links.push({ label: item.label, href: item.href, exact: item.exact });
			}
			if (item.children) {
				for (const child of item.children) {
					links.push({
						label: child.label,
						href: child.href,
						exact: child.exact,
						defaultForPath: child.defaultForPath
					});
				}
			}
		}
	}
	return links;
}
