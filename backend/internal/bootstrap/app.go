package bootstrap

import (
	"context"
	"inventory/backend/internal/app"
	"inventory/backend/internal/config"
	"inventory/backend/internal/consumers"
	"inventory/backend/internal/handlers"
	"inventory/backend/internal/integrations"
	"inventory/backend/internal/keycloak"
	"inventory/backend/internal/message_broker"
	"inventory/backend/internal/migrations"
	"inventory/backend/internal/oidc"
	"inventory/backend/internal/pii"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/router"
	"inventory/backend/internal/services"
	"inventory/backend/internal/storage"
	"inventory/backend/internal/telemetry"
	"inventory/backend/internal/websocket"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	"github.com/sirupsen/logrus"
)

// App holds all application-wide dependencies.
type App struct {
	Container        *app.Container
	Cfg              *config.Config
	ReportingService *services.ReportingService
	Hub              *websocket.Hub
	JobRepo          repository.JobRepository
	NotificationRepo repository.NotificationRepository
	Server           *http.Server
	Cron             *cron.Cron
	MinIOUploader    storage.Uploader

	shutdownTracer func(context.Context) error

	// cancelFuncs holds the cancel funcs returned by each consumer's
	// Start(). Stop() invokes them so the AMQP Subscribe goroutines exit
	// before we tear down the message-broker connection.
	cancelFuncs []context.CancelFunc
}

