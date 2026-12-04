package services

import (
	"fmt"

	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/units"
)

var autoCompatibleDimensions = map[string]bool{
	"length": true,
	"mass":   true,
	"volume": true,
	"area":   true,
}

// ResolveProductUnit resolves the effective ProductUnit (factor, pricing, and
// dimension compatibility) for (product, unitID) across POS checkout, pricing
// quotes, purchase orders, stock receipts, stock adjustments, and transfers.
//
// Resolution order:
//  1. Active explicit ProductUnit row for (product.ID, unitID).
//  2. Product's own BaseUnitID (factor = 1, derived from product base pricing).
//  3. Automatic physical-dimension conversion when unitID shares the same
//     non-packaging dimension as product.BaseUnitID (e.g. mm/cm/ft for a meter
//     wire, or g/lb for a kg item).
func ResolveProductUnit(tx *gorm.DB, product domain.Product, unitID uint) (domain.ProductUnit, error) {
	var pu domain.ProductUnit
	if err := tx.Preload("Unit.Dimension").
		Where("product_id = ? AND unit_id = ? AND is_active = ?", product.ID, unitID, true).
		First(&pu).Error; err == nil {
		// Packaging units map to any physical base dimension via ProductUnit.Factor;
		// physical units must share the product's base dimension.
		if product.BaseUnitID != nil && pu.Unit.Dimension.Code != domain.UnitDimensionPackaging {
			var baseUnit domain.Unit
			if err := tx.First(&baseUnit, *product.BaseUnitID).Error; err == nil {
				if pu.Unit.DimensionID != baseUnit.DimensionID {
					return pu, fmt.Errorf("unit %q is incompatible with product %q (different dimension)", pu.Unit.Name, product.Name)
				}
			}
		}
		if pu.Factor <= 0 {
			pu.Factor = 1
		}
		return pu, nil
	}

	if product.BaseUnitID != nil && *product.BaseUnitID == unitID {
		var baseUnit domain.Unit
		if err := tx.Preload("Dimension").First(&baseUnit, unitID).Error; err != nil {
			return pu, fmt.Errorf("base unit %d not found for product %q", unitID, product.Name)
		}
		return domain.ProductUnit{
			ProductID:     product.ID,
			UnitID:        baseUnit.ID,
			Unit:          baseUnit,
			Factor:        1,
			Price:         product.SellingPrice,
			PurchasePrice: product.PurchasePrice,
			IsActive:      true,
			Derived:       true,
		}, nil
	}

	if product.BaseUnitID != nil {
		var baseUnit, targetUnit domain.Unit
		if err := tx.Preload("Dimension").First(&baseUnit, *product.BaseUnitID).Error; err == nil {
			if err := tx.Preload("Dimension").First(&targetUnit, unitID).Error; err == nil {
				if targetUnit.Dimension.Code != domain.UnitDimensionPackaging {
					if targetUnit.DimensionID != baseUnit.DimensionID {
						return pu, fmt.Errorf("unit %q is incompatible with product %q (different dimension)", targetUnit.Name, product.Name)
					}
					if baseUnit.Factor > 0 && targetUnit.Factor > 0 {
						factorDec := units.Dec(targetUnit.Factor).Div(units.Dec(baseUnit.Factor)).Round(6)
						if factorDec.IsPositive() {
							return domain.ProductUnit{
								ProductID: product.ID,
								UnitID:    targetUnit.ID,
								Unit:      targetUnit,
								Factor:    factorDec.InexactFloat64(),
								IsActive:  true,
								Derived:   true,
							}, nil
						}
					}
				}
			}
		}
	}

	return pu, fmt.Errorf("product %q is not sold in unit %d", product.Name, unitID)
}

// ListCompatibleProductUnits returns all active configured ProductUnits for a
// product plus auto-derived same-dimension physical units (e.g. mm, cm, ft for
// a meter-stocked wire) so transactional pickers can transact seamlessly across
// both packaging containers and physical subunits.
func ListCompatibleProductUnits(tx *gorm.DB, product domain.Product) ([]domain.ProductUnit, error) {
	var configured []domain.ProductUnit
	if err := tx.Preload("Unit.Dimension").
		Where("product_id = ? AND is_active = ?", product.ID, true).
		Order("factor DESC, id ASC").
		Find(&configured).Error; err != nil {
		return nil, err
	}

	seen := make(map[uint]struct{}, len(configured)+1)
	for _, pu := range configured {
		seen[pu.UnitID] = struct{}{}
	}
	if product.BaseUnitID == nil {
		return configured, nil
	}
	seen[*product.BaseUnitID] = struct{}{}

	var baseUnit domain.Unit
	if err := tx.Preload("Dimension").First(&baseUnit, *product.BaseUnitID).Error; err != nil {
		return configured, nil
	}
	if !autoCompatibleDimensions[baseUnit.Dimension.Code] || baseUnit.Factor <= 0 {
		return configured, nil
	}

	var siblings []domain.Unit
	if err := tx.Preload("Dimension").
		Where("dimension_id = ?", baseUnit.DimensionID).
		Order("factor DESC, code ASC").
		Find(&siblings).Error; err != nil {
		return configured, nil
	}

	result := make([]domain.ProductUnit, 0, len(configured)+len(siblings))
	result = append(result, configured...)
	for _, u := range siblings {
		if _, exists := seen[u.ID]; exists || u.Factor <= 0 {
			continue
		}
		factorDec := units.Dec(u.Factor).Div(units.Dec(baseUnit.Factor)).Round(6)
		if !factorDec.IsPositive() {
			continue
		}
		result = append(result, domain.ProductUnit{
			ProductID: product.ID,
			UnitID:    u.ID,
			Unit:      u,
			Factor:    factorDec.InexactFloat64(),
			IsActive:  true,
			Derived:   true,
		})
	}
	return result, nil
}

// resolveProductUnit preserves internal SalesService ergonomics while routing
// through the unified ResolveProductUnit engine.
func (s *SalesService) resolveProductUnit(tx *gorm.DB, product domain.Product, unitID uint) (domain.ProductUnit, error) {
	return ResolveProductUnit(tx, product, unitID)
}
