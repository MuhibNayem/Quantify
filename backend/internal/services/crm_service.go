package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"inventory/backend/internal/aiclient"
	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/requests"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

type CRMService interface {
	CreateLoyaltyAccount(userID uint) (*domain.LoyaltyAccount, error)
	AddLoyaltyPoints(userID uint, points int) (*domain.LoyaltyAccount, error)
	RedeemLoyaltyPoints(userID uint, points int) (*domain.LoyaltyAccount, error)
	GetLoyaltyAccount(userID uint) (*domain.LoyaltyAccount, error)
	GetCustomerByUsername(username string) (*domain.User, error)
	GetCustomerByEmail(email string) (*domain.User, error)
	GetCustomerByID(userID uint) (*domain.User, error)
	GetCustomerByPhone(phone string) (*domain.User, error)
	CreateCustomer(ctx context.Context, req *requests.CreateCustomerRequest) (*domain.User, error)
	UpdateCustomer(userID uint, req *requests.UpdateCustomerRequest) (*domain.User, error)
	DeleteCustomer(ctx context.Context, userID uint) error
	ListCustomers(page, limit int, search string) ([]domain.User, int64, error)
	GetChurnRisk(customerID uint) (*domain.ChurnRisk, error)
}

type crmService struct {
	repo     repository.CRMRepository
	db       *gorm.DB
	settings SettingsService
	cfg      *config.Config
	identity *IdentityService
}

func NewCRMService(repo repository.CRMRepository, db *gorm.DB, settings SettingsService, cfg *config.Config, identity *IdentityService) CRMService {
	return &crmService{
		repo:     repo,
		db:       db,
		settings: settings,
		cfg:      cfg,
		identity: identity,
	}
}

func (s *crmService) CreateCustomer(ctx context.Context, req *requests.CreateCustomerRequest) (*domain.User, error) {
	if s.identity == nil {
		return nil, fmt.Errorf("identity service unavailable")
	}
	user, err := s.identity.StartVerifiedRegistration(ctx, CreateIdentityInput{
		Username:    req.Username,
		Email:       req.Email,
		FirstName:   req.FirstName,
		LastName:    req.LastName,
		PhoneNumber: req.PhoneNumber,
		Role:        "Customer",
		Active:      false,
	}, strings.TrimRight(s.cfg.AppPublicURL, "/")+"/login?verified=1")
	if err != nil {
		return nil, err
	}
	account := &domain.LoyaltyAccount{UserID: user.ID}
	if err := s.db.Create(account).Error; err != nil {
		_ = s.identity.DeleteManagedUser(ctx, user)
		return nil, err
	}
	return user, nil
}

func (s *crmService) UpdateCustomer(userID uint, req *requests.UpdateCustomerRequest) (*domain.User, error) {
	user, err := s.repo.GetUserByID(userID)
	if err != nil {
		return nil, err
	}

	if req.FirstName != "" {
		user.FirstName = req.FirstName
	}
	if req.LastName != "" {
		user.LastName = req.LastName
	}
	if req.Email != "" {
		user.Email = req.Email
	}
	if req.PhoneNumber != "" {
		user.PhoneNumber = req.PhoneNumber
	}

	if err := s.repo.UpdateUser(user); err != nil {
		return nil, err
	}
	return user, nil
}

func (s *crmService) DeleteCustomer(ctx context.Context, userID uint) error {
	user, err := s.repo.GetUserByID(userID)
	if err != nil {
		return err
	}
	if s.identity != nil {
		return s.identity.DeleteManagedUser(ctx, user)
	}
	return s.repo.DeleteUser(userID)
}

func (s *crmService) CreateLoyaltyAccount(userID uint) (*domain.LoyaltyAccount, error) {
	account := &domain.LoyaltyAccount{
		UserID: userID,
	}
	if err := s.repo.CreateLoyaltyAccount(account); err != nil {
		return nil, err
	}
	return account, nil
}

