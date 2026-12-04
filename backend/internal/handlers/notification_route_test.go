package handlers

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAlertRoutePointsAtProductWithAlertContext(t *testing.T) {
	assert.Equal(t, "/products/RICE-5KG-01?alert=42", alertRoute(42, 2, "RICE-5KG-01"))
	assert.Equal(t, "/products/7?alert=9", alertRoute(9, 7, ""), "falls back to the numeric ID")
	assert.Equal(t, "/products/A%2FB?alert=1", alertRoute(1, 3, "A/B"), "SKU is path-escaped")
}

func TestNotificationRoutePayload(t *testing.T) {
	var p map[string]any
	require.NoError(t, json.Unmarshal([]byte(notificationRoute("/returns?return=5", "return", 5)), &p))
	assert.Equal(t, "/returns?return=5", p["route"])
	assert.Equal(t, "return", p["entity"])
	assert.EqualValues(t, 5, p["id"])
}