// NewApp initializes the application and its dependencies.
func NewApp(cfg *config.Config) *App {
	var shutdownTracer func(context.Context) error
	if cfg.OTLPEndpoint != "" {
		var err error
		shutdownTracer, err = telemetry.InitTracer(context.Background(), cfg.ServiceName, cfg.OTLPEndpoint)
		if err != nil {
			logrus.Fatalf("Failed to initialize tracer: %v", err)
		}
		logrus.Infof("OpenTelemetry tracing enabled, exporting to %s", cfg.OTLPEndpoint)
	}

	// Initialize field-level PII protection before any model hook can run.
	// A dedicated key is preferred; SESSION_SECRET is accepted as a migration
	// fallback so existing installations can encrypt in place on first boot.
	piiKey := cfg.PIIEncryptionKey
	if piiKey == "" {
		piiKey = cfg.SessionSecret
		logrus.Warn("PII_ENCRYPTION_KEY is unset; using SESSION_SECRET for PII encryption fallback")
	}
	if err := pii.Init(piiKey); err != nil {
		logrus.Fatalf("Failed to initialize PII encryption: %v", err)
	}

	// Initialize database connection. InitDB runs GORM AutoMigrate in dev
	// mode as a safety net for any tables the GORM models describe but the
	// SQL migrations don't yet cover.
	repository.InitDB(cfg)
	gormDB := repository.DB()

	// Apply the embedded SQL migrations. This is the source of truth for
	// schema and RBAC reference data (permissions, roles, role_permissions,
	// system_settings, alert role subscriptions, etc.). Idempotent: on a
	// fresh DB it creates every table and seeds the data; on a warm DB it
	// applies only the pending versions tracked in `schema_migrations`.
	// Without this step, a fresh environment boots with empty RBAC tables
	// (the bug that hid every product permission from the Admin role).
	//
	// CRITICAL: this runs BEFORE GORM AutoMigrate. If AutoMigrate ran
	// first, it would create the tables based on the GORM models, and the
	// SQL `CREATE TABLE` statements would then fail with "already exists"
	// — leaving the migration in a DIRTY state. The SQL files are
	// authoritative; AutoMigrate is a safety net for any GORM-only models
	// that aren't covered by SQL yet.
	if err := migrations.Run(gormDB); err != nil {
		logrus.Fatalf("SQL migrations failed (database is unusable): %v", err)
	}

	// Now that SQL has authoritative schema + seed data, run GORM
	// AutoMigrate as a safety net for any tables GORM knows about that
	// the SQL files don't yet cover. This is a no-op for tables SQL
	// already created (it only adds missing columns/tables).
	if cfg.AppEnv == "dev" {
		repository.RunAutoMigrate()
	} else {
		logrus.Info("GORM AutoMigrate skipped (APP_ENV != dev); SQL migrations are the source of truth")
	}

	// Check if search index migration should run
	if os.Getenv("RUN_MIGRATIONS") == "true" {
		logrus.Info("RUN_MIGRATIONS environment variable is true. Running search index population...")
		if err := migrations.PopulateSearchIndex(gormDB); err != nil {
			logrus.Fatalf("Failed to run search index population on startup: %v", err)
		}
		logrus.Info("Search index population completed.")
	}

	// Idempotent Go seeders. These run after the SQL migrations because the
	// reference data they insert (units, chart of accounts, AI agent user)
	// lives in Go rather than SQL. Each one is a no-op if its data is
	// already present.
	if err := migrations.SeedRoles(gormDB); err != nil {
		logrus.Errorf("Failed to seed roles: %v", err)
	}
	if err := migrations.SeedAIUser(gormDB); err != nil {
		logrus.Errorf("Failed to seed AI Agent user: %v", err)
	}
	if err := migrations.BackfillPII(gormDB); err != nil {
		logrus.Fatalf("Failed to encrypt legacy PII: %v", err)
	}

	// Initialize Redis client
	repository.InitRedis(cfg)

	// Initialize RabbitMQ
	message_broker.InitRabbitMQ(cfg.RabbitMQURL)

	// Initialize WebSocket Hub
	hub := websocket.NewHub()
	go hub.Run()

	// Initialize MinIO Uploader
	minioUploader, err := storage.NewMinIOUploader(cfg)
	if err != nil {
		logrus.Fatalf("Failed to initialize MinIO uploader: %v", err)
	}

	// Initialize Repositories
	jobRepo := repository.NewJobRepository(gormDB)
	c := &app.Container{
		Cfg:      cfg,
		DB:       gormDB,
		Redis:    repository.GetClient(),
		Hub:      hub,
		Uploader: minioUploader,
		Jobs:     jobRepo,
	}
	c.Products = repository.NewProductRepository(c.DB)
	c.Categories = repository.NewCategoryRepository(c.DB)
	c.Suppliers = repository.NewSupplierRepository(c.DB)
	c.Payments = repository.NewPaymentRepository(c.DB)
	c.Forecasting = repository.NewForecastingRepository(c.DB)
	c.Barcode = repository.NewBarcodeRepository(c.DB)
	c.CRM = repository.NewCRMRepository(c.DB)
	c.TimeTracking = repository.NewTimeTrackingRepository(c.DB)
	c.Reports = repository.NewReportsRepository(c.DB)
	c.Notifications = repository.NewNotificationRepository(c.DB)
	c.Search = repository.NewSearchRepository(c.DB)
	c.Users = repository.NewUserRepository(c.DB)
	c.UserMFA = repository.NewUserMFARepository(c.DB)
	c.Identity = keycloak.NewClient(keycloak.Config{
		BaseURL:                 cfg.KeycloakURL,
		Realm:                   cfg.KeycloakRealm,
		BackendClientID:         cfg.KeycloakBackendClientID,
		BackendClientSecret:     cfg.KeycloakBackendClientSecret,
		ProvisionerClientID:     cfg.KeycloakProvisionerClientID,
		ProvisionerClientSecret: cfg.KeycloakProvisionerClientSecret,
		Timeout:                 cfg.KeycloakTimeout,
	})
	c.OIDC = oidc.New(oidc.Config{
		IssuerURL:    cfg.IdentityIssuerURL(),
		Audience:     cfg.OIDCAudience,
		ClientID:     cfg.OIDCClientID,
		ClientSecret: cfg.IdentityClientSecret(),
		RedirectURL:  cfg.OIDCRedirectURL,
		Scopes:       strings.Fields(cfg.OIDCScopes),
	})
	c.Roles = repository.NewRoleRepository(c.DB, c.Redis)
	c.RoleSync = services.NewRoleSyncService(c.Roles, c.Identity).WithEnabled(cfg.RoleSyncEnabled)
	c.IdentityService = services.NewIdentityService(c.Users, c.Identity, c.DB, cfg.SessionKey()).WithRoleSync(c.RoleSync)
	c.Dashboard = repository.NewDashboardRepository(c.DB)
	c.Replenishment = repository.NewReplenishmentRepository(c.DB)
	c.SettingsRepo = repository.NewSettingsRepository(c.DB)
	c.Locations = repository.NewLocationRepository(c.DB)

	// Initialize Services
	c.Payment = services.NewPaymentService(cfg, c.Payments)
	c.ForecastingSvc = services.NewForecastingService(c.Forecasting, cfg)
	c.BarcodeSvc = services.NewBarcodeService(c.Barcode)
	c.SettingsSvc = services.NewSettingsService(c.SettingsRepo)
	c.CRMService = services.NewCRMService(c.CRM, c.DB, c.SettingsSvc, cfg, c.IdentityService)
	c.TimeTrackingSvc = services.NewTimeTrackingService(c.TimeTracking, c.Users)
	c.Reporting = services.NewReportingService(c.Reports, c.Uploader, c.Jobs, c.Hub, cfg, c.SettingsSvc)
	c.SearchSvc = services.NewSearchService(c.DB, c.Search, c.Products, c.Users, c.Suppliers, c.Categories)
	c.ReplenishmentSvc = services.NewReplenishmentService(c.Replenishment)
	c.Role = services.NewRoleService(c.Roles)
	c.RetentionSvc = services.NewRetentionService(c.DB, c.Identity, cfg.SessionKey(), cfg.RetentionDays)
	c.Retention = handlers.NewRetentionHandler(c.RetentionSvc, c.DB, cfg.RetentionEnabled)
	c.Pricing = services.NewPricingService(c.DB, c.Cfg.PricingEngine)
	c.Sales = services.NewSalesService(c.DB, c.SettingsSvc, c.Reporting)
	c.Sales.Pricing = c.Pricing
	c.PricingHandler = handlers.NewPricingHandler(c.DB, c.Pricing, c.SettingsSvc)
	c.InventoryDepth = services.NewInventoryDepthService(c.DB)
	c.InventoryDepthHandler = handlers.NewInventoryDepthHandler(c.DB, c.InventoryDepth)
	c.Email = services.NewEmailService(cfg)
	c.PurchaseOrder = services.NewPurchaseOrderServiceWithUOM(c.DB, c.Email, c.Cfg.UOMPurchasing)
	c.VendorReturn = services.NewVendorReturnService(c.DB)

	// Initialize Handlers
	c.Product = handlers.NewProductHandler(c.Products, c.DB)
	c.Category = handlers.NewCategoryHandler(c.Categories, c.DB)
	c.Supplier = handlers.NewSupplierHandler(c.Suppliers, c.DB)
	c.PaymentHandler = handlers.NewPaymentHandler(c.Payment)
	c.ReplenishmentHandler = handlers.NewReplenishmentHandler(c.ForecastingSvc, c.ReplenishmentSvc, c.PurchaseOrder, c.VendorReturn, c.Hub, c.Notifications, c.Email)
	c.BarcodeHandler = handlers.NewBarcodeHandler(c.BarcodeSvc)
	c.CRMHandler = handlers.NewCRMHandler(c.CRMService, c.DB)
	c.TimeTrackingHandler = handlers.NewTimeTrackingHandler(c.TimeTrackingSvc)
	c.Report = handlers.NewReportHandler(c.Reporting, c.Jobs, c.DB)
	c.Bulk = handlers.NewBulkHandler(c.Jobs, c.Uploader)
	c.Notification = handlers.NewNotificationHandler(c.Notifications).WithDB(c.DB)
	c.User = handlers.NewUserHandler(c.Users, cfg, c.IdentityService).WithRoleSync(c.RoleSync).WithDB(c.DB)
	c.Auth = handlers.NewAuthHandler(cfg, c.Identity, c.Users, c.UserMFA, c.IdentityService, c.OIDC)
	c.Feature = handlers.NewFeatureHandler(cfg)
	c.SearchHandler = handlers.NewSearchHandler(c.SearchSvc)
	c.DashboardHandler = handlers.NewDashboardHandler(c.Dashboard)
	c.SettingsHandler = handlers.NewSettingsHandler(c.SettingsSvc)
	c.CatalogLookup = handlers.NewCatalogLookupHandler(c.DB, services.NewProductLookupWithDeps(c.DB, c.SettingsSvc), c.SettingsSvc)
	c.PeriodicReportSvc = services.NewPeriodicReportService(c.DB, c.SettingsSvc, c.Notifications, cfg)
	c.PeriodicReports = handlers.NewPeriodicReportHandler(c.DB, c.PeriodicReportSvc)
	c.TemplateSvc = services.NewTemplateService(c.DB, cfg, c.SettingsSvc)
	c.TemplateHandler = handlers.NewTemplateHandler(c.DB, c.TemplateSvc)
	c.PublicPOHandler = handlers.NewPublicPOHandler(c.DB, c.SettingsSvc, c.Notifications)
	c.AIConfigHandler = handlers.NewAIConfigHandler(services.NewAIConfigService(c.SettingsSvc), cfg.AIServiceURL, cfg.AIServiceKey)
	c.RoleHandler = handlers.NewRoleHandler(c.Role).WithRoleSync(c.RoleSync)
	c.Return = handlers.NewReturnHandler(c.DB, cfg, c.SettingsSvc, c.Hub, c.Notifications, c.Reporting)
	c.Promotion = handlers.NewPromotionHandler(c.DB)
	c.SalesHandler = handlers.NewSalesHandler(c.DB, c.SettingsSvc, c.Reporting, c.Sales)
	c.SalesHandler.OfflineIdempotency = cfg.OfflineIdempotency

	c.Integrations = integrations.NewRegistry()
	c.Integrations.Register(&integrations.Shopify{})
	c.Integrations.Register(&integrations.QuickBooks{})

	reportingService := c.Reporting
	notificationRepo := c.Notifications

	// Initialize and start the BulkConsumer
	// We will start consumers in Run()

	// Initialize Cron Scheduler
	scheduler := cron.New()
	scheduler.AddFunc("@every 5m", func() {
		logrus.Info("Running alert check...")
		handlers.CheckAndTriggerAlerts()
	})

	// Scheduled sales & purchase reports: checks every 10 minutes whether the
	// configured daily / weekly / monthly report is due.
	scheduler.AddFunc("@every 10m", func() {
		c.PeriodicReportSvc.RunIfDue()
	})
	scheduler.AddFunc("@daily", func() {
		logrus.Info("Running daily sales summary generation...")
		reportingService.GenerateDailySalesSummary()
	})
	scheduler.AddFunc("@daily", func() {
		if !cfg.RetentionEnabled {
			return
		}
		retentionCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		result, err := c.RetentionSvc.PurgeDeactivatedUsers(retentionCtx, time.Now().UTC())
		if err != nil {
			logrus.WithError(err).Error("deactivated-user retention pass failed")
			return
		}
		logrus.WithFields(logrus.Fields{
			"candidates": result.Candidates,
			"purged":     result.Purged,
			"failed":     result.Failed,
		}).Info("deactivated-user retention pass completed")
	})

	// Setup router
	r := router.SetupRouter(c)

	server := &http.Server{
		Addr:    ":" + cfg.ServerPort,
		Handler: r,
	}

	app := &App{
		Container:        c,
		Cfg:              cfg,
		ReportingService: reportingService,
		Hub:              hub,
		JobRepo:          jobRepo,
		NotificationRepo: notificationRepo,
		Server:           server,
		Cron:             scheduler,
		MinIOUploader:    minioUploader,
		shutdownTracer:   shutdownTracer,
	}

	return app
}

