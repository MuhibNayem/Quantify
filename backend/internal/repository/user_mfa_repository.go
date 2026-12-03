package repository

import (
	"errors"

	"gorm.io/gorm"

	"inventory/backend/internal/domain"
)

type userMFARepository struct {
	db *gorm.DB
}

func NewUserMFARepository(db *gorm.DB) UserMFARepository {
	return &userMFARepository{db: db}
}

func (r *userMFARepository) GetByUserID(userID uint) (*domain.UserMFA, error) {
	var mfa domain.UserMFA
	err := r.db.Where("user_id = ?", userID).First(&mfa).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &mfa, nil
}

func (r *userMFARepository) Save(mfa *domain.UserMFA) error {
	if mfa == nil || mfa.UserID == 0 {
		return errors.New("user MFA record requires a user")
	}
	var existing domain.UserMFA
	err := r.db.Where("user_id = ?", mfa.UserID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return r.db.Create(mfa).Error
	}
	if err != nil {
		return err
	}
	mfa.ID = existing.ID
	mfa.CreatedAt = existing.CreatedAt
	return r.db.Save(mfa).Error
}

func (r *userMFARepository) DeleteByUserID(userID uint) error {
	return r.db.Where("user_id = ?", userID).Delete(&domain.UserMFA{}).Error
}
