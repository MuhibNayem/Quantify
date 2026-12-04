package migrations

import (
	"fmt"

	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/pii"
	"inventory/backend/internal/repository"
)

// BackfillPII encrypts legacy plaintext user/customer fields exactly once.
// Encrypted values carry the v1: prefix, so subsequent startup passes select
// no rows.
func BackfillPII(db *gorm.DB) error {
	if !pii.Enabled() {
		return nil
	}
	var users []domain.User
	err := db.Unscoped().Where(
		`(email <> '' AND email NOT LIKE 'v1:%')
		 OR (phone_number <> '' AND phone_number NOT LIKE 'v1:%')
		 OR (first_name <> '' AND first_name NOT LIKE 'v1:%')
		 OR (last_name <> '' AND last_name NOT LIKE 'v1:%')
		 OR (address <> '' AND address NOT LIKE 'v1:%')`,
	).Find(&users).Error
	if err != nil {
		return fmt.Errorf("select legacy PII rows: %w", err)
	}
	for i := range users {
		if err := db.Save(&users[i]).Error; err != nil {
			return fmt.Errorf("encrypt PII for user %d: %w", users[i].ID, err)
		}
	}

	var suppliers []domain.Supplier
	err = db.Unscoped().Where(
		`(contact_person <> '' AND contact_person NOT LIKE 'v1:%')
		 OR (email <> '' AND email NOT LIKE 'v1:%')
		 OR (phone <> '' AND phone NOT LIKE 'v1:%')
		 OR (address <> '' AND address NOT LIKE 'v1:%')`,
	).Find(&suppliers).Error
	if err != nil {
		return fmt.Errorf("select legacy supplier PII rows: %w", err)
	}
	for i := range suppliers {
		if err := db.Save(&suppliers[i]).Error; err != nil {
			return fmt.Errorf("encrypt PII for supplier %d: %w", suppliers[i].ID, err)
		}
	}

	var settings []domain.UserNotificationSettings
	err = db.Unscoped().Where(
		`(email_address <> '' AND email_address NOT LIKE 'v1:%')
		 OR (phone_number <> '' AND phone_number NOT LIKE 'v1:%')`,
	).Find(&settings).Error
	if err != nil {
		return fmt.Errorf("select legacy notification PII rows: %w", err)
	}
	for i := range settings {
		if err := db.Save(&settings[i]).Error; err != nil {
			return fmt.Errorf("encrypt PII for notification settings %d: %w", settings[i].ID, err)
		}
	}
	return reindexNonPII(db)
}

// reindexNonPII removes the legacy PII-bearing documents and rebuilds the
// user/supplier search entries from the new non-PII searchable content.
func reindexNonPII(db *gorm.DB) error {
	if err := db.Exec("DELETE FROM global_search_entries WHERE entity_type IN ('user', 'supplier')").Error; err != nil {
		return fmt.Errorf("clear PII search entries: %w", err)
	}
	var users []domain.User
	if err := db.Find(&users).Error; err != nil {
		return fmt.Errorf("load users for search reindex: %w", err)
	}
	for i := range users {
		if err := repository.UpdateSearchIndex(db, &users[i]); err != nil {
			return fmt.Errorf("reindex user %d: %w", users[i].ID, err)
		}
	}
	var suppliers []domain.Supplier
	if err := db.Find(&suppliers).Error; err != nil {
		return fmt.Errorf("load suppliers for search reindex: %w", err)
	}
	for i := range suppliers {
		if err := repository.UpdateSearchIndex(db, &suppliers[i]); err != nil {
			return fmt.Errorf("reindex supplier %d: %w", suppliers[i].ID, err)
		}
	}
	return nil
}
