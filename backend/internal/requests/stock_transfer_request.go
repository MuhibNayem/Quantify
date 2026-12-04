package requests

type StockTransferRequest struct {
	ProductID        uint    `json:"productId" binding:"required"`
	SourceLocationID uint    `json:"sourceLocationId" binding:"required"`
	DestLocationID   uint    `json:"destLocationId" binding:"required,nefield=SourceLocationID"`
	Quantity         float64 `json:"quantity" binding:"required,gt=0"`
	UnitID           *uint   `json:"unitId,omitempty"`
}
