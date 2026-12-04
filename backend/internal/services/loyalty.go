package services

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/units"
)

func (s *SalesService) handleLoyalty(tx *gorm.DB, customerID *uint, pointsToRedeem int, totalAmount decimal.Decimal, redemptionRate, earningRate decimal.Decimal) (decimal.Decimal, int, error) {
	if customerID == nil || *customerID == 0 {
		if pointsToRedeem > 0 {
			return decimal.Zero, 0, fmt.Errorf("cannot redeem points without a customer selected")
		}
		return decimal.Zero, 0, nil
	}

	var loyalty domain.LoyaltyAccount
	result := tx.Where("user_id = ?", *customerID).First(&loyalty)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			loyalty = domain.LoyaltyAccount{
				UserID: *customerID,
				Points: 0,
				Tier:   "Bronze",
			}
			if err := tx.Create(&loyalty).Error; err != nil {
				return decimal.Zero, 0, fmt.Errorf("failed to create loyalty account: %w", err)
			}
		} else {
			return decimal.Zero, 0, fmt.Errorf("failed to fetch loyalty account: %w", result.Error)
		}
	}

	discountAmount := decimal.Zero
	pointsRedeemed := 0

	if pointsToRedeem > 0 {
		if loyalty.Points < pointsToRedeem {
			return decimal.Zero, 0, fmt.Errorf("insufficient loyalty points (Available: %d, Requested: %d)", loyalty.Points, pointsToRedeem)
		}

		if redemptionRate.IsNegative() {
			redemptionRate = decimal.New(1, -2) // 0.01
		}

		discountAmount = units.RoundMoney(decimal.NewFromInt(int64(pointsToRedeem)).Mul(redemptionRate))
		if discountAmount.GreaterThan(totalAmount) {
			return decimal.Zero, 0, fmt.Errorf("loyalty discount amount (%s) exceeds order total (%s)", discountAmount.StringFixed(2), totalAmount.StringFixed(2))
		}

		loyalty.Points -= pointsToRedeem
		pointsRedeemed = pointsToRedeem
	}

	if raw := strings.TrimSpace(getSetting(context.Background(), tx, "loyalty.earning_rate", "")); raw != "" {
		if v, err := decimal.NewFromString(raw); err == nil && !v.IsNegative() {
			earningRate = v
		}
	}
	if earningRate.IsZero() {
		earningRate = decimal.New(1, -2) // 0.01 default
	}

	netAmount := totalAmount.Sub(discountAmount)
	if netAmount.IsNegative() {
		netAmount = decimal.Zero
	}

	pointsEarned := int(netAmount.Mul(earningRate).IntPart())
	loyalty.Points += pointsEarned

	s.updateLoyaltyTier(tx, &loyalty)

	if err := tx.Save(&loyalty).Error; err != nil {
		return decimal.Zero, 0, fmt.Errorf("failed to update loyalty points: %w", err)
	}

	return discountAmount, pointsRedeemed, nil
}

func (s *SalesService) updateLoyaltyTier(tx *gorm.DB, loyalty *domain.LoyaltyAccount) {
	silverThreshold, _ := strconv.Atoi(getSetting(context.Background(), tx, "loyalty.tier_silver", "500"))
	goldThreshold, _ := strconv.Atoi(getSetting(context.Background(), tx, "loyalty.tier_gold", "2500"))
	platinumThreshold, _ := strconv.Atoi(getSetting(context.Background(), tx, "loyalty.tier_platinum", "10000"))

	if loyalty.Points >= platinumThreshold {
		loyalty.Tier = "Platinum"
	} else if loyalty.Points >= goldThreshold {
		loyalty.Tier = "Gold"
	} else if loyalty.Points >= silverThreshold {
		loyalty.Tier = "Silver"
	}
}

func getSetting(ctx context.Context, tx *gorm.DB, key, def string) string {
	var value string
	if err := tx.WithContext(ctx).Model(&domain.SystemSetting{}).Where("key = ?", key).Pluck("value", &value).Error; err != nil || value == "" {
		return def
	}
	return value
}
