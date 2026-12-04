package consumers

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/handlers"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/websocket"

	"github.com/rabbitmq/amqp091-go"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupAlertConsumerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:alerts-consumer-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&domain.Role{},
		&domain.User{},
		&domain.AlertRoleSubscription{},
		&domain.UserNotificationSubscription{},
	))
	return db
}

func TestLoadSubscribedUsers_FindsByRoleName(t *testing.T) {
	db := setupAlertConsumerTestDB(t)

	managerRole := domain.Role{Name: "Manager"}
	require.NoError(t, db.Create(&managerRole).Error)

	require.NoError(t, db.Create(&domain.User{
		Username:    "alice",
		Email:       "alice@example.com",
		PhoneNumber: "1111111111",
		RoleID:      managerRole.ID,
	}).Error)
	require.NoError(t, db.Create(&domain.User{
		Username:    "bob",
		Email:       "bob@example.com",
		PhoneNumber: "2222222222",
		RoleID:      managerRole.ID,
	}).Error)

	clerkRole := domain.Role{Name: "Clerk"}
	require.NoError(t, db.Create(&clerkRole).Error)
	require.NoError(t, db.Create(&domain.User{
		Username:    "carol",
		Email:       "carol@example.com",
		PhoneNumber: "3333333333",
		RoleID:      clerkRole.ID,
	}).Error)

	require.NoError(t, db.Create(&domain.AlertRoleSubscription{
		AlertType: "LOW_STOCK",
		Role:      "Manager",
	}).Error)

	users, err := loadSubscribedUsers(context.Background(), db, "LOW_STOCK")
	require.NoError(t, err)

	usernames := make([]string, 0, len(users))
	for _, u := range users {
		usernames = append(usernames, u.Username)
	}
	assert.ElementsMatch(t, []string{"alice", "bob"}, usernames,
		"subscribed Managers must be returned (Clerk 'carol' must be excluded)")
}

func TestLoadSubscribedUsers_NoSubscriptionsReturnsNil(t *testing.T) {
	db := setupAlertConsumerTestDB(t)

	users, err := loadSubscribedUsers(context.Background(), db, "UNSUBSCRIBED_TYPE")
	require.NoError(t, err)
	assert.Empty(t, users)
}

func TestLoadSubscribedUsers_ExcludesOptedOutUsers(t *testing.T) {
	db := setupAlertConsumerTestDB(t)

	managerRole := domain.Role{Name: "Manager"}
	require.NoError(t, db.Create(&managerRole).Error)

	alice := domain.User{
		Username:    "alice",
		Email:       "alice@example.com",
		PhoneNumber: "1111111111",
		RoleID:      managerRole.ID,
	}
	require.NoError(t, db.Create(&alice).Error)

	bob := domain.User{
		Username:    "bob",
		Email:       "bob@example.com",
		PhoneNumber: "2222222222",
		RoleID:      managerRole.ID,
	}
	require.NoError(t, db.Create(&bob).Error)

	require.NoError(t, db.Create(&domain.UserNotificationSubscription{
		UserID:  alice.ID,
		Type:    "LOW_STOCK",
		Enabled: false,
	}).Error)

	require.NoError(t, db.Create(&domain.AlertRoleSubscription{
		AlertType: "LOW_STOCK",
		Role:      "Manager",
	}).Error)

	users, err := loadSubscribedUsers(context.Background(), db, "LOW_STOCK")
	require.NoError(t, err)

	usernames := make([]string, 0, len(users))
	for _, u := range users {
		usernames = append(usernames, u.Username)
	}
	assert.ElementsMatch(t, []string{"bob"}, usernames,
		"opted-out 'alice' must be excluded; only 'bob' should remain")
}

type ackRecorder struct{ acked, nacked bool }

func (a *ackRecorder) Ack(uint64, bool) error        { a.acked = true; return nil }
func (a *ackRecorder) Nack(uint64, bool, bool) error { a.nacked = true; return nil }
func (a *ackRecorder) Reject(uint64, bool) error     { a.nacked = true; return nil }

// Regression: users without an email-settings row must still get the in-app
// notification, and it must carry the exact route to the alert.
func TestAlertDeliveryCreatesInAppNotificationWithoutEmailSettings(t *testing.T) {
	db := setupAlertConsumerTestDB(t)
	require.NoError(t, db.AutoMigrate(&domain.Notification{}, &domain.UserNotificationSettings{}))
	role := domain.Role{Name: "Admin"}
	require.NoError(t, db.Create(&role).Error)
	user := domain.User{Username: "owner", Email: "owner@example.com", PhoneNumber: "1", RoleID: role.ID}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&domain.AlertRoleSubscription{AlertType: "LOW_STOCK", Role: "Admin"}).Error)

	c := &AlertConsumer{DB: db, NotificationRepo: repository.NewNotificationRepository(db), Hub: websocket.NewHub(), Cfg: &config.Config{}}
	body, _ := json.Marshal(handlers.AlertTriggeredPayload{
		AlertID: 5, ProductID: 4, SKU: "SUGAR-1KG-01", Type: "LOW_STOCK",
		Message: "Refined Sugar is running low", Route: "/products/SUGAR-1KG-01?alert=5",
	})
	ack := &ackRecorder{}
	done := make(chan struct{})
	go func() { c.processAlertDelivery(amqp091.Delivery{Body: body, Acknowledger: ack}); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("delivery did not finish")
	}

	var notes []domain.Notification
	require.NoError(t, db.Where("user_id = ?", user.ID).Find(&notes).Error)
	require.Len(t, notes, 1)
	assert.Equal(t, "ALERT", notes[0].Type)
	var p map[string]any
	require.NoError(t, json.Unmarshal([]byte(notes[0].Payload), &p))
	assert.Equal(t, "/products/SUGAR-1KG-01?alert=5", p["route"])
	assert.True(t, ack.acked)
}
