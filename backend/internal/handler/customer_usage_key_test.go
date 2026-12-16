package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOneTimeKeyReplayIsMasked(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	key := &service.APIKey{ID: 4, Key: "sk-example-of-a-secret-that-is-only-shown-once"}
	result := oneTimeKey(c, key)
	first, err := json.Marshal(result)
	require.NoError(t, err)
	require.Contains(t, string(first), key.Key)
	replay, err := json.Marshal(result.IdempotencyStoredResponse())
	require.NoError(t, err)
	require.NotContains(t, string(replay), key.Key)
	require.NotContains(t, string(replay), "secret_available")
	require.Contains(t, string(replay), service.MaskAPIKey(key.Key))
}

func TestCustomerUsageCursorAndExport(t *testing.T) {
	h := UsageHandler{cursorKey: []byte("single-test")}
	filters := usagestats.UsageLogFilters{UserID: 1, APIKeyID: 42, Model: "test"}
	pos := service.UsageSyncPosition{ID: 8, Fence: 10}
	token := h.encodePosition(filters, pos)
	actual, ok := h.decodePosition(filters, token)
	require.True(t, ok)
	require.Equal(t, pos, actual)
	filters.UserID++
	_, ok = h.decodePosition(filters, token)
	require.False(t, ok)
	filters.UserID--
	filters.APIKeyID++
	_, ok = h.decodePosition(filters, token)
	require.False(t, ok)
	row := customerCSVRow(service.CustomerUsageRow{KeyName: "  +SUM(A1)", Model: "=1+1", ActualCost: "0.00000001", TotalCost: "1234567890.12345678"})
	require.Len(t, row, len(customerCSVHeader))
	require.Equal(t, "'  +SUM(A1)", row[4])
	require.Equal(t, "'=1+1", row[5])
	require.Equal(t, "0.00000001", row[15])
	require.Equal(t, "1234567890.12345678", row[16])
}
