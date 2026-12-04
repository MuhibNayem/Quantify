package handlers

import (
	"inventory/backend/internal/errors"
	"inventory/backend/internal/services"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type SearchHandler struct {
	searchService *services.SearchService
}

func NewSearchHandler(searchService *services.SearchService) *SearchHandler {
	return &SearchHandler{searchService: searchService}
}

// Search godoc
// @Summary Perform a global search
// @Description Searches across products, customers, orders, purchase orders, suppliers, categories, batches, price books, promotions, locations, and staff.
// @Tags search
// @Accept json
// @Produce json
// @Param q query string true "Search query"
// @Param types query string false "Comma-separated entity types (product,customer,order,purchase_order,supplier,category,batch,price_book,promotion,location,user)"
// @Param limit query int false "Max results (default 45, max 80)"
// @Security BearerAuth
// @Success 200 {array} object
// @Failure 400 {object} map[string]interface{} "Bad Request: Query parameter 'q' is required"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /search [get]
func (h *SearchHandler) Search(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	if query == "" {
		c.Error(errors.NewAppError("Query parameter 'q' is required", http.StatusBadRequest, nil))
		return
	}

	rawTypes := strings.TrimSpace(c.Query("types"))
	if rawTypes == "" {
		rawTypes = strings.TrimSpace(c.Query("type"))
	}
	var types []string
	if rawTypes != "" {
		for _, part := range strings.Split(rawTypes, ",") {
			if p := strings.TrimSpace(part); p != "" {
				types = append(types, p)
			}
		}
	}

	limit := 45
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	results, err := h.searchService.SearchWithOptions(query, services.SearchOptions{
		Types: types,
		Limit: limit,
	})
	if err != nil {
		c.Error(errors.NewAppError("Failed to perform search", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, results)
}
