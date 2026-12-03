<script lang="ts">
	import { onMount, untrack, type ComponentProps } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { financeApi, crmApi, purchaseOrdersApi } from '$lib/api/resources';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { cn, formatCurrency, formatDate, formatPercent } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { Skeleton } from '$lib/components/ui/skeleton';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import GlassTabs from '$lib/components/ui/glass-tabs.svelte';
	import * as Dialog from '$lib/components/ui/dialog';
	import { toast } from 'svelte-sonner';
	import { fly } from 'svelte/transition';
	import {
		Landmark,
		Scale,
		BookOpen,
		ReceiptText,
		Plus,
		Loader2,
		Search,
		AlertTriangle,
		CheckCircle2,
		HandCoins,
		Banknote,
		CreditCard,
		Wallet,
		Truck,
		RefreshCw,
		ArrowRight
	} from 'lucide-svelte';
	import { BarChart, Tooltip } from 'layerchart';
	import type {
		AccountsReceivable,
		ARAgingBucket,
		AccountsPayable,
		APAgingBucket,
		TrialBalanceRow,
		IncomeStatement,
		BalanceSheet,
		JournalEntryRow,
		Account,
		UserSummary
	} from '$lib/types';
	import ExpensesTab from './components/ExpensesTab.svelte';
	import AccountingSetupTab from './components/AccountingSetupTab.svelte';

	const inputClass =
		'glass-input h-10 w-full px-3 text-sm font-normal text-foreground placeholder:text-muted-foreground';
	const btnSecondary = 'shadow-none';

	type Tone = 'success' | 'info' | 'warning' | 'danger';
	const toneDot: Record<Tone, string> = {
		success: 'bg-success',
		info: 'bg-info',
		warning: 'bg-warning',
		danger: 'bg-danger'
	};
	const toneColor: Record<Tone, string> = {
		success: 'hsl(var(--success))',
		info: 'hsl(var(--info))',
		warning: 'hsl(var(--warning))',
		danger: 'hsl(var(--danger))'
	};
	const statusBadge: Record<string, string> = {
		UNPAID: 'badge-danger',
		PARTIAL: 'badge-warning',
		PAID: 'badge-success'
	};
	const methods = [
		{ value: 'cash', label: 'Cash', icon: Banknote },
		{ value: 'card', label: 'Card', icon: CreditCard },
		{ value: 'bkash', label: 'bKash', icon: Wallet },
		{ value: 'bank', label: 'Bank', icon: Landmark }
	];

	let activeTab = $state('statements');

	// Always-on executive financial position (all-time un-filtered GL snapshot + open PO pipeline)
	let summaryLoading = $state(true);
	let summaryIncome = $state<IncomeStatement | null>(null);
	let summaryTrial = $state<TrialBalanceRow[]>([]);
	let openPOsCount = $state(0);
	let openPOsTotal = $state(0);
	let refreshingAll = $state(false);

	let arLoading = $state(true);
	let buckets = $state<ARAgingBucket[]>([]);
	let receivables = $state<AccountsReceivable[]>([]);
	let statusFilter = $state('');

	let apLoading = $state(true);
	let apBuckets = $state<APAgingBucket[]>([]);
	let payables = $state<AccountsPayable[]>([]);
	let apStatusFilter = $state('');

	let stmtTab = $state('income');
	let from = $state('');
	let to = $state('');
	let stmtLoading = $state(false);
	let income = $state<IncomeStatement | null>(null);
	let sheet = $state<BalanceSheet | null>(null);
	type AccountingPeriodRow = {
		ID: number;
		Name: string;
		StartDate: string;
		EndDate: string;
		Status: string;
		Notes?: string;
	};
	type TooltipContext = ComponentProps<typeof Tooltip.Root>['context'];
	type AgingTipDatum = {
		color: string;
		label: string;
		amount: number;
		count: number;
		unit: string;
	};
	type StmtTipDatum = {
		color: string;
		key: string;
		value: number;
	};

	let trialRows = $state<TrialBalanceRow[] | null>(null);
	let periods = $state<AccountingPeriodRow[]>([]);
	let periodsLoading = $state(false);
	const periodForm = $state({ name: '', startDate: '', endDate: '', notes: '' });

	// Journal entries, bad-debt write-off, customer advance application
	let journalEntries = $state<JournalEntryRow[]>([]);
	let journalsLoading = $state(false);
	let reverseTarget = $state<JournalEntryRow | null>(null);
	let reverseReason = $state('');
	let reversing = $state(false);

	// Manual journal entry modal
	let glAccounts = $state<Account[]>([]);
	let crmCustomers = $state<UserSummary[]>([]);
	let journalModalOpen = $state(false);
	let postingJournal = $state(false);
	let jDate = $state(new Date().toISOString().slice(0, 10));
	let jReference = $state('');
	let jDescription = $state('');
	let jLines = $state<
		{ accountId: string; debit: string; credit: string; description: string }[]
	>([
		{ accountId: '', debit: '0.00', credit: '0.00', description: '' },
		{ accountId: '', debit: '0.00', credit: '0.00', description: '' }
	]);

	const journalTotalDebit = $derived(
		jLines.reduce((sum, l) => sum + (parseFloat(l.debit) || 0), 0)
	);
	const journalTotalCredit = $derived(
		jLines.reduce((sum, l) => sum + (parseFloat(l.credit) || 0), 0)
	);
	const journalBalanced = $derived(
		journalTotalDebit > 0 && Math.abs(journalTotalDebit - journalTotalCredit) < 0.005
	);

	let writeOffTarget = $state<AccountsReceivable | null>(null);
	let writeOffReason = $state('');
	let writingOff = $state(false);

	let advanceDialogTarget = $state<AccountsReceivable | null>(null);
	let advanceAvailable = $state(0);
	let advanceApplyAmount = $state('');
	let applyingAdvance = $state(false);

	let payOpen = $state(false);
	let paying = $state(false);
	let payTarget = $state<AccountsReceivable | null>(null);
	let payCustomerId = $state('');
	let payAmount = $state('');
	let payMethod = $state('cash');
	let payNotes = $state('');

	let spOpen = $state(false);
	let spPaying = $state(false);
	let spTarget = $state<AccountsPayable | null>(null);
	let spSupplierId = $state('');
	let spAmount = $state('');
	let spMethod = $state('cash');
	let spNotes = $state('');

	function num(v: string | number | null | undefined): number {
		const n = typeof v === 'number' ? v : parseFloat(v ?? '0');
		return Number.isFinite(n) ? n : 0;
	}

	function money(v: string | number | null | undefined): string {
		void $settings.currency_code;
		void $settings.locale;
		return formatCurrency(num(v));
	}

	function outstandingOf(ar: AccountsReceivable): number {
		return Math.max(0, num(ar.Amount) - num(ar.PaidAmount) - num(ar.CreditedAmount));
	}

	function outstandingOfAP(ap: AccountsPayable): number {
		return Math.max(0, num(ap.Amount) - num(ap.PaidAmount) - num(ap.CreditedAmount));
	}

	function isOverdue(ar: AccountsReceivable): boolean {
		return !!ar.DueDate && ar.Status !== 'PAID' && new Date(ar.DueDate).getTime() < Date.now();
	}

	function isOverdueAP(ap: AccountsPayable): boolean {
		return !!ap.DueDate && ap.Status !== 'PAID' && new Date(ap.DueDate).getTime() < Date.now();
	}

	function customerName(ar: AccountsReceivable): string {
		return ar.Customer?.Username || `Customer #${ar.CustomerID}`;
	}

	function supplierName(ap: AccountsPayable): string {
		return ap.Supplier?.Name || `Supplier #${ap.SupplierID}`;
	}

	function methodLabel(v: string): string {
		return methods.find((m) => m.value === v)?.label ?? v;
	}

	function bucketTone(label: string, i: number): Tone {
		const l = label.toLowerCase();
		if (l.includes('current')) return 'success';
		if (l.startsWith('90')) return 'danger';
		if (l.startsWith('61')) return 'warning';
		if (l.startsWith('31')) return 'warning';
		if (l.startsWith('1')) return 'info';
		return (['success', 'info', 'warning', 'warning', 'danger'] as Tone[])[Math.min(i, 4)];
	}

	function accountBadge(t: string): string {
		switch (t) {
			case 'ASSET':
				return 'badge-info';
			case 'LIABILITY':
				return 'badge-warning';
			case 'EQUITY':
			case 'REVENUE':
				return 'badge-success';
			case 'EXPENSE':
				return 'badge-danger';
			default:
				return 'badge-neutral';
		}
	}

	const filteredReceivables = $derived(
		statusFilter ? receivables.filter((r) => r.Status === statusFilter) : receivables
	);

	const totalOutstanding = $derived(
		receivables.reduce((s, r) => s + Math.max(0, outstandingOf(r)), 0)
	);

	const customerOptions = $derived.by(() => {
		const opts: { value: string; label: string }[] = [];
		const seen = new Set<string>();
		for (const r of receivables) {
			const value = String(r.CustomerID);
			if (!seen.has(value)) {
				seen.add(value);
				opts.push({ value, label: customerName(r) });
			}
		}
		for (const c of crmCustomers) {
			const value = String(c.ID);
			if (!seen.has(value)) {
				seen.add(value);
				const full = `${c.FirstName || ''} ${c.LastName || ''}`.trim();
				opts.push({ value, label: full || c.Username || `Customer #${c.ID}` });
			}
		}
		return opts;
	});

	const filteredPayables = $derived(
		apStatusFilter ? payables.filter((p) => p.Status === apStatusFilter) : payables
	);

	const totalAPOutstanding = $derived(
		payables.reduce((s, p) => s + Math.max(0, outstandingOfAP(p)), 0)
	);

	const openARCount = $derived(
		receivables.filter((r) => r.Status !== 'PAID' && r.Status !== 'WRITTEN_OFF').length
	);
	const openAPCount = $derived(payables.filter((p) => p.Status !== 'PAID').length);

	const cashAndBankCodes = new Set(['1000', '1010', '1020', '1030', '1040']);
	const cashAndBankTotal = $derived(
		summaryTrial
			.filter((r) => cashAndBankCodes.has(r.Code))
			.reduce((sum, r) => sum + num(r.Balance), 0)
	);
	const inventoryAssetTotal = $derived(
		num(summaryTrial.find((r) => r.Code === '1200')?.Balance)
	);
	const summaryGrossMargin = $derived(
		summaryIncome && num(summaryIncome.Revenue) !== 0
			? num(summaryIncome.GrossProfit) / num(summaryIncome.Revenue)
			: null
	);
	const summaryNetPositive = $derived(!summaryIncome || num(summaryIncome.NetIncome) >= 0);

	const supplierOptions = $derived.by(() => {
		const opts: { value: string; label: string }[] = [];
		for (const p of payables) {
			const value = String(p.SupplierID);
			if (!opts.some((o) => o.value === value)) opts.push({ value, label: supplierName(p) });
		}
		return opts;
	});

	const tbTotals = $derived.by(() =>
		(trialRows ?? []).reduce(
			(acc, r) => {
				acc.debit += num(r.TotalDebit);
				acc.credit += num(r.TotalCredit);
				return acc;
			},
			{ debit: 0, credit: 0 }
		)
	);
	const tbBalanced = $derived(Math.abs(tbTotals.debit - tbTotals.credit) < 0.005);

	const grossMargin = $derived(
		income && num(income.Revenue) !== 0 ? num(income.GrossProfit) / num(income.Revenue) : null
	);
	const netMargin = $derived(
		income && num(income.Revenue) !== 0 ? num(income.NetIncome) / num(income.Revenue) : null
	);
	const netPositive = $derived(!!income && num(income.NetIncome) >= 0);

	type AgingPoint = { label: string; amount: number; count: number; unit: string; color: string };
	function toAging(
		rows: { Label: string; Amount: string; Count: number }[],
		unit: string
	): AgingPoint[] {
		return rows.map((b, i) => ({
			label: b.Label,
			amount: num(b.Amount),
			count: b.Count,
			unit,
			color: toneColor[bucketTone(b.Label, i)]
		}));
	}

	const arAgingData = $derived(toAging(buckets, 'invoice'));
	const arAgingPeak = $derived(Math.max(...arAgingData.map((d) => d.amount), 1));
	const hasArAgingActivity = $derived(arAgingData.some((d) => d.amount > 0));
	const arAgingDomain = $derived(arAgingData.map((d) => d.label));
	const arAgingRange = $derived(arAgingData.map((d) => d.color));
	const apAgingData = $derived(toAging(apBuckets, 'bill'));
	const apAgingPeak = $derived(Math.max(...apAgingData.map((d) => d.amount), 1));
	const hasApAgingActivity = $derived(apAgingData.some((d) => d.amount > 0));
	const apAgingDomain = $derived(apAgingData.map((d) => d.label));
	const apAgingRange = $derived(apAgingData.map((d) => d.color));

	const sheetChartData = $derived.by(() => {
		if (!sheet) return [] as { key: string; value: number; color: string }[];
		return [
			{ key: 'Assets', value: num(sheet.Assets), color: 'hsl(var(--primary))' },
			{
				key: 'Liabilities & Equity',
				value: num(sheet.TotalLiabilitiesAndEquity),
				color: 'hsl(var(--info))'
			}
		];
	});
	const sheetPeak = $derived(Math.max(...sheetChartData.map((d) => d.value), 1));
	const sheetDomain = $derived(sheetChartData.map((d) => d.key));
	const sheetRange = $derived(sheetChartData.map((d) => d.color));

	const incomeChartData = $derived.by(() => {
		if (!income) return [] as { key: string; value: number; color: string }[];
		const ni = num(income.NetIncome);
		return [
			{ key: 'Revenue', value: num(income.Revenue), color: 'hsl(var(--primary))' },
			{ key: 'COGS', value: num(income.COGS), color: 'hsl(var(--warning))' },
			{ key: 'Gross Profit', value: num(income.GrossProfit), color: 'hsl(var(--success))' },
			{ key: 'Expenses', value: num(income.Expenses), color: 'hsl(var(--danger))' },
			{
				key: 'Net Income',
				value: ni,
				color: ni >= 0 ? 'hsl(var(--success))' : 'hsl(var(--danger))'
			}
		];
	});
	const incomePeak = $derived(Math.max(...incomeChartData.map((d) => d.value), 1));
	const incomeDomain = $derived(incomeChartData.map((d) => d.key));
	const incomeRange = $derived(incomeChartData.map((d) => d.color));

	const periodLabel = $derived(
		from || to
			? `${from ? formatDate(from) : 'Beginning'} — ${to ? formatDate(to) : 'Today'}`
			: 'All periods'
	);

	$effect(() => {
		if (!auth.hasPermission('reports.financial')) {
			toast.error('Access Denied', {
				description: 'You do not have permission to view finance.'
			});
			goto(resolve('/'));
		}
	});

	$effect(() => {
		const tab = stmtTab;
		if (auth.hasPermission('reports.financial')) loadStatement(tab);
	});

	onMount(() => {
		void loadFinancialPosition();
		loadReceivables();
		loadPayables();
		loadPeriods();
		void loadJournalEntries();
	});

	async function loadFinancialPosition() {
		summaryLoading = true;
		try {
			const [inc, tb, poRes] = await Promise.all([
				financeApi.incomeStatement(),
				financeApi.trialBalance(),
				purchaseOrdersApi.list({ limit: 50 }).catch(() => null)
			]);
			summaryIncome = inc;
			summaryTrial = tb.rows ?? [];
			const poList = poRes
				? ((poRes as any).purchaseOrders || (poRes as any).data || (poRes as any).items || [])
				: [];
			const openStatuses = new Set(['DRAFT', 'APPROVED', 'SENT', 'PARTIALLY_RECEIVED']);
			const openPOs = Array.isArray(poList)
				? poList.filter((po: any) => openStatuses.has(String(po.Status || '').toUpperCase()))
				: [];
			openPOsCount = openPOs.length;
			openPOsTotal = openPOs.reduce((sum: number, po: any) => {
				const items = Array.isArray(po.PurchaseOrderItems) ? po.PurchaseOrderItems : [];
				return (
					sum +
					items.reduce(
						(s: number, it: any) =>
							s +
							num(it.UnitPrice) *
								Math.max(0, num(it.OrderedQuantity) - num(it.ReceivedQuantity)),
						0
					)
				);
			}, 0);
		} catch (e) {
			console.error(e);
		} finally {
			summaryLoading = false;
		}
	}

	async function refreshAllFinance() {
		refreshingAll = true;
		try {
			await Promise.all([
				loadFinancialPosition(),
				loadReceivables(),
				loadPayables(),
				loadJournalEntries(),
				loadStatement(),
				loadPeriods()
			]);
		} finally {
			refreshingAll = false;
		}
	}

	async function loadJournalEntries() {
		journalsLoading = true;
		try {
			const res = await financeApi.journalEntries({ limit: 80 });
			journalEntries = res.entries || [];
		} catch (e) {
			toast.error('Failed to load journal entries', { description: errMessage(e) });
		} finally {
			journalsLoading = false;
		}
	}

	async function handleReverseJournal() {
		if (!reverseTarget) return;
		reversing = true;
		try {
			await financeApi.reverseJournalEntry(reverseTarget.ID, reverseReason.trim());
			toast.success(`Reversed journal ${reverseTarget.Reference}`);
			reverseTarget = null;
			reverseReason = '';
			await refreshAllFinance();
		} catch (e) {
			toast.error('Failed to reverse journal entry', { description: errMessage(e) });
		} finally {
			reversing = false;
		}
	}

	async function closeYear(period: AccountingPeriodRow) {
		try {
			await financeApi.closeFiscalYear(period.ID);
			toast.success(`Fiscal year "${period.Name}" closed into Retained Earnings (3300)`);
			await refreshAllFinance();
		} catch (e) {
			toast.error('Failed to close fiscal year', { description: errMessage(e) });
		}
	}

	async function handleWriteOff() {
		if (!writeOffTarget) return;
		writingOff = true;
		try {
			await financeApi.writeOffReceivable(writeOffTarget.ID, writeOffReason.trim() || 'Uncollectible debt');
			toast.success('Receivable written off to Bad Debt Expense (5300)');
			writeOffTarget = null;
			writeOffReason = '';
			await refreshAllFinance();
		} catch (e) {
			toast.error('Failed to write off receivable', { description: errMessage(e) });
		} finally {
			writingOff = false;
		}
	}

	async function openApplyAdvance(ar: AccountsReceivable) {
		advanceDialogTarget = ar;
		advanceAvailable = 0;
		advanceApplyAmount = '';
		try {
			const res = await financeApi.customerAdvanceBalance(ar.CustomerID);
			const avail = Math.max(0, num(res.available));
			advanceAvailable = avail;
			advanceApplyAmount = Math.min(avail, outstandingOf(ar)).toFixed(2);
		} catch (e) {
			toast.error('Failed to fetch customer advance balance', { description: errMessage(e) });
		}
	}

	async function handleApplyAdvance() {
		if (!advanceDialogTarget) return;
		const amt = parseFloat(advanceApplyAmount);
		if (!Number.isFinite(amt) || amt <= 0) {
			toast.warning('Enter a positive advance amount');
			return;
		}
		applyingAdvance = true;
		try {
			await financeApi.applyAdvanceToAR({
				customerId: advanceDialogTarget.CustomerID,
				amount: amt,
				accountsReceivableId: advanceDialogTarget.ID,
				notes: 'Applied from Finance Receivables'
			});
			toast.success('Customer advance credit applied to invoice');
			advanceDialogTarget = null;
			await refreshAllFinance();
		} catch (e) {
			toast.error('Failed to apply advance credit', { description: errMessage(e) });
		} finally {
			applyingAdvance = false;
		}
	}

	async function loadPeriods() {
		periodsLoading = true;
		try {
			const data = await financeApi.periods();
			periods = data.periods || [];
		} catch (e) {
			toast.error('Failed to load accounting periods', { description: errMessage(e) });
		} finally {
			periodsLoading = false;
		}
	}

	async function createPeriod() {
		if (!periodForm.startDate || !periodForm.endDate) return;
		try {
			await financeApi.createPeriod({
				name: periodForm.name,
				startDate: new Date(periodForm.startDate).toISOString(),
				endDate: new Date(periodForm.endDate).toISOString(),
				notes: periodForm.notes
			});
			periodForm.name = '';
			periodForm.notes = '';
			toast.success('Accounting period created');
			await loadPeriods();
		} catch (e) {
			toast.error('Failed to create period', { description: errMessage(e) });
		}
	}

	async function togglePeriod(period: AccountingPeriodRow) {
		try {
			if (period.Status === 'OPEN') await financeApi.closePeriod(period.ID);
			else await financeApi.reopenPeriod(period.ID);
			toast.success(period.Status === 'OPEN' ? 'Period closed' : 'Period reopened');
			await loadPeriods();
		} catch (e) {
			toast.error('Failed to change period', { description: errMessage(e) });
		}
	}

	async function openJournalModal() {
		if (glAccounts.length === 0) {
			try {
				const res = await financeApi.accounts({ active: true });
				glAccounts = res.accounts || [];
			} catch (e) {
				toast.error('Failed to load chart of accounts', { description: errMessage(e) });
				return;
			}
		}
		jDate = new Date().toISOString().slice(0, 10);
		jReference = `JRN-${Date.now().toString().slice(-6)}`;
		jDescription = '';
		const first = glAccounts[0] ? String(glAccounts[0].ID) : '';
		const second = glAccounts[1] ? String(glAccounts[1].ID) : first;
		jLines = [
			{ accountId: first, debit: '', credit: '0', description: '' },
			{ accountId: second, debit: '0', credit: '', description: '' }
		];
		journalModalOpen = true;
	}

	function addJournalLine() {
		const fallback = glAccounts[0] ? String(glAccounts[0].ID) : '';
		jLines = [...jLines, { accountId: fallback, debit: '0', credit: '0', description: '' }];
	}

	function removeJournalLine(index: number) {
		if (jLines.length <= 2) return;
		jLines = jLines.filter((_, i) => i !== index);
	}

	async function submitManualJournal() {
		if (!jDescription.trim()) {
			toast.error('Description is required');
			return;
		}
		if (!journalBalanced) {
			toast.error('Debits must equal Credits and exceed 0');
			return;
		}
		const validLines = jLines
			.filter((l) => l.accountId && ((parseFloat(l.debit) || 0) > 0 || (parseFloat(l.credit) || 0) > 0))
			.map((l) => ({
				accountId: Number(l.accountId),
				debit: (parseFloat(l.debit) || 0).toFixed(2),
				credit: (parseFloat(l.credit) || 0).toFixed(2),
				description: l.description.trim() || undefined
			}));
		if (validLines.length < 2) {
			toast.error('At least 2 valid journal lines are required');
			return;
		}
		postingJournal = true;
		try {
			await financeApi.createJournalEntry({
				date: jDate ? new Date(`${jDate}T00:00:00Z`).toISOString() : undefined,
				reference: jReference.trim() || undefined,
				description: jDescription.trim(),
				lines: validLines
			});
			toast.success('Journal entry posted');
			journalModalOpen = false;
			await refreshAllFinance();
		} catch (e) {
			toast.error('Failed to post journal entry', { description: errMessage(e) });
		} finally {
			postingJournal = false;
		}
	}

	async function loadReceivables() {
		arLoading = true;
		try {
			const [aging, recv, custRes] = await Promise.all([
				financeApi.arAging(),
				financeApi.receivables({ includePaid: true }),
				crmApi.listCustomers({ limit: 200 }).catch(() => ({ users: [] }))
			]);
			buckets = aging.buckets || [];
			receivables = recv.receivables || [];
			crmCustomers = Array.isArray((custRes as any)?.users)
				? (custRes as any).users
				: Array.isArray((custRes as any)?.data)
					? (custRes as any).data
					: [];
		} catch (e) {
			console.error(e);
			toast.error('Failed to load receivables', { description: errMessage(e) });
		} finally {
			arLoading = false;
		}
	}

	async function loadPayables() {
		apLoading = true;
		try {
			const [aging, pay] = await Promise.all([
				financeApi.apAging(),
				financeApi.payables({ includePaid: true })
			]);
			apBuckets = aging.buckets || [];
			payables = pay.payables || [];
		} catch (e) {
			console.error(e);
			toast.error('Failed to load payables', { description: errMessage(e) });
		} finally {
			apLoading = false;
		}
	}

	async function loadStatement(tabOverride?: string) {
		const tab = tabOverride ?? untrack(() => stmtTab);
		const { f, t } = untrack(() => ({ f: from, t: to }));
		stmtLoading = true;
		try {
			const params: { from?: string; to?: string } = {};
			if (f) params.from = f;
			if (t) params.to = t;
			if (tab === 'income') income = await financeApi.incomeStatement(params);
			else if (tab === 'balance') sheet = await financeApi.balanceSheet(t ? { asOf: t } : undefined);
			else trialRows = (await financeApi.trialBalance(params)).rows ?? [];
		} catch (e) {
			console.error(e);
			toast.error('Failed to load statement', { description: errMessage(e) });
		} finally {
			stmtLoading = false;
		}
	}

	function openPayment(ar?: AccountsReceivable) {
		payTarget = ar ?? null;
		payCustomerId = ar ? String(ar.CustomerID) : (customerOptions[0]?.value ?? '');
		payAmount = ar && outstandingOf(ar) > 0 ? outstandingOf(ar).toFixed(2) : '';
		payMethod = 'cash';
		payNotes = '';
		payOpen = true;
	}

	async function submitPayment() {
		const customerId = Number(payCustomerId);
		const amount = parseFloat(payAmount);
		if (!customerId) {
			toast.error('Select a customer');
			return;
		}
		if (!Number.isFinite(amount) || amount <= 0) {
			toast.error('Enter a valid payment amount');
			return;
		}
		paying = true;
		try {
			await financeApi.recordPayment({
				customerId,
				amount,
				method: payMethod,
				notes: payNotes.trim() || undefined,
				allocations: payTarget
					? [{ AccountsReceivableID: payTarget.ID, Amount: amount }]
					: undefined
			});
			toast.success('Payment recorded', {
				description: `${money(amount)} received via ${methodLabel(payMethod)}`
			});
			payOpen = false;
			await refreshAllFinance();
		} catch (e) {
			toast.error('Failed to record payment', { description: errMessage(e) });
		} finally {
			paying = false;
		}
	}

	function openSupplierPayment(ap?: AccountsPayable) {
		spTarget = ap ?? null;
		spSupplierId = ap ? String(ap.SupplierID) : (supplierOptions[0]?.value ?? '');
		spAmount = ap && outstandingOfAP(ap) > 0 ? outstandingOfAP(ap).toFixed(2) : '';
		spMethod = 'cash';
		spNotes = '';
		spOpen = true;
	}

	async function submitSupplierPayment() {
		const supplierId = Number(spSupplierId);
		const amount = parseFloat(spAmount);
		if (!supplierId) {
			toast.error('Select a supplier');
			return;
		}
		if (!Number.isFinite(amount) || amount <= 0) {
			toast.error('Enter a valid payment amount');
			return;
		}
		spPaying = true;
		try {
			await financeApi.recordSupplierPayment({
				supplierId,
				amount,
				method: spMethod,
				notes: spNotes.trim() || undefined,
				allocations: spTarget ? [{ AccountsPayableID: spTarget.ID, Amount: amount }] : undefined
			});
			toast.success('Supplier payment recorded', {
				description: `${money(amount)} paid via ${methodLabel(spMethod)}`
			});
			spOpen = false;
			await refreshAllFinance();
		} catch (e) {
			toast.error('Failed to record supplier payment', { description: errMessage(e) });
		} finally {
			spPaying = false;
		}
	}

	function errMessage(e: unknown): string {
		const err = e as { response?: { data?: { error?: string } }; message?: string };
		return err?.response?.data?.error || err?.message || 'Unknown error';
	}
