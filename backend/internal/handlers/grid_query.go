package handlers

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// parseGridPageLimit parses 1-indexed page and bounded limit query params.
func parseGridPageLimit(c *gin.Context, defaultLimit, maxLimit int) (page, limit, offset int) {
	page, _ = strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ = strconv.Atoi(c.DefaultQuery("limit", strconv.Itoa(defaultLimit)))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > maxLimit {
		limit = defaultLimit
	}
	offset = (page - 1) * limit
	return page, limit, offset
}

// parseGridSort resolves sortBy/sortDir query parameters against a strict SQL column whitelist.
func parseGridSort(c *gin.Context, allowed map[string]string, defaultOrder string) string {
	sortBy := strings.TrimSpace(c.Query("sortBy"))
	if sortBy == "" {
		return defaultOrder
	}
	col, ok := allowed[sortBy]
	if !ok {
		col, ok = allowed[strings.ToLower(sortBy)]
	}
	if !ok || col == "" {
		return defaultOrder
	}
	dir := strings.ToLower(strings.TrimSpace(c.Query("sortDir")))
	if dir == "asc" || dir == "ascending" {
		return col + " ASC"
	}
	return col + " DESC"
}

// applyNumericFilter applies optional comparison operators (>=, <=, >, <, =) on a numeric SQL expression.
// Non-numeric filter input intentionally yields 0 matches instead of being silently ignored.
func applyNumericFilter(db *gorm.DB, columnExpr, raw string) *gorm.DB {
	s := strings.TrimSpace(raw)
	if s == "" {
		return db
	}
	op := "="
	numStr := s
	switch {
	case strings.HasPrefix(s, ">="):
		op = ">="
		numStr = strings.TrimSpace(s[2:])
	case strings.HasPrefix(s, "<="):
		op = "<="
		numStr = strings.TrimSpace(s[2:])
	case strings.HasPrefix(s, ">"):
		op = ">"
		numStr = strings.TrimSpace(s[1:])
	case strings.HasPrefix(s, "<"):
		op = "<"
		numStr = strings.TrimSpace(s[1:])
	case strings.HasPrefix(s, "="):
		op = "="
		numStr = strings.TrimSpace(s[1:])
	}
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return db.Where("1 = 0")
	}
	return db.Where(columnExpr+" "+op+" ?", val)
}

// applyDatePrefixFilter filters a timestamp column by YYYY-MM-DD, YYYY-MM, or YYYY.
func applyDatePrefixFilter(db *gorm.DB, columnExpr, raw string) *gorm.DB {
	s := strings.TrimSpace(raw)
	if s == "" {
		return db
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return db.Where(columnExpr+" >= ? AND "+columnExpr+" < ?", t, t.AddDate(0, 0, 1))
	}
	if t, err := time.Parse("2006-01", s); err == nil {
		return db.Where(columnExpr+" >= ? AND "+columnExpr+" < ?", t, t.AddDate(0, 1, 0))
	}
	if t, err := time.Parse("2006", s); err == nil {
		return db.Where(columnExpr+" >= ? AND "+columnExpr+" < ?", t, t.AddDate(1, 0, 0))
	}
	return db.Where("1 = 0")
}

// applyTextLikeFilter applies a case-insensitive substring filter compatible with both PostgreSQL and SQLite.
func applyTextLikeFilter(db *gorm.DB, columnExpr, raw string) *gorm.DB {
	s := strings.TrimSpace(raw)
	if s == "" {
		return db
	}
	return db.Where("LOWER("+columnExpr+") LIKE ?", "%"+strings.ToLower(s)+"%")
}
