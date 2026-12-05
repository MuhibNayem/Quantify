export interface BaseEntity {
	ID: number;
	Reasoning?: string;
	GeneratedAt: string;
	CreatedAt?: string;
	UpdatedAt?: string;
}

export interface Category extends BaseEntity {
	Name: string;
	SubCategories?: SubCategory[];
}

export interface SubCategory extends BaseEntity {
	Name: string;
	CategoryID: number;
	Category: Category;
}

export interface Supplier extends BaseEntity {
	Name: string;
	ContactPerson?: string;
	Email?: string;
	Phone?: string;
	Address?: string;
}

export interface Location extends BaseEntity {
	Name: string;
	Address?: string;
}

export interface Promotion {
	ID: number;
	Name: string;
	Description?: string;
	DiscountType: 'PERCENTAGE' | 'FIXED_AMOUNT';
	DiscountValue: number;
	StartDate: string;
	EndDate: string;
	IsActive: boolean;
	Priority: number;
	ArchivedAt?: string | null;
	ProductID?: number;
	CategoryID?: number;
	SubCategoryID?: number;
	Product?: Product;
	Category?: Category;
	SubCategory?: SubCategory;
	CreatedAt: string;
	UpdatedAt: string;
}

export interface CreatePromotionRequest {
	name: string;
	description?: string;
	discountType: 'PERCENTAGE' | 'FIXED_AMOUNT';
	discountValue: number;
	startDate: string;
	endDate: string;
	priority?: number;
	isActive?: boolean;
	productId?: number;
	categoryId?: number;
	subCategoryId?: number;
}

export type UpdatePromotionRequest = Partial<CreatePromotionRequest>;

// Your existing Product type
export interface Product extends BaseEntity {
	SKU: string;
	Name: string;
	Description?: string;
	CategoryID?: number;
	SubCategoryID?: number;
	SupplierID?: number;
	Brand?: string;
	PurchasePrice?: number;
	SellingPrice?: number;
	BarcodeUPC?: string;
	ImageURLs?: string;
	Status?: string;
	LocationID?: number;
	Category?: Category;
	SubCategory?: SubCategory;
	Supplier?: Supplier;
	Location?: Location;
	BaseUnitID?: number;
	BaseUnit?: Unit;
	OnHand?: number;
	BatchCount?: number;
	AllowFractional?: boolean;
	ProductUnits?: ProductUnit[];
	TaxClassID?: number | null;
	TaxClass?: TaxClass;
}

// The paginated response type
export interface PaginatedProducts {
	currentPage: number;
	itemsPerPage: number;
	totalItems: number;
	totalPages: number;
	products: Product[];
}

export interface Batch extends BaseEntity {
	ProductID: number;
	LocationID?: number;
	BatchNumber: string;
	Quantity: number;
	UnitCost?: number;
	ExpiryDate?: string | null;
}

/** Per-product alert thresholds. 0 means that check is off. */
export interface ProductAlertRule {
	ID?: number;
	ProductID: number;
	Product?: Product;
	LowStockLevel: number;
	OverStockLevel: number;
	ExpiryAlertDays: number;
	UpdatedAt?: string;
}

export interface Alert extends BaseEntity {
	ProductID: number;
	Type: string;
	Message: string;
	TriggeredAt: string;
	Status: string;
	BatchID?: number;
	Batch?: Batch;
	Product?: Product;
}

export interface ReorderSuggestion extends BaseEntity {
	ProductID: number;
	SupplierID: number;
	CurrentStock: number;
	PredictedDemand: number;
	SuggestedOrderQuantity: number;
	LeadTimeDays: number;
	Status: string;
	SuggestedAt: string;
	Product?: Product;
	Supplier?: Supplier;
}

export interface PurchaseOrder extends BaseEntity {
	PONumber?: string;
	SupplierID: number;
	Supplier?: Supplier;
	Status: string;
	TotalAmount?: number;
	OrderDate: string;
	ExpectedDeliveryDate?: string | null;
	ActualDeliveryDate?: string | null;
	CreatedBy?: number;
	ApprovedBy?: number | null;
	InputVATAmount?: string;
	LandedCostAmount?: string;
	ShareToken?: string;
	SharedAt?: string | null;
	SentToEmail?: string;
	SupplierViewedAt?: string | null;
	SupplierAcknowledgedAt?: string | null;
	SupplierNote?: string;
	Notes?: string;
	PurchaseOrderItems?: PurchaseOrderItem[];
}

export interface DocumentTemplate {
	id: number;
	code: string;
	kind: 'email' | 'invoice';
	name: string;
	description: string;
	subject: string;
	body_html: string;
	accent_color: string;
	config_json: string;
	is_active: boolean;
	updated_by?: number | null;
	created_at: string;
	updated_at: string;
}

