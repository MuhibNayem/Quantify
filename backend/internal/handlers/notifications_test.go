package handlers

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"
)

func setupNotificationSubscriptionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupTestDB(t)
	require.NoError(t, db.AutoMigrate(
		&domain.AlertRoleSubscription{},
		&domain.UserNotificationSubscription{},
		&domain.Notification{},
	))

	role := domain.Role{Name: "Manager"}
	require.NoError(t, db.Create(&role).Error)

	user := domain.User{
		Username:    "alice",
		Email:       "alice@example.com",
		PhoneNumber: "1111111111",
		RoleID:      role.ID,
	}
	require.NoError(t, db.Create(&user).Error)

	require.NoError(t, db.Create(&domain.AlertRoleSubscription{
		AlertType: "LOW_STOCK",
		Role:      "Manager",
	}).Error)

	return db
}

func TestListNotifications_RejectsMissingUserContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := &NotificationHandler{}
	r.GET("/users/:id/notifications", h.ListNotifications)

	req := httptest.NewRequest("GET", "/users/1/notifications", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, 401, w.Code, "missing user context must 401, not silently pass")
}

func TestUpdateSubscription_DisablesAlertType(t *testing.T) {
	db := setupNotificationSubscriptionTestDB(t)

	var user domain.User
	require.NoError(t, db.Where("username = ?", "alice").First(&user).Error)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set("user_id", user.ID)
		c.Next()
	})
	h := &NotificationHandler{db: db}
	r.PUT("/users/:id/notifications/subscriptions/:type", h.UpdateSubscription)

	body := `{"enabled": false}`
	req := httptest.NewRequest(
		"PUT",
		fmt.Sprintf("/users/%d/notifications/subscriptions/LOW_STOCK", user.ID),
		strings.NewReader(body),
	)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, 200, w.Code, "PUT must succeed, body=%s", w.Body.String())

	var sub domain.UserNotificationSubscription
	require.NoError(t, db.Where("user_id = ? AND type = ?", user.ID, "LOW_STOCK").First(&sub).Error)
	assert.False(t, sub.Enabled, "subscription must be disabled")
}

func TestUpdateSubscription_RejectsCrossUserWrite(t *testing.T) {
	db := setupNotificationSubscriptionTestDB(t)

	var user domain.User
	require.NoError(t, db.Where("username = ?", "alice").First(&user).Error)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set("user_id", user.ID)
		c.Set("role", "Customer")
		c.Next()
	})
	h := &NotificationHandler{db: db}
	r.PUT("/users/:id/notifications/subscriptions/:type", h.UpdateSubscription)

	body := `{"enabled": false}`
	req := httptest.NewRequest(
		"PUT",
		fmt.Sprintf("/users/%d/notifications/subscriptions/LOW_STOCK", user.ID),
		strings.NewReader(body),
	)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, 200, w.Code, "owner may update own subscription")

	crossReq := httptest.NewRequest(
		"PUT",
		fmt.Sprintf("/users/%d/notifications/subscriptions/LOW_STOCK", user.ID+999),
		strings.NewReader(body),
	)
	crossReq.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, crossReq)

	assert.Equal(t, 403, w2.Code, "non-owner must not update other user's subscription")
}

