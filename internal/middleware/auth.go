package middleware

import (
	"errors"
	"net/http"

	authdomain "aegis/internal/domain/auth"
	"aegis/internal/service"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/response"
	"github.com/gin-gonic/gin"
)

func Recovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		response.Error(c, http.StatusInternalServerError, 50000, "服务器内部错误")
	})
}

func Auth(authService *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearerToken(c.GetHeader("Authorization"))
		if token == "" {
			response.AppError(c, service.SignInRequiredError())
			c.Abort()
			return
		}
		session, err := authService.ValidateAccessToken(c.Request.Context(), token)
		if err != nil {
			// 基础设施故障（会话存储连不上等）记进访问日志，对外只给正式文案
			if _, isAppErr := errors.AsType[*apperrors.AppError](err); !isAppErr {
				_ = c.Error(err)
			}
			response.AppError(c, service.AccessTokenFailure(err))
			c.Abort()
			return
		}
		c.Set("auth.session", session)
		c.Set("auth.token", token)
		c.Request = c.Request.WithContext(authdomain.WithSession(c.Request.Context(), session))
		registerUserIDAlias(c, authService, session)
		authService.ObserveActivity(session, c.ClientIP(), c.Request.UserAgent())
		c.Next()
	}
}

// registerUserIDAlias 让这次响应里调用者自己的主键一律以对外 ID 出现（docs/user-public-id.md）。
func registerUserIDAlias(c *gin.Context, authService *service.AuthService, session *authdomain.Session) {
	if session == nil {
		return
	}
	publicID := authService.PublicIDs().Of(c.Request.Context(), session.UserID)
	response.SetUserIDAlias(c, session.UserID, publicID)
}

func OptionalAuth(authService *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearerToken(c.GetHeader("Authorization"))
		if token == "" {
			c.Next()
			return
		}
		session, err := authService.ValidateAccessToken(c.Request.Context(), token)
		if err == nil && session != nil {
			c.Set("auth.session", session)
			c.Set("auth.token", token)
			c.Request = c.Request.WithContext(authdomain.WithSession(c.Request.Context(), session))
			registerUserIDAlias(c, authService, session)
			authService.ObserveActivity(session, c.ClientIP(), c.Request.UserAgent())
		}
		c.Next()
	}
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || header[:len(prefix)] != prefix {
		return ""
	}
	return header[len(prefix):]
}