export interface RenderedTemplate {
	code: string;
	kind: string;
	subject: string;
	html: string;
	text: string;
	variables: Record<string, string>;
	public_url?: string;
}

export interface SMTPStatus {
	configured: boolean;
	host: string;
	port: number;
	sender: string;
	sender_name?: string;
	needs_verified_sender?: boolean;
	provider: string;
}

export interface PublicPurchaseOrder {
	po_number: string;
	id: number;
	status: string;
	order_date: string;
	expected_delivery_date?: string | null;
	notes?: string;
	supplier_viewed_at?: string | null;
	supplier_acknowledged_at?: string | null;
	supplier_note?: string;
	business: {
		name: string;
		address: string;
		phone: string;
		email: string;
		currency: string;
		locale: string;
	};
	supplier: {
		name: string;
		contact_person?: string;
		email?: string;
		phone?: string;
		address?: string;
	};
	items: Array<{
		id: number;
		product_name: string;
		sku: string;
		ordered_quantity: number;
		received_quantity: number;
		unit_symbol: string;
		unit_price: number;
		line_total: number;
	}>;
	subtotal: number;
	total_amount: number;
	template_accent?: string;
	template_body?: string;
	template_config?: Record<string, any>;
}

export interface PurchaseOrderItem extends BaseEntity {
	PurchaseOrderID: number;
	ProductID: number;
	OrderedQuantity: number;
	ReceivedQuantity: number;
	UnitID?: number | null;
	Unit?: Unit;
	UnitFactor?: number;
	BaseOrderedQuantity?: number;
	BaseReceivedQuantity?: number;
	UnitPrice: number;
	Product?: Product;
}

export interface StockTransfer extends BaseEntity {
	ProductID: number;
	SourceLocationID: number;
	DestLocationID: number;
	Quantity: number;
	Status?: string;
}

export interface StockAdjustment extends BaseEntity {
	ProductID: number;
	LocationID: number;
	Type: string;
	Quantity: number;
	ReasonCode: string;
	Notes: string;
	AdjustedBy: number;
	AdjustedAt: string;
	PreviousQuantity: number;
	NewQuantity: number;
}

export interface DemandForecast extends BaseEntity {
	ProductID: number;
	ForecastPeriod: string;
	PredictedDemand: number;
	ConfidenceScore?: number;
	Reasoning?: string;
	GeneratedAt: string;
	Product?: Product;
}

export interface ChurnRisk {
	churn_risk_score: number;
	risk_level: string;
	primary_factors: string[];
	retention_strategy: string;
	suggested_discount: number;
}

export interface BulkImportValidationResult {
	totalRecords: number;
	validRecords: number;
	invalidRecords: number;
	errors: string[];
	validProducts: Array<Record<string, unknown>>;
	newEntities: {
		categories: Record<string, boolean>;
		suppliers: Record<string, boolean>;
		locations: Record<string, boolean>;
	};
}

export interface BulkExportResult {
	downloadUrl: string;
}

export interface BulkImportJob extends BaseEntity {
	type: string;
	status: string;
	payload?: string;
	result?: string | BulkImportValidationResult;
	lastError?: string;
	retryCount?: number;
	maxRetries?: number;
	message?: string;
	CreatedAt: string;
	UpdatedAt: string;
}

export interface LoyaltyAccount extends BaseEntity {
	UserID: number;
	Points: number;
	Tier: string;
}

export interface Permission {
	ID: number;
	Name: string;
	Description: string;
	Group: string;
}

export interface Role {
	ID: number;
	Name: string;
	Description: string;
	IsSystem: boolean;
	Permissions?: Permission[];
}

export interface UserSummary extends BaseEntity {
	Username: string;
	Role: Role; // Updated from string
	IsActive: boolean;
	FirstName?: string;
	LastName?: string;
	Email?: string;
	PhoneNumber?: string;
	Address?: string;
	loyalty?: LoyaltyAccount;
	Permissions?: string[];
}

export interface PaginatedUsers {
	currentPage: number;
	itemsPerPage: number;
	totalItems: number;
	totalPages: number;
	users: UserSummary[];
}

export interface SupplierPerformance {
	supplierId: number;
	supplierName: string;
	averageLeadTimeDays: number;
	onTimeDeliveryRate: number;
}

export interface Notification extends BaseEntity {
	UserID: number;
	Type: string;
	Title: string;
	Message: string;
	Payload?: string | null;
	IsRead: boolean;
	ReadAt?: string | null;
	TriggeredAt: string;
}

export interface NotificationPageResponse {
	items: Notification[];
	total: number;
	unreadCount: number;
	types: string[];
	limit: number;
	offset: number;
}