func TestUpdateSubscription_RejectsUnauthenticated(t *testing.T) {
	db := setupNotificationSubscriptionTestDB(t)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := &NotificationHandler{db: db}
	r.PUT("/users/:id/notifications/subscriptions/:type", h.UpdateSubscription)

	req := httptest.NewRequest("PUT", "/users/1/notifications/subscriptions/LOW_STOCK",
		strings.NewReader(`{"enabled": false}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, 401, w.Code, "no user_id in context must 401")
}

func TestListSubscriptions_ReturnsUserPreferences(t *testing.T) {
	db := setupNotificationSubscriptionTestDB(t)

	var user domain.User
	require.NoError(t, db.Where("username = ?", "alice").First(&user).Error)

	require.NoError(t, db.Create(&domain.UserNotificationSubscription{
		UserID:  user.ID,
		Type:    "LOW_STOCK",
		Enabled: false,
	}).Error)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set("user_id", user.ID)
		c.Next()
	})
	h := &NotificationHandler{db: db}
	r.GET("/users/:id/notifications/subscriptions", h.ListSubscriptions)

	req := httptest.NewRequest(
		"GET",
		fmt.Sprintf("/users/%d/notifications/subscriptions", user.ID),
		nil,
	)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, 200, w.Code)
	assert.Contains(t, w.Body.String(), `"LOW_STOCK"`)
	assert.Contains(t, w.Body.String(), `"enabled":false`)
}

func TestListNotifications_IncludeMetaFilterAndPaginate(t *testing.T) {
	db := setupNotificationSubscriptionTestDB(t)

	var user domain.User
	require.NoError(t, db.Where("username = ?", "alice").First(&user).Error)

	now := time.Now()
	seed := []domain.Notification{
		{
			UserID:      user.ID,
			Type:        "RETURN_REQUESTED",
			Title:       "Return RMA-001",
			Message:     "Customer requested a return",
			IsRead:      false,
			TriggeredAt: now.Add(-1 * time.Hour),
		},
		{
			UserID:      user.ID,
			Type:        "LOW_STOCK",
			Title:       "Low stock for Rice",
			Message:     "Remaining stock is 3 units",
			IsRead:      true,
			TriggeredAt: now.Add(-2 * time.Hour),
		},
		{
			UserID:      user.ID,
			Type:        "RETURN_REQUESTED",
			Title:       "Return RMA-002",
			Message:     "Second return request pending approval",
			IsRead:      false,
			TriggeredAt: now.Add(-3 * time.Hour),
		},
	}
	for i := range seed {
		require.NoError(t, db.Create(&seed[i]).Error)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set("user_id", user.ID)
		c.Next()
	})
	h := NewNotificationHandler(repository.NewNotificationRepository(db))
	r.GET("/users/:id/notifications", h.ListNotifications)

	req := httptest.NewRequest(
		"GET",
		fmt.Sprintf("/users/%d/notifications?includeMeta=true&type=RETURN_REQUESTED&isRead=false&search=RMA&limit=1&offset=0", user.ID),
		nil,
	)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, 200, w.Code, "body=%s", w.Body.String())

	var payload struct {
		Items       []domain.Notification `json:"items"`
		Total       int64                 `json:"total"`
		UnreadCount int64                 `json:"unreadCount"`
		Types       []string              `json:"types"`
		Limit       int                   `json:"limit"`
		Offset      int                   `json:"offset"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	assert.Len(t, payload.Items, 1)
	assert.Equal(t, "Return RMA-001", payload.Items[0].Title)
	assert.Equal(t, int64(2), payload.Total)
	assert.Equal(t, int64(2), payload.UnreadCount)
	assert.ElementsMatch(t, []string{"LOW_STOCK", "RETURN_REQUESTED"}, payload.Types)
	assert.Equal(t, 1, payload.Limit)
	assert.Equal(t, 0, payload.Offset)
}

func TestNotificationLifecycle_UnreadDeleteAndClearRead(t *testing.T) {
	db := setupNotificationSubscriptionTestDB(t)

	var user domain.User
	require.NoError(t, db.Where("username = ?", "alice").First(&user).Error)

	n1 := domain.Notification{UserID: user.ID, Type: "SYSTEM", Title: "One", Message: "First", TriggeredAt: time.Now()}
	n2 := domain.Notification{UserID: user.ID, Type: "ALERT", Title: "Two", Message: "Second", TriggeredAt: time.Now()}
	require.NoError(t, db.Create(&n1).Error)
	require.NoError(t, db.Create(&n2).Error)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set("user_id", user.ID)
		c.Next()
	})
	h := NewNotificationHandler(repository.NewNotificationRepository(db))
	r.PATCH("/users/:id/notifications/:notificationId/read", h.MarkNotificationAsRead)
	r.PATCH("/users/:id/notifications/:notificationId/unread", h.MarkNotificationAsUnread)
	r.DELETE("/users/:id/notifications/read", h.DeleteReadNotifications)
	r.DELETE("/users/:id/notifications/:notificationId", h.DeleteNotification)

	// Mark n1 read, then verify DB and mark back unread
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("PATCH", fmt.Sprintf("/users/%d/notifications/%d/read", user.ID, n1.ID), nil))
	require.Equal(t, 200, w.Code)

	var check domain.Notification
	require.NoError(t, db.First(&check, n1.ID).Error)
	assert.True(t, check.IsRead)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("PATCH", fmt.Sprintf("/users/%d/notifications/%d/unread", user.ID, n1.ID), nil))
	require.Equal(t, 200, w.Code)
	require.NoError(t, db.First(&check, n1.ID).Error)
	assert.False(t, check.IsRead)

	// Mark n2 read and clear read notifications
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("PATCH", fmt.Sprintf("/users/%d/notifications/%d/read", user.ID, n2.ID), nil))
	require.Equal(t, 200, w.Code)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("DELETE", fmt.Sprintf("/users/%d/notifications/read", user.ID), nil))
	require.Equal(t, 200, w.Code)
	assert.Contains(t, w.Body.String(), `"deleted":1`)

	// Delete remaining n1
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("DELETE", fmt.Sprintf("/users/%d/notifications/%d", user.ID, n1.ID), nil))
	require.Equal(t, 200, w.Code)

	// Cross-user delete must return 403
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("DELETE", fmt.Sprintf("/users/%d/notifications/%d", user.ID+99, n1.ID), nil))
	assert.Equal(t, 403, w.Code)
}

func TestSubCategories_EmptyCategoryAndGetByID(t *testing.T) {
	db := setupTestDB(t)
	require.NoError(t, db.AutoMigrate(&domain.Category{}, &domain.SubCategory{}))

	catWithSub := domain.Category{Name: "Electronics"}
	emptyCat := domain.Category{Name: "EmptyCategory"}
	require.NoError(t, db.Create(&catWithSub).Error)
	require.NoError(t, db.Create(&emptyCat).Error)

	sub := domain.SubCategory{Name: "Cables", CategoryID: catWithSub.ID}
	require.NoError(t, db.Create(&sub).Error)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCategoryHandler(repository.NewCategoryRepository(db), db)
	r.GET("/categories/:categoryId/sub-categories", h.ListSubCategories)
	r.GET("/sub-categories/:id", h.GetSubCategory)

	// Empty category returns 200 [] (never null or error)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/categories/%d/sub-categories", emptyCat.ID), nil))
	require.Equal(t, 200, w.Code)
	assert.Equal(t, "[]", strings.TrimSpace(w.Body.String()))

	// Category 0 returns 200 []
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/categories/0/sub-categories", nil))
	require.Equal(t, 200, w.Code)
	assert.Equal(t, "[]", strings.TrimSpace(w.Body.String()))

	// GetSubCategory preloads parent Category
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/sub-categories/%d", sub.ID), nil))
	require.Equal(t, 200, w.Code, "body=%s", w.Body.String())
	var fetched domain.SubCategory
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &fetched))
	assert.Equal(t, "Cables", fetched.Name)
	assert.Equal(t, "Electronics", fetched.Category.Name)
}