// calculateTier determines the loyalty tier based on points (bidirectional)
func (s *crmService) calculateTier(points int) string {
	silverThreshold := 500
	goldThreshold := 2500
	platinumThreshold := 10000

	if val, err := s.settings.GetSetting("loyalty_tier_silver"); err == nil {
		if v, err := strconv.Atoi(val); err == nil {
			silverThreshold = v
		}
	}
	if val, err := s.settings.GetSetting("loyalty_tier_gold"); err == nil {
		if v, err := strconv.Atoi(val); err == nil {
			goldThreshold = v
		}
	}
	if val, err := s.settings.GetSetting("loyalty_tier_platinum"); err == nil {
		if v, err := strconv.Atoi(val); err == nil {
			platinumThreshold = v
		}
	}

	if points >= platinumThreshold {
		return "Platinum"
	} else if points >= goldThreshold {
		return "Gold"
	} else if points >= silverThreshold {
		return "Silver"
	}
	return "Bronze"
}

func (s *crmService) AddLoyaltyPoints(userID uint, points int) (*domain.LoyaltyAccount, error) {
	// Use atomic operation to prevent race conditions
	if err := s.repo.AddLoyaltyPointsAtomic(userID, points); err != nil {
		return nil, err
	}

	// Fetch updated account
	account, err := s.repo.GetLoyaltyAccountByUserID(userID)
	if err != nil {
		return nil, err
	}

	// Update tier based on new balance
	newTier := s.calculateTier(account.Points)
	if account.Tier != newTier {
		account.Tier = newTier
		if err := s.repo.UpdateLoyaltyAccount(account); err != nil {
			return nil, err
		}
	}

	return account, nil
}

func (s *crmService) RedeemLoyaltyPoints(userID uint, points int) (*domain.LoyaltyAccount, error) {
	// First check if user has enough points
	account, err := s.repo.GetLoyaltyAccountByUserID(userID)
	if err != nil {
		return nil, err
	}

	if account.Points < points {
		return nil, fmt.Errorf("not enough points to redeem")
	}

	// Use atomic operation to prevent race conditions
	if err := s.repo.AddLoyaltyPointsAtomic(userID, -points); err != nil {
		return nil, err
	}

	// Fetch updated account
	account, err = s.repo.GetLoyaltyAccountByUserID(userID)
	if err != nil {
		return nil, err
	}

	// Update tier based on new balance (supports downgrades)
	newTier := s.calculateTier(account.Points)
	if account.Tier != newTier {
		account.Tier = newTier
		if err := s.repo.UpdateLoyaltyAccount(account); err != nil {
			return nil, err
		}
	}

	return account, nil
}

func (s *crmService) GetLoyaltyAccount(userID uint) (*domain.LoyaltyAccount, error) {
	return s.repo.GetLoyaltyAccountByUserID(userID)
}

func (s *crmService) GetCustomerByUsername(username string) (*domain.User, error) {
	return s.repo.GetUserByUsername(username)
}

func (s *crmService) GetCustomerByEmail(email string) (*domain.User, error) {
	return s.repo.GetUserByEmail(email)
}

func (s *crmService) GetCustomerByID(userID uint) (*domain.User, error) {
	return s.repo.GetUserByID(userID)
}

func (s *crmService) GetCustomerByPhone(phone string) (*domain.User, error) {
	return s.repo.GetUserByPhone(phone)
}

func (s *crmService) ListCustomers(page, limit int, search string) ([]domain.User, int64, error) {
	return s.repo.ListCustomers(page, limit, search)
}