export interface DashboardSummary {
	stats: {
		products: number;
		categories: number;
		suppliers: number;
		alerts: number;
	};
	recentProducts: Product[];
	recentAlerts: Alert[];
	suggestions: ReorderSuggestion[];
	chartData: number[];
	trend: {
		direction: 'up' | 'down' | 'neutral';
		percentage: number;
	};
}

export interface TimeClock extends BaseEntity {
	UserID: number;
	ClockIn: string;
	ClockOut?: string | null;
	BreakStart?: string | null;
	BreakEnd?: string | null;
	Status: string;
	Notes?: string;
}

export interface TeamStatus {
	avatar: string;
	name: string;
	role: string;
	status: 'active' | 'break' | 'offline';
	hours: string;
}

export interface AttendanceDay {
	day: string;
	present: number;
	absent: number;
	late: number;
}

export interface TeamOverview {
	totalHours: string;
	progress: number;
	attendance: AttendanceDay[];
}

export interface WeeklySummary {
	todayHours: string;
	weeklyHours: string;
	weeklyProgress: number;
	todayProgress?: number;
}

// New Report Interfaces
export interface StockAgingItem {
	ProductID: number;
	ProductName: string;
	SKU: string;
	Quantity: number;
	DaysInStock: number;
	Value: number;
}

export interface DeadStockItem {
	ProductID: number;
	ProductName: string;
	SKU: string;
	Quantity: number;
	LastSaleDate: string;
	Value: number;
	DaysSinceLastSale: number;
}

export interface HourlySalesHeatmap {
	DayOfWeek: string;
	HourOfDay: number;
	TotalSales: number;
	TransactionCount: number;
}

export interface BasketAnalysisItem {
	ProductA: number;
	ProductAName: string;
	ProductB: number;
	ProductBName: string;
	Frequency: number;
}

export interface EmployeeSalesPerformance {
	EmployeeID: number;
	EmployeeName: string;
	TotalSales: number;
	TransactionCount: number;
	AverageTicketSize: number;
}

export interface CategoryPerformance {
	CategoryID: number;
	CategoryName: string;
	TotalSales: number;
	TotalUnits?: number; // Kept for backward compatibility if needed
	ItemCount: number;
	TotalCost: number;
	GrossMargin: number;
	MarginPercent: number;
}

export interface GMROIReport {
	TotalRevenue: number;
	COGS: number;
	GrossMargin: number;
	AverageInventoryVal: number;
	GMROI: number;
}

export interface VoidAuditLog {
	TransactionID: number;
	CashierName: string;
	VoidedAmount: number;
	Reason: string;
	Timestamp: string;
	RiskScore: string;
	VoidCount: number;
	TotalVoidValue: number;
}

export interface TaxLiabilityItem {
	TaxRate: number;
	TaxableAmount: number;
	TaxAmount: number;
}

export interface TaxLiabilityReport {
	TotalTax: number;
	Breakdown: {
		RateName: string;
		Rate: number;
		TaxableAmount: number;
		TaxAmount: number;
	}[];
}

export interface CashReconciliation {
	SessionID: number;
	CashierName: string;
	OpeningBalance: number;
	ClosingBalance: number;
	SystemCalculated: number;
	Discrepancy: number;
}

export interface CustomerInsight {
	UserID: number;
	Username: string;
	FullName: string;
	Email: string;
	TotalSpent: number;
	OrderCount: number;
	LastOrderDate: string;
	DaysSinceLastOrder: number;
	VisitCount: number;
	LastVisitDate: string;
	Segment: string;
}

export interface ShrinkageReport {
	ProductID: number;
	ProductName: string;
	LostQuantity: number;
	LostValue: number;
	Reason: string;
}

export interface ReturnsAnalysis {
	ProductID: number;
	ProductName: string;
	ReturnCount: number;
	ReturnRate: number;
	Reason: string;
}

export interface PaginatedResponse<T> {
	items?: T[];
	data?: T[];
	total: number;
	page: number;
	limit: number;
}

export interface PaymentRequest {
	payment_method: 'bkash' | 'card' | 'cash';
	amount: number;
	currency?: string;
	description?: string;
	order_id?: number;
	customer_id?: number;
}

export interface PaymentResponse {
	payment_url?: string;
	transaction_id?: string;
	status: string;
}

export interface PurchaseReturn {
	ID: number;
	PurchaseOrderID: number;
	SupplierID: number;
	Status: 'PENDING' | 'APPROVED' | 'COMPLETED' | 'CANCELLED';
	Reason: string;
	TotalAmount: number;
	CreatedAt: string;
	UpdatedAt?: string;
	PurchaseOrder?: PurchaseOrder;
	Supplier?: Supplier;
	Items?: PurchaseReturnItem[];
}

export interface PurchaseReturnItem {
	ID: number;
	PurchaseReturnID: number;
	ProductID: number;
	Quantity: number;
	UnitPrice: number;
	Product?: Product;
}

