package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/services"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// PeriodicReportHandler serves stored scheduled reports and "send now".
type PeriodicReportHandler struct {
	db  *gorm.DB
	svc *services.PeriodicReportService
}

func NewPeriodicReportHandler(db *gorm.DB, svc *services.PeriodicReportService) *PeriodicReportHandler {
	return &PeriodicReportHandler{db: db, svc: svc}
}

// ListPeriodicReports godoc
// @Summary Scheduled report history
// @Description Daily / weekly / monthly sales & purchase reports that have been generated, newest first.
// @Tags reports
// @Produce json
// @Security BearerAuth
// @Success 200 {array} domain.PeriodicReport
// @Router /reports/periodic [get]
func (h *PeriodicReportHandler) ListPeriodicReports(c *gin.Context) {
	var rows []domain.PeriodicReport
	q := h.db.Order("period_start DESC, id DESC").Limit(120)
	if f := c.Query("frequency"); f == "daily" || f == "weekly" || f == "monthly" {
		q = q.Where("frequency = ?", f)
	}
	if err := q.Find(&rows).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to list reports", http.StatusInternalServerError, err))
		return
	}
	if rows == nil {
		rows = []domain.PeriodicReport{}
	}
	c.JSON(http.StatusOK, rows)
}

// GetPeriodicReport godoc
// @Summary One scheduled report
// @Description The report exactly as it was generated: sales, purchases, comparisons, top products, payments and stock status.
// @Tags reports
// @Produce json
// @Param id path int true "Report ID"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /reports/periodic/{id} [get]
func (h *PeriodicReportHandler) GetPeriodicReport(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.Error(appErrors.NewAppError("Invalid report ID", http.StatusBadRequest, err))
		return
	}
	var r domain.PeriodicReport
	if err := h.db.First(&r, "id = ?", id).Error; err != nil {
		c.Error(appErrors.NewAppError("Report not found", http.StatusNotFound, err))
		return
	}
	var data json.RawMessage = json.RawMessage(r.Data)
	c.JSON(http.StatusOK, gin.H{"report": r, "data": data})
}

// SendPeriodicReportNow godoc
// @Summary Generate and send a report now
// @Description Builds the report for the last completed day / week / month and delivers it through the configured channels (in-app, email).
// @Tags reports
// @Accept json
// @Produce json
// @Param body body object false "frequency: daily | weekly | monthly (defaults to the configured one)"
// @Security BearerAuth
// @Success 200 {object} domain.PeriodicReport
// @Router /reports/periodic/send-now [post]
func (h *PeriodicReportHandler) SendPeriodicReportNow(c *gin.Context) {
	var req struct {
		Frequency string `json:"frequency"`
	}
	_ = c.ShouldBindJSON(&req)
	freq := req.Frequency
	if freq == "" {
		freq = h.svc.LoadSettings().Frequency
	}
	r, err := h.svc.GenerateAndDeliver(freq, "manual")
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	c.JSON(http.StatusOK, r)
}