func computeHeuristicChurnRisk(orders []domain.Order, reason string) *domain.ChurnRisk {
	if len(orders) == 0 {
		return &domain.ChurnRisk{
			ChurnRiskScore:    0.35,
			RiskLevel:         "Medium",
			PrimaryFactors:    []string{"No recorded purchase history yet", reason},
			RetentionStrategy: "Offer a welcome discount or loyalty bonus on their first purchase.",
			SuggestedDiscount: 5,
		}
	}

	var totalSpend float64
	for _, o := range orders {
		totalSpend += o.TotalAmount
	}
	daysSinceLast := time.Since(orders[0].CreatedAt).Hours() / 24.0
	score := 0.2
	riskLevel := "Low"
	suggestedDiscount := 0
	strategy := "Maintain engagement with loyalty rewards and new arrival updates."
	factors := []string{
		fmt.Sprintf("%d order(s) totaling %.2f", len(orders), totalSpend),
		fmt.Sprintf("Last order %.0f day(s) ago", daysSinceLast),
	}

	if daysSinceLast > 60 {
		score = 0.82
		riskLevel = "High"
		suggestedDiscount = 15
		strategy = "Send a win-back offer with a 15% limited-time voucher."
	} else if daysSinceLast > 30 || len(orders) == 1 {
		score = 0.48
		riskLevel = "Medium"
		suggestedDiscount = 10
		strategy = "Send a repeat-visit reminder with a 10% loyalty perk."
	}

	return &domain.ChurnRisk{
		ChurnRiskScore:    score,
		RiskLevel:         riskLevel,
		PrimaryFactors:    factors,
		RetentionStrategy: strategy,
		SuggestedDiscount: suggestedDiscount,
	}
}

func (s *crmService) GetChurnRisk(customerID uint) (*domain.ChurnRisk, error) {
	// 1. Fetch Customer Data
	customer, err := s.repo.GetUserByID(customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch customer: %w", err)
	}

	// 2. Fetch Purchase History (Last 5 orders for this customer)
	type OrderHistory struct {
		Date     string  `json:"date"`
		Total    float64 `json:"total"`
		Items    int     `json:"items"`
		Discount float64 `json:"discount"`
	}
	var orders []domain.Order
	if err := s.db.Preload("OrderItems").Where("customer_id = ?", customerID).Order("created_at desc").Limit(5).Find(&orders).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch orders: %w", err)
	}

	purchaseHistory := make([]OrderHistory, 0, len(orders))
	for _, order := range orders {
		purchaseHistory = append(purchaseHistory, OrderHistory{
			Date:     order.CreatedAt.Format("2006-01-02"),
			Total:    order.TotalAmount,
			Items:    len(order.OrderItems),
			Discount: order.DiscountAmount,
		})
	}

	// 3. Prepare Payload
	payload := map[string]interface{}{
		"customer_data": map[string]interface{}{
			"id":         customer.ID,
			"name":       strings.TrimSpace(customer.FirstName + " " + customer.LastName),
			"email":      customer.Email,
			"created_at": customer.CreatedAt.Format("2006-01-02"),
		},
		"purchase_history": purchaseHistory,
	}

	// 4. Call AI Service (with deterministic RFM fallback when AI service is unavailable)
	if s.cfg == nil || s.cfg.AIServiceURL == "" {
		return computeHeuristicChurnRisk(orders, "Heuristic RFM model (AI service unconfigured)"), nil
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %w", err)
	}

	// LLM analysis typically takes 5-40s; the AI service itself falls back
	// to a heuristic when its provider fails.
	ai := aiclient.New(s.cfg.AIServiceURL, s.cfg.AIServiceKey, 60*time.Second)
	resp, err := ai.Do(context.Background(), http.MethodPost, "/predict-churn", bytes.NewBuffer(jsonData))
	if err != nil {
		return computeHeuristicChurnRisk(orders, "Heuristic RFM fallback (AI service unreachable)"), nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return computeHeuristicChurnRisk(orders, fmt.Sprintf("Heuristic RFM fallback (AI status %d)", resp.StatusCode)), nil
	}

	var result domain.ChurnRisk
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return computeHeuristicChurnRisk(orders, "Heuristic RFM fallback (invalid AI response)"), nil
	}

	return &result, nil
}
