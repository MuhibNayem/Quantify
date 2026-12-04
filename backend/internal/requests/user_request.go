package requests

// UserUpdateRequest represents the request body for updating user information.
type UserUpdateRequest struct {
	Username    string `json:"username,omitempty" binding:"omitempty,min=3,max=50"`
	Role        string `json:"role,omitempty" binding:"omitempty"`
	FirstName   string `json:"firstName,omitempty"`
	LastName    string `json:"lastName,omitempty"`
	Email       string `json:"email,omitempty" binding:"omitempty,email"`
	PhoneNumber string `json:"phoneNumber,omitempty"`
	Address     string `json:"address,omitempty"`
}

// CreateCustomerRequest represents the request body for creating a new customer.
type CreateCustomerRequest struct {
	Username    string `json:"username" binding:"required,min=3,max=50"`
	FirstName   string `json:"firstName" binding:"required"`
	LastName    string `json:"lastName" binding:"required"`
	Email       string `json:"email" binding:"required,email"`
	PhoneNumber string `json:"phoneNumber" binding:"required"`
}

// UpdateCustomerRequest represents the request body for updating a customer.
type UpdateCustomerRequest struct {
	FirstName   string `json:"firstName,omitempty"`
	LastName    string `json:"lastName,omitempty"`
	Email       string `json:"email,omitempty"`
	PhoneNumber string `json:"phoneNumber,omitempty"`
}
