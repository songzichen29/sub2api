package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSiteActivitiesRequireAuthenticatedUser(t *testing.T) {
	h := NewQQCommunityHandler(nil)
	for _, handle := range []gin.HandlerFunc{h.SiteActivities, h.SiteRankings, h.SiteLottery, h.ClaimSiteRewards, h.ClaimUserCheckin} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/?user_id=42", nil)
		handle(c)
		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	}
}
