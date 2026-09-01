package httpapi

import (
	"strings"

	"ai_go/internal/auth"

	"github.com/gin-gonic/gin"
)

const authPrincipalContextKey = "auth_principal"

func Authentication(verifier auth.TokenVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		if verifier == nil {
			writeError(c, 500, "INTERNAL_ERROR", "authentication is unavailable")
			c.Abort()
			return
		}
		header := strings.TrimSpace(c.GetHeader("Authorization"))
		parts := strings.Fields(header)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			writeError(c, 401, "UNAUTHENTICATED", "a bearer access token is required")
			c.Abort()
			return
		}
		principal, err := verifier.Verify(parts[1])
		if err != nil || principal.UserID == 0 {
			writeError(c, 401, "UNAUTHENTICATED", "the access token is invalid or expired")
			c.Abort()
			return
		}
		c.Set(authPrincipalContextKey, principal)
		c.Next()
	}
}

func authenticatedPrincipal(c *gin.Context) (auth.Principal, bool) {
	value, exists := c.Get(authPrincipalContextKey)
	if !exists {
		writeError(c, 401, "UNAUTHENTICATED", "authentication is required")
		return auth.Principal{}, false
	}
	principal, ok := value.(auth.Principal)
	if !ok || principal.UserID == 0 {
		writeError(c, 401, "UNAUTHENTICATED", "authentication is required")
		return auth.Principal{}, false
	}
	return principal, true
}