</script>

{#snippet agingTip({ context }: { context: TooltipContext })}
	<Tooltip.Root
		{context}
		x="data"
		y="pointer"
		anchor="top"
		yOffset={-12}
		variant="none"
		class="ledger-tip"
	>
		{#snippet children({ data })}
			{@const tip = data as AgingTipDatum}
			<p class="ledger-tip-label">
				<span class="mr-1.5 inline-block h-2 w-2 rounded-full" style="background:{tip.color}"
				></span>
				{tip.label}
			</p>
			<p class="ledger-tip-value num-mono">
				{money(tip.amount)}
				<span>{tip.count} {tip.unit}{tip.count === 1 ? '' : 's'}</span>
			</p>
		{/snippet}
	</Tooltip.Root>
{/snippet}

{#snippet stmtTip({ context }: { context: TooltipContext })}
	<Tooltip.Root
		{context}
		x="data"
		y="pointer"
		anchor="top"
		yOffset={-12}
		variant="none"
		class="ledger-tip"
	>
		{#snippet children({ data })}
			{@const tip = data as StmtTipDatum}
			<p class="ledger-tip-label">
				<span class="mr-1.5 inline-block h-2 w-2 rounded-full" style="background:{tip.color}"
				></span>
				{tip.key}
			</p>
			<p class="ledger-tip-value num-mono">{money(tip.value)}</p>
		{/snippet}
	</Tooltip.Root>
{/snippet}

<div class="w-full py-2">
	<div class="mx-auto max-w-7xl space-y-6">
		<header class="page-header" data-animate="fade-up">
			<div class="min-w-0">
				<p class="flex items-center gap-2 overline">
					<span class="inline-flex rounded-md bg-primary/10 p-1 text-primary">
						<Landmark class="h-3.5 w-3.5" />
					</span>
					Control · Double-Entry Ledger
				</p>
				<h1 class="page-title mt-2">Finance</h1>
				<p class="page-sub">Live financial position, P&L statements, receivables & payables</p>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				<Button
					variant="outline"
					size="sm"
					onclick={() => void refreshAllFinance()}
					disabled={refreshingAll}
					class="{btnSecondary} h-10 gap-1.5 px-3.5 text-sm"
				>
					<RefreshCw class={cn('h-3.5 w-3.5', refreshingAll && 'animate-spin')} />
					Refresh
				</Button>
				{#if activeTab === 'payables'}
					<Button
						onclick={() => openSupplierPayment()}
						class="btn-soothe h-10 gap-2 px-5 text-sm font-semibold"
					>
						<Plus class="h-4 w-4" />
						Record Supplier Payment
					</Button>
				{:else if activeTab === 'journals' && auth.hasPermission('finance.manage')}
					<Button
						onclick={() => void openJournalModal()}
						class="btn-soothe h-10 gap-2 px-5 text-sm font-semibold"
					>
						<Plus class="h-4 w-4" />
						New Journal Entry
					</Button>
				{:else}
					<Button
						onclick={() => openPayment()}
						class="btn-soothe h-10 gap-2 px-5 text-sm font-semibold"
					>
						<Plus class="h-4 w-4" />
						Record Payment
					</Button>
				{/if}
			</div>
		</header>

		<!-- Executive Financial Position Strip (replaces AI-generated card grids) -->
		<section class="panel overflow-hidden" aria-label="Financial Position Summary" data-animate="fade-up">
			{#if summaryLoading && !summaryIncome}
				<div class="grid grid-cols-1 divide-y divide-border/60 sm:grid-cols-2 lg:grid-cols-5 lg:divide-x lg:divide-y-0">
					{#each [0, 1, 2, 3, 4] as idx (idx)}
						<div class="space-y-2.5 px-5 py-4">
							<Skeleton class="h-3 w-20" />
							<Skeleton class="h-7 w-28" />
							<Skeleton class="h-3 w-32" />
						</div>
					{/each}
				</div>
			{:else}
				<div class="grid grid-cols-1 divide-y divide-border/60 sm:grid-cols-2 lg:grid-cols-5 lg:divide-x lg:divide-y-0">
					<button
						type="button"
						onclick={() => {
							activeTab = 'statements';
							stmtTab = 'balance';
						}}
						class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
					>
						<p class="overline">Cash & Bank</p>
						<p class="kpi-num mt-2 text-2xl text-foreground">
							{money(cashAndBankTotal)}
						</p>
						<p class="mt-1.5 text-xs text-muted-foreground">
							Inventory {money(inventoryAssetTotal)}
						</p>
					</button>

					<button
						type="button"
						onclick={() => {
							activeTab = 'statements';
							stmtTab = 'income';
						}}
						class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
					>
						<p class="overline">Net Revenue</p>
						<p class="kpi-num mt-2 text-2xl text-foreground">
							{money(summaryIncome?.Revenue ?? 0)}
						</p>
						<p class="mt-1.5 text-xs text-muted-foreground">
							{#if summaryGrossMargin !== null}
								{formatPercent(summaryGrossMargin)} gross margin
							{:else}
								Posted POS & invoice sales
							{/if}
						</p>
					</button>

					<button
						type="button"
						onclick={() => {
							activeTab = 'statements';
							stmtTab = 'income';
						}}
						class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
					>
						<p class="overline">Net Income</p>
						<p class="kpi-num mt-2 text-2xl {summaryNetPositive ? 'text-foreground' : 'text-danger'}">
							{money(summaryIncome?.NetIncome ?? 0)}
						</p>
						<p class="mt-1.5 text-xs text-muted-foreground">
							Gross {money(summaryIncome?.GrossProfit ?? 0)} · OpEx {money(summaryIncome?.Expenses ?? 0)}
						</p>
					</button>

					<button
						type="button"
						onclick={() => (activeTab = 'receivables')}
						class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
					>
						<p class="overline">Receivables (AR)</p>
						<p class="kpi-num mt-2 text-2xl {totalOutstanding > 0 ? 'text-foreground' : 'text-muted-foreground'}">
							{money(totalOutstanding)}
						</p>
						<p class="mt-1.5 text-xs text-muted-foreground">
							{openARCount} open credit {openARCount === 1 ? 'invoice' : 'invoices'}
						</p>
					</button>

					<button
						type="button"
						onclick={() => (activeTab = 'payables')}
						class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
					>
						<p class="overline">Payables (AP)</p>
						<p class="kpi-num mt-2 text-2xl {totalAPOutstanding > 0 ? 'text-foreground' : 'text-muted-foreground'}">
							{money(totalAPOutstanding)}
						</p>
						<p class="mt-1.5 text-xs text-muted-foreground">
							{#if openAPCount > 0}
								{openAPCount} open {openAPCount === 1 ? 'bill' : 'bills'}
							{:else if openPOsCount > 0}
								{openPOsCount} PO{openPOsCount === 1 ? '' : 's'} pending receipt
							{:else}
								No unpaid supplier bills
							{/if}
						</p>
					</button>
				</div>
			{/if}
		</section>

		<GlassTabs
			bind:value={activeTab}
			tabs={[
				{ value: 'statements', label: 'Financial Statements' },
				{ value: 'journals', label: 'Journal Entries' },
				{ value: 'receivables', label: 'Receivables' },
				{ value: 'payables', label: 'Payables' },
				{ value: 'expenses', label: 'Expenses' },
				{ value: 'periods', label: 'Periods' },
				{ value: 'setup', label: 'Accounting Setup' }
			]}
			class="overflow-x-auto"
		/>

		{#if activeTab === 'receivables'}
			<div class="space-y-6">
				{#if arLoading}
					<section class="panel overflow-hidden">
						<div class="grid grid-cols-2 divide-x divide-y divide-border/50 sm:grid-cols-5 sm:divide-y-0">
							{#each [0, 80, 160, 240, 320] as delay (delay)}
								<div class="space-y-2.5 p-4">
									<Skeleton class="h-3 w-16" />
									<Skeleton class="h-6 w-24" style="animation-delay: {delay}ms;" />
									<Skeleton class="h-3 w-12" />
								</div>
							{/each}
						</div>
					</section>
				{:else if buckets.length > 0}
					<section class="panel overflow-hidden" data-animate="fade-up">
						<div class="panel-header flex items-center justify-between gap-3 py-3">
							<p class="overline">Receivables Aging Breakdown</p>
							<p class="num-mono text-xs font-medium text-muted-foreground">
								Total Outstanding <span class="ml-1 font-semibold text-foreground">{money(totalOutstanding)}</span>
							</p>
						</div>
						{#if hasArAgingActivity && totalOutstanding > 0}
							<div class="flex h-1 w-full overflow-hidden bg-muted/40">
								{#each buckets as b, i (b.Label)}
									{@const pct = Math.max(0, (num(b.Amount) / totalOutstanding) * 100)}
									{#if pct > 0}
										<div
											class={toneDot[bucketTone(b.Label, i)]}
											style="width: {pct.toFixed(2)}%;"
											title="{b.Label}: {money(b.Amount)}"
										></div>
									{/if}
								{/each}
							</div>
						{/if}
						<div class="grid grid-cols-2 divide-y divide-border/50 sm:grid-cols-5 sm:divide-x sm:divide-y-0">
							{#each buckets as b, i (b.Label)}
								{@const amt = num(b.Amount)}
								{@const tone = bucketTone(b.Label, i)}
								<div class="px-4 py-3.5">
									<div class="flex items-center gap-1.5">
										<span class="h-1.5 w-1.5 rounded-full {amt > 0 ? toneDot[tone] : 'bg-border'}"></span>
										<p class="overline">{b.Label}</p>
									</div>
									<p class="kpi-num mt-2 text-lg {amt > 0 ? 'text-foreground' : 'text-muted-foreground/60'}">
										{money(amt)}
									</p>
									<p class="num-mono mt-1 text-xs text-muted-foreground">
										{b.Count} invoice{b.Count === 1 ? '' : 's'}
									</p>
								</div>
							{/each}
						</div>
					</section>

					{#if hasArAgingActivity}
						<div class="panel overflow-hidden" data-animate="fade-up">
							<div class="panel-header">
								<div>
									<p class="overline">Aging Overview</p>
									<p class="mt-0.5 text-sm text-muted-foreground">
										Outstanding receivables by age bucket
									</p>
								</div>
							</div>
							<div class="px-4 pt-5 pb-4">
								<BarChart
									data={arAgingData}
									x="label"
									y="amount"
									c="label"
									cDomain={arAgingDomain}
									cRange={arAgingRange}
									yDomain={[0, arAgingPeak * 1.12]}
									padding={{ top: 16, right: 8, bottom: 4, left: 8 }}
									axis="x"
									grid={{ y: { stroke: 'hsl(var(--border))', dashArray: '2 4' } }}
									tooltip={agingTip}
									props={{
										xAxis: {
											tickMarks: false,
											tickLabelProps: { fill: 'hsl(var(--muted-foreground))', fontSize: 11 }
										}
									}}
									class="h-52 w-full"
								/>
							</div>
						</div>
					{/if}
				{/if}

				<div class="panel overflow-hidden" data-animate="fade-up" style="animation-delay: 80ms;">
					<div
						class="panel-header flex-col items-stretch gap-3 sm:flex-row sm:items-center sm:justify-between"
					>
						<div>
							<p class="overline">Accounts Receivable</p>
							<p class="mt-0.5 text-sm font-medium text-foreground">
								{filteredReceivables.length} receivable{filteredReceivables.length === 1 ? '' : 's'}
								·
								<span class="num-mono font-semibold">{money(totalOutstanding)}</span> outstanding
							</p>
						</div>
						<div class="flex items-center gap-2">
							<div class="w-40">
								<div class="select-wrapper">
									<select bind:value={statusFilter} class="h-10">
										<option value="">All Statuses</option>
										<option value="UNPAID">Unpaid</option>
										<option value="PARTIAL">Partial</option>
										<option value="PAID">Paid</option>
										<option value="WRITTEN_OFF">Written Off</option>
									</select>
								</div>
							</div>
							<Button
								variant="outline"
								size="sm"
								class="{btnSecondary} gap-1"
								onclick={() => openPayment()}
							>
								<Plus class="h-3 w-3" />
								Payment
							</Button>
						</div>
					</div>

					{#if arLoading}
						<div class="divide-y divide-border/70">
							{#each [0, 60, 120, 180, 240, 300] as delay (delay)}
								<div class="flex items-center gap-4 px-4 py-3.5">
									<Skeleton class="h-4 w-1/5" style="animation-delay: {delay}ms;" />
									<Skeleton class="h-4 w-1/6" />
									<Skeleton class="ml-auto h-4 w-16" />
									<Skeleton class="h-4 w-16" />
									<Skeleton class="h-4 w-16" />
									<Skeleton class="h-5 w-16 rounded-md" />
								</div>
							{/each}
						</div>
					{:else if receivables.length === 0}
						<EmptyState
							icon={ReceiptText}
							title="No receivables yet"
							description="Credit sales will appear here for collection."
							actionLabel="Record Payment"
							onAction={() => openPayment()}
						/>
					{:else if filteredReceivables.length === 0}
						<EmptyState
							icon={Search}
							title="No matching receivables"
							description="Nothing with this status — try another filter."
							actionLabel="Clear Filter"
							onAction={() => (statusFilter = '')}
						/>
					{:else}
						<div class="overflow-x-auto">
							<table class="ledger-table min-w-[56rem]">
								<thead>
									<tr>
										<th>Customer</th>
										<th>Order #</th>
										<th class="text-right">Amount</th>
										<th class="text-right">Paid</th>
										<th class="text-right">Outstanding</th>
										<th>Status</th>
										<th>Due Date</th>
										<th class="text-right">Actions</th>
									</tr>
								</thead>
								<tbody>
									{#each filteredReceivables as ar (ar.ID)}
										{@const out = outstandingOf(ar)}
										{@const overdue = isOverdue(ar)}
										<tr>
											<td>
												<div class="flex flex-col">
													<span class="font-semibold text-foreground">{customerName(ar)}</span>
													{#if ar.Customer?.Email}
														<span class="text-xs text-muted-foreground">{ar.Customer.Email}</span>
													{/if}
												</div>
											</td>
											<td class="num-mono text-muted-foreground">
												{ar.Order?.OrderNumber || `#${ar.OrderID}`}
											</td>
											<td class="col-num text-foreground">{money(ar.Amount)}</td>
											<td class="col-num text-muted-foreground">{money(ar.PaidAmount)}</td>
											<td
												class="col-num font-semibold {out > 0 ? 'text-foreground' : 'text-success'}"
											>
												{money(out)}
											</td>
											<td>
												<span
													class={cn(
														statusBadge[ar.Status] ?? 'badge-neutral',
														'tracking-wide uppercase'
													)}
												>
													{ar.Status}
												</span>
											</td>
											<td class="whitespace-nowrap">
												{#if ar.DueDate}
													<div class="flex flex-col">
														<span
															class={cn(
																'text-sm',
																overdue ? 'font-semibold text-danger' : 'text-muted-foreground'
															)}
														>
															{formatDate(ar.DueDate)}
														</span>
														{#if overdue}
															<span class="flex items-center gap-1 text-xs text-danger">
																<AlertTriangle class="h-3 w-3" />
																Overdue
															</span>
														{/if}
													</div>
												{:else}
													<span class="text-muted-foreground">—</span>
												{/if}
											</td>
											<td>
												<div class="flex flex-wrap justify-end gap-1.5">
													{#if ar.Status !== 'PAID' && ar.Status !== 'WRITTEN_OFF'}
														<Button
															variant="outline"
															size="sm"
															class="{btnSecondary} h-7 gap-1 px-2 text-xs"
															onclick={() => openPayment(ar)}
														>
															<HandCoins class="h-3.5 w-3.5" />
															Payment
														</Button>
														<Button
															variant="outline"
															size="sm"
															class="{btnSecondary} h-7 px-2 text-xs"
															onclick={() => void openApplyAdvance(ar)}
														>
															Advance
														</Button>
														{#if auth.hasPermission('finance.manage')}
															<Button
																variant="outline"
																size="sm"
																class="{btnSecondary} h-7 px-2 text-xs text-danger"
																onclick={() => {
																	writeOffTarget = ar;
																	writeOffReason = '';
																}}
															>
																Write Off
															</Button>
														{/if}
													{:else if ar.Status === 'WRITTEN_OFF'}
														<span class="badge-danger text-[0.65rem]">Written Off</span>
													{:else}
														<span class="text-xs text-muted-foreground">Settled</span>
													{/if}
												</div>
											</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{/if}
				</div>
			</div>
		{:else if activeTab === 'payables'}
			<div class="space-y-6">
				{#if openPOsCount > 0}
					<div
						class="glass-soft flex flex-col gap-3 rounded-xl border border-border/70 px-4 py-3 sm:flex-row sm:items-center sm:justify-between"
						data-animate="fade-up"
					>
						<div class="flex items-start gap-2.5 text-sm">
							<Truck class="mt-0.5 h-4 w-4 shrink-0 text-primary" />
							<p class="text-muted-foreground">
								<span class="font-semibold text-foreground">{openPOsCount} purchase {openPOsCount === 1 ? 'order' : 'orders'} ({money(openPOsTotal)})</span>
								awaiting approval or goods receipt — supplier bills post to Inventory & Accounts Payable as soon as goods are received.
							</p>
						</div>
						<Button
							variant="outline"
							size="sm"
							class="{btnSecondary} shrink-0 gap-1.5 text-xs"
							onclick={() => goto('/purchase-orders')}
						>
							View Purchase Orders
							<ArrowRight class="h-3.5 w-3.5" />
						</Button>
					</div>
				{/if}

				{#if apLoading}
					<section class="panel overflow-hidden">
						<div class="grid grid-cols-2 divide-x divide-y divide-border/50 sm:grid-cols-5 sm:divide-y-0">
							{#each [0, 80, 160, 240, 320] as delay (delay)}
								<div class="space-y-2.5 p-4">
									<Skeleton class="h-3 w-16" />
									<Skeleton class="h-6 w-24" style="animation-delay: {delay}ms;" />
									<Skeleton class="h-3 w-12" />
								</div>
							{/each}
						</div>
					</section>
				{:else if apBuckets.length > 0}
					<section class="panel overflow-hidden" data-animate="fade-up">
						<div class="panel-header flex items-center justify-between gap-3 py-3">
							<p class="overline">Payables Aging Breakdown</p>
							<p class="num-mono text-xs font-medium text-muted-foreground">
								Total Outstanding <span class="ml-1 font-semibold text-foreground">{money(totalAPOutstanding)}</span>
							</p>
						</div>
						{#if hasApAgingActivity && totalAPOutstanding > 0}
							<div class="flex h-1 w-full overflow-hidden bg-muted/40">
								{#each apBuckets as b, i (b.Label)}
									{@const pct = Math.max(0, (num(b.Amount) / totalAPOutstanding) * 100)}
									{#if pct > 0}
										<div
											class={toneDot[bucketTone(b.Label, i)]}
											style="width: {pct.toFixed(2)}%;"
											title="{b.Label}: {money(b.Amount)}"
										></div>
									{/if}
								{/each}
							</div>
						{/if}
						<div class="grid grid-cols-2 divide-y divide-border/50 sm:grid-cols-5 sm:divide-x sm:divide-y-0">
							{#each apBuckets as b, i (b.Label)}
								{@const amt = num(b.Amount)}
								{@const tone = bucketTone(b.Label, i)}
								<div class="px-4 py-3.5">
									<div class="flex items-center gap-1.5">
										<span class="h-1.5 w-1.5 rounded-full {amt > 0 ? toneDot[tone] : 'bg-border'}"></span>
										<p class="overline">{b.Label}</p>
									</div>
									<p class="kpi-num mt-2 text-lg {amt > 0 ? 'text-foreground' : 'text-muted-foreground/60'}">
										{money(amt)}
									</p>
									<p class="num-mono mt-1 text-xs text-muted-foreground">
										{b.Count} bill{b.Count === 1 ? '' : 's'}
									</p>
								</div>
							{/each}
						</div>
					</section>

					{#if hasApAgingActivity}
						<div class="panel overflow-hidden" data-animate="fade-up">
							<div class="panel-header">
								<div>
									<p class="overline">Aging Overview</p>
									<p class="mt-0.5 text-sm text-muted-foreground">
										Outstanding payables by age bucket
									</p>
								</div>
							</div>
							<div class="px-4 pt-5 pb-4">
								<BarChart
									data={apAgingData}
									x="label"
									y="amount"
									c="label"
									cDomain={apAgingDomain}
									cRange={apAgingRange}
									yDomain={[0, apAgingPeak * 1.12]}
									padding={{ top: 16, right: 8, bottom: 4, left: 8 }}
									axis="x"
									grid={{ y: { stroke: 'hsl(var(--border))', dashArray: '2 4' } }}
									tooltip={agingTip}
									props={{
										xAxis: {
											tickMarks: false,
											tickLabelProps: { fill: 'hsl(var(--muted-foreground))', fontSize: 11 }
										}
									}}
									class="h-52 w-full"
								/>
							</div>
						</div>
					{/if}
				{/if}

				<div class="panel overflow-hidden" data-animate="fade-up" style="animation-delay: 80ms;">
					<div
						class="panel-header flex-col items-stretch gap-3 sm:flex-row sm:items-center sm:justify-between"
					>
						<div>
							<p class="overline">Accounts Payable</p>
							<p class="mt-0.5 text-sm font-medium text-foreground">
								{filteredPayables.length} payable{filteredPayables.length === 1 ? '' : 's'}
								·
								<span class="num-mono font-semibold">{money(totalAPOutstanding)}</span> outstanding
							</p>
						</div>
						<div class="flex items-center gap-2">
							<div class="w-40">
								<div class="select-wrapper">
									<select bind:value={apStatusFilter} class="h-10">
										<option value="">All Statuses</option>
										<option value="UNPAID">Unpaid</option>
										<option value="PARTIAL">Partial</option>
										<option value="PAID">Paid</option>
										<option value="WRITTEN_OFF">Written Off</option>
									</select>
								</div>
							</div>
							<Button
								variant="outline"
								size="sm"
								class="{btnSecondary} gap-1"
								onclick={() => openSupplierPayment()}
							>
								<Plus class="h-3 w-3" />
								Payment
							</Button>
						</div>
					</div>

					{#if apLoading}
						<div class="divide-y divide-border/70">
							{#each [0, 60, 120, 180, 240, 300] as delay (delay)}
								<div class="flex items-center gap-4 px-4 py-3.5">
									<Skeleton class="h-4 w-1/5" style="animation-delay: {delay}ms;" />
									<Skeleton class="h-4 w-1/6" />
									<Skeleton class="ml-auto h-4 w-16" />
									<Skeleton class="h-4 w-16" />
									<Skeleton class="h-4 w-16" />
									<Skeleton class="h-5 w-16 rounded-md" />
								</div>
							{/each}
						</div>
					{:else if payables.length === 0}
						<EmptyState
							icon={Truck}
							title="No payables yet"
							description="Purchase orders on credit will appear here for payment."
							actionLabel="Record Payment"
							onAction={() => openSupplierPayment()}
						/>
					{:else if filteredPayables.length === 0}
						<EmptyState
							icon={Search}
							title="No matching payables"
							description="Nothing with this status — try another filter."
							actionLabel="Clear Filter"
							onAction={() => (apStatusFilter = '')}
						/>
					{:else}
						<div class="overflow-x-auto">
							<table class="ledger-table min-w-[56rem]">
								<thead>
									<tr>
										<th>Supplier</th>
										<th>PO #</th>
										<th class="text-right">Amount</th>
										<th class="text-right">Paid</th>
										<th class="text-right">Outstanding</th>
										<th>Status</th>
										<th>Due Date</th>
										<th class="text-right">Actions</th>
									</tr>
								</thead>
								<tbody>
									{#each filteredPayables as ap (ap.ID)}
										{@const out = outstandingOfAP(ap)}
										{@const overdue = isOverdueAP(ap)}
										<tr>
											<td>
												<div class="flex flex-col">
													<span class="font-semibold text-foreground">{supplierName(ap)}</span>
													{#if ap.PurchaseOrder?.OrderDate}
														<span class="text-xs text-muted-foreground">
															Ordered {formatDate(ap.PurchaseOrder.OrderDate)}
														</span>
													{/if}
												</div>
											</td>
											<td class="num-mono text-muted-foreground">
												{ap.PurchaseOrder ? `#${ap.PurchaseOrder.ID}` : `#${ap.PurchaseOrderID}`}
											</td>
											<td class="col-num text-foreground">{money(ap.Amount)}</td>
											<td class="col-num text-muted-foreground">{money(ap.PaidAmount)}</td>
											<td
												class="col-num font-semibold {out > 0 ? 'text-foreground' : 'text-success'}"
											>
												{money(out)}
											</td>
											<td>
												<span
													class={cn(
														statusBadge[ap.Status] ?? 'badge-neutral',
														'tracking-wide uppercase'
													)}
												>
													{ap.Status}
												</span>
											</td>
											<td class="whitespace-nowrap">
												{#if ap.DueDate}
													<div class="flex flex-col">
														<span
															class={cn(
																'text-sm',
																overdue ? 'font-semibold text-danger' : 'text-muted-foreground'
															)}
														>
															{formatDate(ap.DueDate)}
														</span>
														{#if overdue}
															<span class="flex items-center gap-1 text-xs text-danger">
																<AlertTriangle class="h-3 w-3" />
																Overdue
															</span>
														{/if}
													</div>
												{:else}
													<span class="text-muted-foreground">—</span>
												{/if}
											</td>
											<td>
												<div class="flex justify-end">
													{#if ap.Status !== 'PAID'}
														<Button
															variant="outline"
															size="sm"
															class="{btnSecondary} h-7 gap-1 px-2 text-xs"
															onclick={() => openSupplierPayment(ap)}
														>
															<HandCoins class="h-3.5 w-3.5" />
															Payment
														</Button>
													{:else}
														<span class="text-xs text-muted-foreground">Settled</span>
													{/if}
												</div>
											</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{/if}
				</div>
			</div>
		{:else if activeTab === 'expenses'}
			<ExpensesTab onchange={() => void refreshAllFinance()} />
		{:else if activeTab === 'setup'}
			<AccountingSetupTab />
		{:else if activeTab === 'journals'}
			<section class="panel overflow-hidden">
				<div class="panel-header flex flex-wrap items-center justify-between gap-3">
					<div>
						<p class="overline">Immutable Audit Trail</p>
						<h2 class="section-title">Journal Entries</h2>
					</div>
					<div class="flex items-center gap-2">
						{#if auth.hasPermission('finance.manage')}
							<Button size="sm" class="btn-soothe gap-1.5" onclick={() => void openJournalModal()}>
								<Plus class="h-3.5 w-3.5" />
								New Journal Entry
							</Button>
						{/if}
						<Button variant="outline" size="sm" onclick={() => void loadJournalEntries()}>
							Refresh
						</Button>
					</div>
				</div>
				{#if journalsLoading}
					<div class="p-6 text-sm text-muted-foreground">Loading journal entries...</div>
				{:else if journalEntries.length === 0}
					<EmptyState
						icon={BookOpen}
						title="No journal entries yet"
						description="Sales, PO receipts, expenses, and adjustments post here automatically."
					/>
				{:else}
					<div class="overflow-x-auto">
						<table class="ledger-table w-full">
							<thead>
								<tr>
									<th class="w-28 whitespace-nowrap">Date</th>
									<th class="w-32 whitespace-nowrap">Reference</th>
									<th class="w-28 whitespace-nowrap">Type</th>
									<th>Description</th>
									<th class="w-16 text-right whitespace-nowrap">Lines</th>
									<th class="w-24 text-right whitespace-nowrap">Action</th>
								</tr>
							</thead>
							<tbody>
								{#each journalEntries as entry (entry.ID)}
									<tr>
										<td class="num-mono text-xs whitespace-nowrap">{formatDate(entry.Date)}</td>
										<td class="num-mono text-xs font-semibold whitespace-nowrap">{entry.Reference}</td>
										<td class="whitespace-nowrap"><span class="badge-neutral text-[11px]">{entry.SourceType}</span></td>
										<td class="max-w-xs truncate text-sm" title={entry.Description}>{entry.Description}</td>
										<td class="col-num num-mono">{entry.Lines?.length || 0}</td>
										<td class="text-right whitespace-nowrap">
											{#if entry.ReversedEntryID}
												<span class="badge-warning text-xs">
													Reverses #{entry.ReversedEntryID}
												</span>
											{:else if auth.hasPermission('finance.manage')}
												<Button
													variant="outline"
													size="sm"
													class="h-7 text-xs text-danger"
													onclick={() => {
														reverseTarget = entry;
														reverseReason = '';
													}}
												>
													Reverse
												</Button>
											{/if}
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/if}
			</section>
		{:else if activeTab === 'periods'}
			<div class="space-y-6">
				<section class="panel">
					<div class="panel-header">
						<div>
							<p class="overline">Financial control</p>
							<h2 class="section-title">Accounting periods</h2>
							<p class="text-sm text-muted-foreground">
								A closed period blocks every journal posting in its date range.
							</p>
						</div>
					</div>
					<div class="panel-body space-y-5">
						{#if periodsLoading}
							<Skeleton class="h-24 w-full" />
						{:else if periods.length === 0}
							<EmptyState
								icon={BookOpen}
								title="No accounting periods"
								description="Create a period to establish a posting lock boundary."
							/>
						{:else}
							<div class="overflow-x-auto">
								<table class="ledger-table">
									<thead>
										<tr>
											<th>Period</th>
											<th>Start</th>
											<th>End</th>
											<th>Status</th>
											<th class="text-right">Action</th>
										</tr>
									</thead>
									<tbody>
										{#each periods as period (period.ID)}
											<tr>
												<td class="font-medium">{period.Name}</td>
												<td class="num-mono">{formatDate(period.StartDate)}</td>
												<td class="num-mono">{formatDate(period.EndDate)}</td>
												<td>
													<span class={period.Status === 'OPEN' ? 'badge-success' : 'badge-warning'}>
														{period.Status}
													</span>
												</td>
												<td class="text-right">
													{#if auth.hasPermission('finance.manage')}
														<div class="flex justify-end gap-1.5">
															<Button variant="outline" size="sm" onclick={() => togglePeriod(period)}>
																{period.Status === 'OPEN' ? 'Close' : 'Reopen'}
															</Button>
															{#if period.Status === 'OPEN'}
																<Button
																	variant="outline"
																	size="sm"
																	class="text-warning"
																	onclick={() => closeYear(period)}
																>
																	Close Year-End
																</Button>
															{/if}
														</div>
													{/if}
												</td>
											</tr>
										{/each}
									</tbody>
								</table>
							</div>
						{/if}

						{#if auth.hasPermission('finance.manage')}
							<div class="grid gap-2 border-t border-border pt-4 sm:grid-cols-4">
								<Input placeholder="Period name" bind:value={periodForm.name} />
								<Input type="date" bind:value={periodForm.startDate} />
								<Input type="date" bind:value={periodForm.endDate} />
								<Button onclick={createPeriod} disabled={!periodForm.startDate || !periodForm.endDate}>
									<Plus class="mr-2 h-4 w-4" /> Create
								</Button>
							</div>
						{/if}
					</div>
				</section>
			</div>
		{:else}
			<div class="space-y-6">
				<div
					class="panel flex flex-col gap-4 p-4 lg:flex-row lg:items-center lg:justify-between"
					data-animate="fade-up"
				>
					<GlassTabs
						bind:value={stmtTab}
						tabs={[
							{ value: 'income', label: 'Income Statement' },
							{ value: 'balance', label: 'Balance Sheet' },
							{ value: 'trial', label: 'Trial Balance' }
						]}
						class="overflow-x-auto"
					/>
					<div class="flex flex-wrap items-center gap-2">
						{#if stmtTab === 'balance'}
							<span class="text-xs font-medium text-muted-foreground">As of</span>
							<Input
								type="date"
								bind:value={to}
								class="{inputClass} num-mono w-40"
								aria-label="As of date"
							/>
						{:else}
							<Input
								type="date"
								bind:value={from}
								class="{inputClass} num-mono w-40"
								aria-label="From date"
							/>
							<span class="text-sm text-muted-foreground">→</span>
							<Input
								type="date"
								bind:value={to}
								class="{inputClass} num-mono w-40"
								aria-label="To date"
							/>
						{/if}
						<Button
							variant="outline"
							size="sm"
							class="{btnSecondary} gap-1"
							disabled={stmtLoading}
							onclick={() => loadStatement()}
						>
							{#if stmtLoading}
								<Loader2 class="h-3 w-3 animate-spin" />
							{:else}
								<Search class="h-3 w-3" />
							{/if}
							Apply
						</Button>
					</div>
				</div>

				{#key stmtTab}
					<div in:fly={{ y: 16, duration: 250 }}>
						{#if stmtLoading}
							<div class="panel space-y-4 p-6">
								<Skeleton class="h-4 w-44" />
								{#each [0, 70, 140, 210, 280, 350] as delay (delay)}
									<Skeleton class="h-9 w-full" style="animation-delay: {delay}ms;" />
								{/each}
							</div>
						{:else if stmtTab === 'income'}
							{#if income}
								<div class="panel overflow-hidden">
									<div class="panel-header">
										<div>
											<p class="flex items-center gap-1.5 overline">
												<Scale class="h-3.5 w-3.5" />
												Income Statement
											</p>
											<p class="mt-1 text-sm text-muted-foreground">{periodLabel}</p>
										</div>
									</div>
									<div class="border-b border-border px-5 pt-5 pb-4">
										<BarChart
											data={incomeChartData}
											x="key"
											y="value"
											c="key"
											cDomain={incomeDomain}
											cRange={incomeRange}
											yDomain={[0, incomePeak * 1.12]}
											padding={{ top: 16, right: 8, bottom: 4, left: 8 }}
											axis="x"
											grid={{ y: { stroke: 'hsl(var(--border))', dashArray: '2 4' } }}
											tooltip={stmtTip}
											props={{
												xAxis: {
													tickMarks: false,
													tickLabelProps: { fill: 'hsl(var(--muted-foreground))', fontSize: 11 }
												}
											}}
											class="h-56 w-full"
										/>
									</div>
									<div class="mx-auto max-w-2xl px-6 py-6">
										<dl>
											<div class="flex items-baseline justify-between py-2">
												<dt class="text-sm font-medium text-foreground">Revenue</dt>
												<dd class="num-mono text-sm font-semibold text-foreground">
													{money(income.Revenue)}
												</dd>
											</div>
											<div class="flex items-baseline justify-between py-2 pl-6">
												<dt class="text-sm text-muted-foreground">− Cost of Goods Sold</dt>
												<dd class="num-mono text-sm text-muted-foreground">{money(income.COGS)}</dd>
											</div>
											<div
												class="flex items-baseline justify-between border-t border-border py-2.5"
											>
												<dt class="text-sm font-semibold text-foreground">
													Gross Profit
													{#if grossMargin !== null}
														<span class="num-mono text-xs font-normal text-muted-foreground">
															· {formatPercent(grossMargin)} margin
														</span>
													{/if}
												</dt>
												<dd class="num-mono text-sm font-semibold text-foreground">
													{money(income.GrossProfit)}
												</dd>
											</div>
											<div class="flex items-baseline justify-between py-2 pl-6">
												<dt class="text-sm text-muted-foreground">− Operating Expenses</dt>
												<dd class="num-mono text-sm text-muted-foreground">
													{money(income.Expenses)}
												</dd>
											</div>
											<div class="mt-2 flex items-baseline justify-between border-t-2 border-border pt-3.5">
												<dt class="font-display text-sm font-bold text-foreground">
													Net Income
													{#if netMargin !== null}
														<span class="num-mono text-xs font-medium text-muted-foreground"
															>· {formatPercent(netMargin)}</span
														>
													{/if}
												</dt>
												<dd class="kpi-num text-xl {netPositive ? 'text-foreground' : 'text-danger'}">
													{money(income.NetIncome)}
												</dd>
											</div>
										</dl>
									</div>
								</div>
							{:else}
								<div class="panel">
									<EmptyState
										icon={Scale}
										title="No statement data"
										description="Post transactions, then run the report again."
									/>
								</div>
							{/if}
						{:else if stmtTab === 'balance'}
							{#if sheet}
								<div class="panel overflow-hidden">
									<div
										class="panel-header flex-col items-stretch gap-3 sm:flex-row sm:items-center sm:justify-between"
									>
										<div>
											<p class="flex items-center gap-1.5 overline">
												<BookOpen class="h-3.5 w-3.5" />
												Balance Sheet
											</p>
											<p class="mt-1 text-sm text-muted-foreground">
												{to ? `As of ${formatDate(to)}` : 'As of today (cumulative)'}
											</p>
										</div>
										{#if sheet.Balanced}
											<span class="badge-success w-fit">
												<CheckCircle2 class="h-3.5 w-3.5" />
												Balanced
											</span>
										{:else}
											<span class="badge-danger w-fit">
												<AlertTriangle class="h-3.5 w-3.5" />
												Out of balance
											</span>
										{/if}
									</div>

									<div class="border-b border-border px-5 pt-5 pb-4">
										<div class="mx-auto max-w-md">
											<BarChart
												data={sheetChartData}
												x="key"
												y="value"
												c="key"
												cDomain={sheetDomain}
												cRange={sheetRange}
												yDomain={[0, sheetPeak * 1.12]}
												padding={{ top: 16, right: 8, bottom: 4, left: 8 }}
												axis="x"
												grid={{ y: { stroke: 'hsl(var(--border))', dashArray: '2 4' } }}
												tooltip={stmtTip}
												props={{
													xAxis: {
														tickMarks: false,
														tickLabelProps: { fill: 'hsl(var(--muted-foreground))', fontSize: 11 }
													}
												}}
												class="h-48 w-full"
											/>
										</div>
										<p class="mt-2 text-center text-xs text-muted-foreground">
											{sheet.Balanced
												? 'Assets equal liabilities plus equity — the ledger balances.'
												: 'Assets do not equal liabilities plus equity — review postings.'}
										</p>
									</div>

									<div class="grid gap-px bg-border md:grid-cols-2">
										<div class="bg-card p-6">
											<p class="overline">Assets</p>
											<p class="kpi-num mt-3 text-3xl text-foreground">{money(sheet.Assets)}</p>
											<p class="mt-2 text-xs text-muted-foreground">Everything the business owns</p>
										</div>
										<div class="bg-card p-6">
											<p class="overline">Liabilities & Equity</p>
											<div class="mt-3 space-y-2.5">
												<div class="flex items-baseline justify-between">
													<span class="text-sm font-medium text-foreground">Liabilities</span>
													<span class="num-mono text-sm font-semibold text-foreground">
														{money(sheet.Liabilities)}
													</span>
												</div>
												<div class="flex items-baseline justify-between">
													<span class="text-sm font-medium text-foreground">Equity</span>
													<span class="num-mono text-sm font-semibold text-foreground">
														{money(sheet.Equity)}
													</span>
												</div>
												<div class="flex items-baseline justify-between pl-4">
													<span class="text-xs text-muted-foreground">incl. Retained Earnings</span>
													<span class="num-mono text-xs text-muted-foreground">
														{money(sheet.RetainedEarnings)}
													</span>
												</div>
												<div
													class="flex items-baseline justify-between border-t border-border pt-2.5"
												>
													<span class="text-sm font-bold text-foreground"
														>Total Liabilities & Equity</span
													>
													<span class="num-mono text-sm font-bold text-foreground">
														{money(sheet.TotalLiabilitiesAndEquity)}
													</span>
												</div>
											</div>
										</div>
									</div>

									<div class="border-t border-border bg-muted/50 px-6 py-4">
										<div class="flex flex-wrap items-center justify-center gap-x-4 gap-y-2">
											<div class="text-center">
												<p class="overline">Assets</p>
												<p class="num-mono text-lg font-bold text-foreground">
													{money(sheet.Assets)}
												</p>
											</div>
											<span class="font-display text-xl text-muted-foreground">=</span>
											<div class="text-center">
												<p class="overline">Liabilities</p>
												<p class="num-mono text-lg font-bold text-foreground">
													{money(sheet.Liabilities)}
												</p>
											</div>
											<span class="font-display text-xl text-muted-foreground">+</span>
											<div class="text-center">
												<p class="overline">Equity</p>
												<p class="num-mono text-lg font-bold text-foreground">
													{money(sheet.Equity)}
												</p>
											</div>
										</div>
									</div>
								</div>
							{:else}
								<div class="panel">
									<EmptyState
										icon={BookOpen}
										title="No statement data"
										description="Post transactions, then run the report again."
									/>
								</div>
							{/if}
						{:else if trialRows && trialRows.length > 0}
							<div class="panel overflow-hidden">
								<div class="overflow-x-auto">
									<table class="ledger-table min-w-[52rem]">
										<thead>
											<tr>
												<th>Code</th>
												<th>Account</th>
												<th>Type</th>
												<th class="text-right">Debit</th>
												<th class="text-right">Credit</th>
												<th class="text-right">Balance</th>
											</tr>
										</thead>
										<tbody>
											{#each trialRows as row (row.AccountID)}
												<tr>
													<td class="num-mono text-muted-foreground">{row.Code}</td>
													<td class="font-medium text-foreground">{row.Name}</td>
													<td>
														<span class={cn(accountBadge(row.Type), 'tracking-wide uppercase')}>
															{row.Type}
														</span>
													</td>
													<td class="col-num text-foreground">
														{num(row.TotalDebit) !== 0 ? money(row.TotalDebit) : '—'}
													</td>
													<td class="col-num text-foreground">
														{num(row.TotalCredit) !== 0 ? money(row.TotalCredit) : '—'}
													</td>
													<td
														class="col-num font-semibold {num(row.Balance) < 0
															? 'text-danger'
															: 'text-foreground'}"
													>
														{money(row.Balance)}
													</td>
												</tr>
											{/each}
										</tbody>
										<tfoot>
											<tr class="border-t-2 border-border bg-muted/60">
												<td colspan="3" class="px-3.5 py-3 overline">
													Totals · {trialRows.length} account{trialRows.length === 1 ? '' : 's'}
												</td>
												<td
													class="num-mono px-3.5 py-3 text-right text-sm font-bold text-foreground"
												>
													{money(tbTotals.debit)}
												</td>
												<td
													class="num-mono px-3.5 py-3 text-right text-sm font-bold text-foreground"
												>
													{money(tbTotals.credit)}
												</td>
												<td class="px-3.5 py-3 text-right">
													{#if tbBalanced}
														<span class="badge-success">Debits = Credits ✓</span>
													{:else}
														<span class="badge-danger">
															Difference {money(Math.abs(tbTotals.debit - tbTotals.credit))}
														</span>
													{/if}
												</td>
											</tr>
										</tfoot>
									</table>
								</div>
							</div>
						{:else}
							<div class="panel">
								<EmptyState
									icon={BookOpen}
									title="No accounts to show"
									description="The ledger is empty for this period — adjust the date range or post transactions."
								/>
							</div>
						{/if}
					</div>
				{/key}
			</div>
		{/if}
	</div>
</div>

<Dialog.Root bind:open={payOpen}>
	<Dialog.Content class="max-h-[85vh] overflow-y-auto sm:max-w-[480px]">
		<Dialog.Header>
			<Dialog.Title>Record Payment</Dialog.Title>
			<Dialog.Description>
				{payTarget
					? `Applying to ${payTarget.Order?.OrderNumber ?? `receivable #${payTarget.ID}`}`
					: 'Log an incoming customer payment.'}
			</Dialog.Description>
		</Dialog.Header>

		<div class="space-y-4 py-4">
			{#if payTarget}
				<div
					class="flex items-center justify-between rounded-md border border-border bg-muted/50 px-3 py-2.5"
				>
					<div>
						<p class="text-sm font-semibold text-foreground">{customerName(payTarget)}</p>
						<p class="num-mono text-xs text-muted-foreground">
							{payTarget.Order?.OrderNumber || `#${payTarget.OrderID}`}
						</p>
					</div>
					<div class="text-right">
						<p class="overline">Outstanding</p>
						<p class="num-mono text-sm font-bold text-foreground">
							{money(outstandingOf(payTarget))}
						</p>
					</div>
				</div>
			{/if}

			<div class="space-y-2">
				<Label>Customer</Label>
				<div class="select-wrapper">
					<select bind:value={payCustomerId} disabled={!!payTarget} class="h-10">
						{#each customerOptions as c (c.value)}
							<option value={c.value}>{c.label}</option>
						{/each}
					</select>
				</div>
			</div>

			<div class="space-y-2">
				<Label>Amount</Label>
				<Input
					type="number"
					min="0"
					step="0.01"
					bind:value={payAmount}
					placeholder="0.00"
					class="{inputClass} num-mono"
				/>
			</div>

			<div class="space-y-2">
				<Label>Method</Label>
				<div class="grid grid-cols-4 gap-2">
					{#each methods as m (m.value)}
						{@const Icon = m.icon}
						<button
							type="button"
							onclick={() => (payMethod = m.value)}
							class={cn(
								'flex flex-col items-center gap-1.5 rounded-md border px-2 py-2.5 text-xs font-semibold transition-all',
								payMethod === m.value
									? 'border-primary/40 bg-accent text-accent-foreground shadow-xs'
									: 'border-border bg-card text-muted-foreground hover:border-muted-foreground/40 hover:text-foreground'
							)}
						>
							<Icon class="h-4 w-4" />
							{m.label}
						</button>
					{/each}
				</div>
			</div>

			<div class="space-y-2">
				<Label>Notes <span class="font-normal text-muted-foreground">(optional)</span></Label>
				<textarea
					bind:value={payNotes}
					rows="2"
					placeholder="Reference, cheque no, remarks..."
					class="glass-textarea w-full px-3 py-2 text-sm"
				></textarea>
			</div>
		</div>

		<Dialog.Footer>
			<Button variant="outline" class={btnSecondary} onclick={() => (payOpen = false)}
				>Cancel</Button
			>
			<Button
				onclick={submitPayment}
				disabled={paying}
				class="btn-soothe h-10 gap-2 px-5 text-sm font-semibold"
			>
				{#if paying}
					<Loader2 class="h-4 w-4 animate-spin" />
				{:else}
					<HandCoins class="h-4 w-4" />
				{/if}
				Record Payment
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={spOpen}>
	<Dialog.Content class="max-h-[85vh] overflow-y-auto sm:max-w-[480px]">
		<Dialog.Header>
			<Dialog.Title>Record Supplier Payment</Dialog.Title>
			<Dialog.Description>
				{spTarget
					? `Paying PO #${spTarget.PurchaseOrder?.ID ?? spTarget.PurchaseOrderID}`
					: 'Log an outgoing payment to a supplier.'}
			</Dialog.Description>
		</Dialog.Header>

		<div class="space-y-4 py-4">
			{#if spTarget}
				<div
					class="flex items-center justify-between rounded-md border border-border bg-muted/50 px-3 py-2.5"
				>
					<div>
						<p class="text-sm font-semibold text-foreground">{supplierName(spTarget)}</p>
						<p class="num-mono text-xs text-muted-foreground">
							PO #{spTarget.PurchaseOrder?.ID ?? spTarget.PurchaseOrderID}
						</p>
					</div>
					<div class="text-right">
						<p class="overline">Outstanding</p>
						<p class="num-mono text-sm font-bold text-foreground">
							{money(outstandingOfAP(spTarget))}
						</p>
					</div>
				</div>
			{/if}

			<div class="space-y-2">
				<Label>Supplier</Label>
				<div class="select-wrapper">
					<select bind:value={spSupplierId} disabled={!!spTarget} class="h-10">
						{#each supplierOptions as s (s.value)}
							<option value={s.value}>{s.label}</option>
						{/each}
					</select>
				</div>
			</div>

			<div class="space-y-2">
				<Label>Amount</Label>
				<Input
					type="number"
					min="0"
					step="0.01"
					bind:value={spAmount}
					placeholder="0.00"
					class="{inputClass} num-mono"
				/>
			</div>

			<div class="space-y-2">
				<Label>Method</Label>
				<div class="grid grid-cols-4 gap-2">
					{#each methods as m (m.value)}
						{@const Icon = m.icon}
						<button
							type="button"
							onclick={() => (spMethod = m.value)}
							class={cn(
								'flex flex-col items-center gap-1.5 rounded-md border px-2 py-2.5 text-xs font-semibold transition-all',
								spMethod === m.value
									? 'border-primary/40 bg-accent text-accent-foreground shadow-xs'
									: 'border-border bg-card text-muted-foreground hover:border-muted-foreground/40 hover:text-foreground'
							)}
						>
							<Icon class="h-4 w-4" />
							{m.label}
						</button>
					{/each}
				</div>
			</div>

			<div class="space-y-2">
				<Label>Notes <span class="font-normal text-muted-foreground">(optional)</span></Label>
				<textarea
					bind:value={spNotes}
					rows="2"
					placeholder="Reference, cheque no, remarks..."
					class="glass-textarea w-full px-3 py-2 text-sm"
				></textarea>
			</div>
		</div>

		<Dialog.Footer>
			<Button variant="outline" class={btnSecondary} onclick={() => (spOpen = false)}>Cancel</Button
			>
			<Button
				onclick={submitSupplierPayment}
				disabled={spPaying}
				class="btn-soothe h-10 gap-2 px-5 text-sm font-semibold"
			>
				{#if spPaying}
					<Loader2 class="h-4 w-4 animate-spin" />
				{:else}
					<HandCoins class="h-4 w-4" />
				{/if}
				Record Payment
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<!-- Bad Debt Write-Off Dialog -->
<Dialog.Root
	open={!!writeOffTarget}
	onOpenChange={(open) => {
		if (!open) writeOffTarget = null;
	}}
>
	<Dialog.Content class="sm:max-w-[440px]">
		<Dialog.Header>
			<Dialog.Title>Write Off Uncollectible Debt</Dialog.Title>
			<Dialog.Description>
				{writeOffTarget
					? `Write off ${money(outstandingOf(writeOffTarget))} owed by ${customerName(writeOffTarget)} to 5300 Bad Debt Expense.`
					: ''}
			</Dialog.Description>
		</Dialog.Header>
		<div class="py-3">
			<Label class="text-xs text-muted-foreground">Write-Off Reason</Label>
			<Input
				bind:value={writeOffReason}
				placeholder="Customer unreachable, disputed, insolvency..."
				class="glass-input mt-1 h-10"
			/>
		</div>
		<Dialog.Footer>
			<Button variant="outline" class={btnSecondary} onclick={() => (writeOffTarget = null)}>
				Cancel
			</Button>
			<Button variant="destructive" onclick={handleWriteOff} disabled={writingOff}>
				{writingOff ? 'Writing Off...' : 'Confirm Write-Off'}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<!-- Apply Customer Advance Credit Dialog -->
<Dialog.Root
	open={!!advanceDialogTarget}
	onOpenChange={(open) => {
		if (!open) advanceDialogTarget = null;
	}}
>
	<Dialog.Content class="sm:max-w-[440px]">
		<Dialog.Header>
			<Dialog.Title>Apply Customer Advance Credit</Dialog.Title>
			<Dialog.Description>
				{advanceDialogTarget
					? `Customer ${customerName(advanceDialogTarget)} has ${money(advanceAvailable)} available in 2200 Customer Advances.`
					: ''}
			</Dialog.Description>
		</Dialog.Header>
		<div class="space-y-3 py-3">
			<div class="flex items-center justify-between rounded-md border border-border bg-muted/40 px-3 py-2 text-xs">
				<span>Available Advance Credit:</span>
				<span class="num-mono font-semibold text-success">{money(advanceAvailable)}</span>
			</div>
			<div>
				<Label class="text-xs text-muted-foreground">Amount to Apply</Label>
				<Input
					type="number"
					step="0.01"
					min="0"
					bind:value={advanceApplyAmount}
					class="glass-input num-mono mt-1 h-10"
				/>
			</div>
		</div>
		<Dialog.Footer>
			<Button variant="outline" class={btnSecondary} onclick={() => (advanceDialogTarget = null)}>
				Cancel
			</Button>
			<Button
				onclick={handleApplyAdvance}
				disabled={applyingAdvance || advanceAvailable <= 0}
				class="btn-soothe"
			>
				{applyingAdvance ? 'Applying...' : 'Apply Advance'}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<!-- Reverse Journal Entry Dialog -->
<Dialog.Root
	open={!!reverseTarget}
	onOpenChange={(open) => {
		if (!open) reverseTarget = null;
	}}
>
	<Dialog.Content class="sm:max-w-[440px]">
		<Dialog.Header>
			<Dialog.Title>Reverse Journal Entry {reverseTarget?.Reference}</Dialog.Title>
			<Dialog.Description>
				Creates an immutable mirror journal entry inverting all debits and credits.
			</Dialog.Description>
		</Dialog.Header>
		<div class="py-3">
			<Label class="text-xs text-muted-foreground">Reason</Label>
			<Input
				bind:value={reverseReason}
				placeholder="Correction, wrong account, cancelled entry..."
				class="glass-input mt-1 h-10"
			/>
		</div>
		<Dialog.Footer>
			<Button variant="outline" class={btnSecondary} onclick={() => (reverseTarget = null)}>
				Cancel
			</Button>
			<Button variant="destructive" onclick={handleReverseJournal} disabled={reversing}>
				{reversing ? 'Reversing...' : 'Confirm Reversal'}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<!-- Manual Journal Entry Dialog -->
<Dialog.Root bind:open={journalModalOpen}>
	<Dialog.Content class="glass-float sm:max-w-[680px]">
		<Dialog.Header>
			<Dialog.Title class="flex items-center gap-2 font-display text-lg">
				<BookOpen class="h-5 w-5 text-primary" />
				New Manual Journal Entry
			</Dialog.Title>
			<Dialog.Description>
				Post a balanced double-entry adjustment directly to the general ledger.
			</Dialog.Description>
		</Dialog.Header>
		<div class="space-y-4 py-2">
			<div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
				<div class="space-y-1">
					<Label class="text-xs text-muted-foreground">Date</Label>
					<Input type="date" bind:value={jDate} class="glass-input h-10" />
				</div>
				<div class="space-y-1">
					<Label class="text-xs text-muted-foreground">Reference</Label>
					<Input bind:value={jReference} placeholder="JRN-001" class="glass-input num-mono h-10" />
				</div>
				<div class="space-y-1">
					<Label class="text-xs text-muted-foreground">Description *</Label>
					<Input
						bind:value={jDescription}
						placeholder="Accrual or adjustment reason"
						class="glass-input h-10"
					/>
				</div>
			</div>

			<div class="space-y-2">
				<div class="flex items-center justify-between">
					<span class="overline">Journal Lines</span>
					<Button type="button" size="sm" variant="outline" class="h-8 gap-1" onclick={addJournalLine}>
						<Plus class="h-3.5 w-3.5" />
						Add Line
					</Button>
				</div>
				<div class="max-h-60 space-y-2 overflow-y-auto pr-1">
					{#each jLines as line, idx (idx)}
						<div class="glass-soft grid grid-cols-12 items-center gap-2 rounded-xl border border-border/70 p-2">
							<div class="col-span-5">
								<select bind:value={line.accountId} class="glass-input h-9 w-full px-2 text-xs">
									{#each glAccounts as acc (acc.ID)}
										<option value={String(acc.ID)}>{acc.Code} — {acc.Name}</option>
									{/each}
								</select>
							</div>
							<div class="col-span-3">
								<Input
									type="number"
									min="0"
									step="0.01"
									placeholder="Debit"
									bind:value={line.debit}
									class="glass-input num-mono h-9 text-xs"
								/>
							</div>
							<div class="col-span-3">
								<Input
									type="number"
									min="0"
									step="0.01"
									placeholder="Credit"
									bind:value={line.credit}
									class="glass-input num-mono h-9 text-xs"
								/>
							</div>
							<div class="col-span-1 flex justify-end">
								<Button
									type="button"
									size="icon"
									variant="ghost"
									class="h-8 w-8 text-danger"
									disabled={jLines.length <= 2}
									onclick={() => removeJournalLine(idx)}
									aria-label="Remove line"
								>
									×
								</Button>
							</div>
						</div>
					{/each}
				</div>
			</div>

			<div class="glass-soft flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border/70 px-4 py-2.5 text-xs">
				<div class="flex items-center gap-4">
					<span>Debits: <strong class="num-mono text-foreground">{money(journalTotalDebit)}</strong></span>
					<span>Credits: <strong class="num-mono text-foreground">{money(journalTotalCredit)}</strong></span>
				</div>
				<span class={journalBalanced ? 'badge-success' : 'badge-warning'}>
					{journalBalanced ? 'Balanced' : 'Unbalanced'}
				</span>
			</div>
		</div>
		<Dialog.Footer class="gap-2">
			<Button variant="outline" class={btnSecondary} onclick={() => (journalModalOpen = false)}>
				Cancel
			</Button>
			<Button
				class="btn-soothe"
				onclick={() => void submitManualJournal()}
				disabled={postingJournal || !journalBalanced}
			>
				{postingJournal ? 'Posting...' : 'Post Entry'}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<style>
	:global(.ledger-tip) {
		background: hsl(var(--card));
		border: 1px solid hsl(var(--border));
		border-radius: var(--radius);
		box-shadow: var(--shadow-md);
		padding: 0.5rem 0.625rem;
		min-width: 6.5rem;
	}
	:global(.ledger-tip .ledger-tip-label) {
		display: flex;
		align-items: center;
		font-size: 0.6875rem;
		font-weight: 600;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		color: hsl(var(--muted-foreground));
	}
	:global(.ledger-tip .ledger-tip-value) {
		margin-top: 0.125rem;
		font-size: 0.9375rem;
		font-weight: 600;
		color: hsl(var(--foreground));
	}
	:global(.ledger-tip .ledger-tip-value span) {
		margin-left: 0.25rem;
		font-size: 0.6875rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
	}
</style>