// Run starts the application components.
func (app *App) Run(ctx context.Context) {
	// Start Cron
	app.Cron.Start()

	// Start Server
	go func() {
		logrus.Infof("Server starting on port %s", app.Cfg.ServerPort)
		if err := app.Server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logrus.Fatalf("Server failed to start: %v", err)
		}
	}()

	// Initialize and start Consumers
	app.startConsumers(ctx)

	go app.runRoleSync(ctx)

	<-ctx.Done()
	app.Stop()
}

func (app *App) runRoleSync(ctx context.Context) {
	if app.Container.RoleSync == nil || !app.Cfg.RoleSyncEnabled {
		logrus.Info("Keycloak role synchronization is disabled")
		return
	}
	if !app.Container.RoleSync.Enabled() {
		logrus.Warn("Keycloak role synchronization is not configured; set the provisioner client credentials")
		return
	}

	interval := app.Cfg.RoleSyncInterval
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	for {
		result, err := app.Container.RoleSync.SyncAll(ctx)
		if err != nil {
			logrus.WithError(err).Warn("Keycloak role synchronization failed; will retry")
		} else {
			logrus.WithFields(logrus.Fields{
				"roles":       result.RolesSynced,
				"permissions": result.PermissionRolesSynced,
				"composites":  result.CompositesUpdated,
				"deleted":     result.RolesDeleted,
			}).Info("Keycloak role synchronization completed")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func (app *App) Stop() {
	logrus.Info("Shutdown signal received, shutting down gracefully...")

	// Cancel consumer subscriptions first so the AMQP delivery loops
	// exit before we close the broker connection underneath them.
	for _, cancel := range app.cancelFuncs {
		cancel()
	}
	app.cancelFuncs = nil

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := app.Server.Shutdown(shutdownCtx); err != nil {
		logrus.Errorf("Server forced to shutdown: %v", err)
	}

	app.Cron.Stop()
	if app.shutdownTracer != nil {
		if err := app.shutdownTracer(shutdownCtx); err != nil {
			logrus.Errorf("Failed to shutdown tracer: %v", err)
		}
	}
	repository.CloseDB()
	repository.CloseRedis()
	message_broker.Close()

	logrus.Info("Server exited gracefully")
}

func (app *App) startConsumers(ctx context.Context) {
	db := app.Container.DB
	productRepo := repository.NewProductRepository(db)
	categoryRepo := repository.NewCategoryRepository(db)
	supplierRepo := repository.NewSupplierRepository(db)
	locationRepo := repository.NewLocationRepository(db)

	bulkImportSvc := services.NewBulkImportService(categoryRepo, supplierRepo, locationRepo)
	bulkExportSvc := services.NewBulkExportService()

	bulkConsumer := consumers.NewBulkConsumer(db, app.JobRepo, productRepo, categoryRepo, supplierRepo, locationRepo, app.MinIOUploader, bulkImportSvc, bulkExportSvc, app.Hub, app.NotificationRepo)

	workerCount := 1
	if app.Cfg.ConsumerConcurrency > 0 {
		workerCount = app.Cfg.ConsumerConcurrency
	}

	if bulkCancel := bulkConsumer.Start(ctx, workerCount); bulkCancel != nil {
		app.cancelFuncs = append(app.cancelFuncs, bulkCancel)
	}

	alertConsumer := consumers.NewAlertConsumer(db, app.NotificationRepo, app.Hub, app.Cfg)
	alertCancel := alertConsumer.Start(ctx)
	if alertCancel != nil {
		app.cancelFuncs = append(app.cancelFuncs, alertCancel)
	}

	reportingConsumer := consumers.NewReportingConsumer(app.ReportingService, app.JobRepo)
	reportingCancel := reportingConsumer.Start(ctx)
	if reportingCancel != nil {
		app.cancelFuncs = append(app.cancelFuncs, reportingCancel)
	}
}
