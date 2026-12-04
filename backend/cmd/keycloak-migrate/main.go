package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/identitymigration"
	"inventory/backend/internal/keycloak"
	"inventory/backend/internal/pii"
)

type appResetRequester struct {
	baseURL string
	delay   time.Duration
	client  *http.Client
}

func (r *appResetRequester) RequestReset(ctx context.Context, email string) error {
	if r.delay > 0 {
		time.Sleep(r.delay)
	}
	body, err := json.Marshal(map[string]string{"email": email})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(r.baseURL, "/")+"/auth/forgot-password", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("app reset request returned %s", resp.Status)
	}
	return nil
}

func main() {
	dsn := flag.String("dsn", os.Getenv("DATABASE_URL"), "Postgres DSN")
	keycloakURL := flag.String("keycloak-url", os.Getenv("KEYCLOAK_URL"), "Keycloak base URL")
	realm := flag.String("realm", envOr("KEYCLOAK_REALM", "quantify"), "Keycloak realm")
	clientID := flag.String("client-id", envOr("KEYCLOAK_PROVISIONER_CLIENT_ID", "quantify-provisioner"), "provisioner client ID")
	clientSecret := flag.String("client-secret", os.Getenv("KEYCLOAK_PROVISIONER_CLIENT_SECRET"), "provisioner client secret")
	report := flag.String("report", "keycloak-migration-report.csv", "CSV report path")
	appAPIURL := flag.String("app-api-url", envOr("APP_API_URL", "http://localhost:8080/api/v1"), "app-owned auth API base URL")
	resetDelay := flag.Duration("reset-delay", 7*time.Second, "delay between reset requests to respect the public auth rate limit")
	dryRun := flag.Bool("dry-run", false, "plan without writing to Keycloak or the database")
	sendAppResets := flag.Bool("send-app-resets", false, "request app-owned password-reset emails for active users")
	requireComplete := flag.Bool("require-complete", false, "fail when an active user is still unmigrated or a reset request failed")
	flag.Parse()

	if *dsn == "" {
		*dsn = fmt.Sprintf(
			"postgres://%s:%s@%s:%s/%s?sslmode=disable",
			os.Getenv("DB_USER"),
			os.Getenv("DB_PASSWORD"),
			os.Getenv("DB_HOST"),
			os.Getenv("DB_PORT"),
			os.Getenv("DB_NAME"),
		)
	}
	if *keycloakURL == "" || *clientSecret == "" {
		fmt.Fprintln(os.Stderr, "KEYCLOAK_URL and KEYCLOAK_PROVISIONER_CLIENT_SECRET are required")
		os.Exit(2)
	}
	piiKey := os.Getenv("PII_ENCRYPTION_KEY")
	if piiKey == "" {
		piiKey = os.Getenv("SESSION_SECRET")
	}
	if err := pii.Init(piiKey); err != nil {
		fmt.Fprintf(os.Stderr, "initialize PII encryption: %v\n", err)
		os.Exit(2)
	}
	if *sendAppResets && strings.TrimSpace(*appAPIURL) == "" {
		fmt.Fprintln(os.Stderr, "APP_API_URL or -app-api-url is required with -send-app-resets")
		os.Exit(2)
	}

	db, err := gorm.Open(postgres.Open(*dsn), &gorm.Config{})
	if err != nil {
		fmt.Fprintf(os.Stderr, "open database: %v\n", err)
		os.Exit(1)
	}
	if !db.Migrator().HasColumn(&domain.User{}, "email_verified") {
		fmt.Fprintln(os.Stderr, "database is missing the Phase 3 cutover fields; run migrations first")
		os.Exit(2)
	}

	client := keycloak.NewClient(keycloak.Config{
		BaseURL:                 *keycloakURL,
		Realm:                   *realm,
		ProvisionerClientID:     *clientID,
		ProvisionerClientSecret: *clientSecret,
		Timeout:                 30 * time.Second,
	})
	migrator := identitymigration.New(db, client)
	if *sendAppResets {
		migrator.WithResetRequester(&appResetRequester{
			baseURL: *appAPIURL,
			delay:   *resetDelay,
			client:  &http.Client{Timeout: 30 * time.Second},
		})
	}
	summary, records, err := migrator.Run(context.Background(), identitymigration.Options{
		DryRun:        *dryRun,
		ReportPath:    *report,
		SendAppResets: *sendAppResets,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "migration failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("scanned=%d created=%d would_create=%d linked=%d would_link=%d already_linked=%d\n",
		summary.Scanned, summary.Created, summary.WouldCreate, summary.Linked, summary.WouldLink, summary.AlreadyLinked)
	fmt.Printf("missing_email=%d invalid_email=%d duplicate_email=%d unsupported_role=%d identity_conflict=%d failed=%d\n",
		summary.MissingEmail, summary.InvalidEmail, summary.DuplicateEmail, summary.UnsupportedRole, summary.IdentityConflict, summary.Failed)
	fmt.Printf("skipped_ai=%d reset_requests=%d reset_failures=%d active_incomplete=%d report=%s records=%d\n",
		summary.SkippedAI, summary.ResetRequests, summary.ResetFailures, summary.ActiveIncomplete, *report, len(records))
	if *dryRun {
		fmt.Println("dry_run=true")
	}
	if *requireComplete && !*dryRun && summary.ActiveIncomplete > 0 {
		fmt.Fprintf(os.Stderr, "%d active users remain without a Keycloak subject\n", summary.ActiveIncomplete)
		os.Exit(2)
	}
	if *requireComplete && !*dryRun && *sendAppResets && summary.ResetFailures > 0 {
		fmt.Fprintf(os.Stderr, "%d app-owned reset requests failed\n", summary.ResetFailures)
		os.Exit(2)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