export interface AuditLog {
	ID: number;
	Action: string;
	Entity: string;
	EntityID: string;
	UserID: number;
	User?: { Username: string; Email: string };
	Changes: string;
	IPAddress: string;
	UserAgent: string;
	Timestamp: string;
}

// ── Units of measure ──
export interface UnitDimension extends BaseEntity {
	Code: string;
	Name: string;
	BaseUnitID?: number;
}

export interface Unit extends BaseEntity {
	Code: string;
	Name: string;
	Symbol: string;
	DimensionID: number;
	Dimension?: UnitDimension;
	Factor: number; // relative to dimension base unit
	IsBase: boolean;
	IsCustom?: boolean;
}

export interface ProductUnit extends BaseEntity {
	ProductID: number;
	UnitID: number;
	Unit?: Unit;
	Factor: number; // 1 of this unit = Factor base-stock-units
	Price: number; // per this unit (0 → derive from base price)
	PurchasePrice: number;
	Barcode: string;
	IsActive: boolean;
	Derived?: boolean;
}

// ── General ledger / finance ──
export interface Account extends BaseEntity {
	Code: string;
	Name: string;
	Type: 'ASSET' | 'LIABILITY' | 'EQUITY' | 'REVENUE' | 'EXPENSE';
	Description: string;
	IsActive: boolean;
	System: boolean;
}

export interface TrialBalanceRow {
	AccountID: number;
	Code: string;
	Name: string;
	Type: string;
	TotalDebit: string;
	TotalCredit: string;
	Balance: string;
}

export interface IncomeStatement {
	Revenue: string;
	COGS: string;
	GrossProfit: string;
	Expenses: string;
	NetIncome: string;
}

export interface BalanceSheet {
	AsOf?: string;
	Assets: string;
	Liabilities: string;
	Equity: string;
	RetainedEarnings: string;
	TotalLiabilitiesAndEquity: string;
	Balanced: boolean;
}

export interface AccountsReceivable extends BaseEntity {
	CustomerID: number;
	Customer?: { Username: string; Email: string };
	OrderID: number;
	Order?: { OrderNumber: string; OrderDate: string };
	Amount: string;
	PaidAmount: string;
	CreditedAmount?: string;
	Status: 'UNPAID' | 'PARTIAL' | 'PAID' | 'WRITTEN_OFF';
	DueDate?: string;
}

export interface ARAgingBucket {
	Label: string;
	Amount: string;
	Count: number;
}

export interface Payment extends BaseEntity {
	CustomerID: number;
	Amount: string;
	UnappliedAmount?: string;
	Method: string;
	ReceivedAt: string;
	Notes: string;
}

export interface AccountsPayable extends BaseEntity {
	SupplierID: number;
	Supplier?: { Name: string };
	PurchaseOrderID: number;
	PurchaseOrder?: { ID: number; OrderDate: string };
	Amount: string;
	PaidAmount: string;
	CreditedAmount?: string;
	Status: 'UNPAID' | 'PARTIAL' | 'PAID' | 'WRITTEN_OFF';
	DueDate?: string;
}

export interface APAgingBucket {
	Label: string;
	Amount: string;
	Count: number;
}

export interface SupplierPayment extends BaseEntity {
	SupplierID: number;
	Amount: string;
	UnappliedAmount?: string;
	Method: string;
	PaidAt: string;
	Notes: string;
}

export interface TaxClass extends BaseEntity {
	Code: string;
	Name: string;
	Rate: number;
	IsInclusive: boolean;
	IsDefault: boolean;
	IsActive: boolean;
}

export interface Expense extends BaseEntity {
	Date: string;
	Category: string;
	AccountID: number;
	Account?: Account;
	PaymentMethod: string;
	Amount: string;
	VendorName: string;
	Reference: string;
	Notes: string;
	Status: 'POSTED' | 'VOIDED';
	RecordedBy: number;
	JournalEntryID?: number;
	ReversalJournalEntryID?: number;
}

export interface OrderPayment {
	ID?: number;
	OrderID?: number;
	Method: string;
	Amount: string | number;
	Reference?: string;
}

export interface JournalLineRow {
	ID: number;
	JournalEntryID: number;
	AccountID: number;
	Account?: Account;
	Debit: string;
	Credit: string;
	Description: string;
}

export interface JournalEntryRow extends BaseEntity {
	Date: string;
	Reference: string;
	Description: string;
	SourceType: string;
	SourceID: number;
	PostedBy: number;
	ReversedEntryID?: number | null;
	Lines: JournalLineRow[];
}

export interface AccountingPeriodRow extends BaseEntity {
	Name: string;
	StartDate: string;
	EndDate: string;
	Status: string;
	Notes?: string;
}
