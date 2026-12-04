package domain_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/pii"
)

func TestUserPIIHooksEncryptAtRestAndDecryptOnRead(t *testing.T) {
	require.NoError(t, pii.Init("domain-pii-test-key"))
	t.Cleanup(func() { _ = pii.Init("") })

	db, err := gorm.Open(sqlite.Open("file:user-pii-test?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&domain.User{}, &domain.Supplier{}))

	user := domain.User{
		Username:    "customer",
		FirstName:   "Ada",
		LastName:    "Lovelace",
		Email:       "Ada@Example.Test",
		PhoneNumber: "+15550100",
		Address:     "1 Analytical Way",
		IsActive:    true,
	}
	require.NoError(t, db.Create(&user).Error)

	var email, phone, first, address string
	require.NoError(t, db.Raw("SELECT email, phone_number, first_name, address FROM users WHERE id = ?", user.ID).
		Row().Scan(&email, &phone, &first, &address))
	for _, value := range []string{email, phone, first, address} {
		assert.True(t, strings.HasPrefix(value, "v1:"), "PII must be ciphertext at rest: %q", value)
	}
	assert.NotContains(t, email, "ada@example")

	var loaded domain.User
	require.NoError(t, db.First(&loaded, user.ID).Error)
	assert.Equal(t, "ada@example.test", loaded.Email)
	assert.Equal(t, "+15550100", loaded.PhoneNumber)
	assert.Equal(t, "Ada", loaded.FirstName)
	assert.Equal(t, "Lovelace", loaded.LastName)
	assert.Equal(t, "1 Analytical Way", loaded.Address)

	supplier := domain.Supplier{
		Name:          "Supplier Co",
		ContactPerson: "Grace Hopper",
		Email:         "grace@example.test",
		Phone:         "+15550200",
		Address:       "2 Compiler Lane",
	}
	require.NoError(t, db.Create(&supplier).Error)
	var supplierEmail string
	require.NoError(t, db.Raw("SELECT email FROM suppliers WHERE id = ?", supplier.ID).Row().Scan(&supplierEmail))
	assert.True(t, strings.HasPrefix(supplierEmail, "v1:"))
	var loadedSupplier domain.Supplier
	require.NoError(t, db.First(&loadedSupplier, supplier.ID).Error)
	assert.Equal(t, "Grace Hopper", loadedSupplier.ContactPerson)
	assert.Equal(t, "grace@example.test", loadedSupplier.Email)
	assert.Equal(t, "Supplier Co", loadedSupplier.GetSearchableContent())
}
