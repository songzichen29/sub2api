package middleware

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"strconv"
	"strings"
)

type batchImageOwnerKey struct{}

// 面板仅在批量生图路由上可代入本人密钥；后续仍执行网关的 IP、订阅、额度和计费校验。
func BatchImageOwnerAuth(auth JWTAuthMiddleware) gin.HandlerFunc {
	return func(c *gin.Context) {
		idText := c.GetHeader("X-Panel-Key-ID")
		path := c.FullPath()
		if idText == "" || (path != "/v1/images/batches" && !strings.HasPrefix(path, "/v1/images/batches/")) {
			return
		}
		id, err := strconv.ParseInt(idText, 10, 64)
		if err != nil || id <= 0 {
			AbortWithError(c, 400, "INVALID_API_KEY", "Invalid key ID")
			return
		}
		c.Set("batch_panel_key_id", id)
		auth(c)
	}
}

func BindBatchImageOwner(keys *service.APIKeyService) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetInt64("batch_panel_key_id")
		if id == 0 {
			return
		}
		subject, ok := GetAuthSubjectFromContext(c)
		if !ok {
			AbortWithError(c, 401, "UNAUTHORIZED", "Login required")
			return
		}
		key, err := keys.GetByID(c.Request.Context(), id)
		if err != nil || key.UserID != subject.UserID {
			AbortWithError(c, 403, "INVALID_API_KEY", "Invalid key ID")
			return
		}
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), batchImageOwnerKey{}, key))
		c.Request.Header.Set("Authorization", "Bearer panel")
	}
}
