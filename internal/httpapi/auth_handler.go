package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"ai_go/internal/identity"

	"github.com/gin-gonic/gin"
)

type IdentityService interface {
	Register(ctx context.Context, username, password string) (identity.User, identity.AccessToken, error)
	Login(ctx context.Context, username, password string) (identity.User, identity.AccessToken, error)
}

type AuthHandler struct{ service IdentityService }

func NewAuthHandler(service IdentityService) (*AuthHandler, error) {
	if service == nil {
		return nil, errors.New("identity service is required")
	}
	return &AuthHandler{service: service}, nil
}

func RegisterAuthRoutes(router gin.IRoutes, handler *AuthHandler) {
	router.POST("/api/v1/auth/register", handler.Register)
	router.POST("/api/v1/auth/login", handler.Login)
}

type authRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type authUserData struct {
	ID       uint64 `json:"id"`
	Username string `json:"username"`
}

type authResponse struct {
	AccessToken string       `json:"access_token"`
	TokenType   string       `json:"token_type"`
	ExpiresAt   time.Time    `json:"expires_at"`
	User        authUserData `json:"user"`
}

func (h *AuthHandler) Register(c *gin.Context) {
	request, ok := bindAuthRequest(c)
	if !ok {
		return
	}
	user, token, err := h.service.Register(c.Request.Context(), request.Username, request.Password)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, mapAuthResponse(user, token))
}

func (h *AuthHandler) Login(c *gin.Context) {
	request, ok := bindAuthRequest(c)
	if !ok {
		return
	}
	user, token, err := h.service.Login(c.Request.Context(), request.Username, request.Password)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, mapAuthResponse(user, token))
}

func bindAuthRequest(c *gin.Context) (authRequest, bool) {
	var request authRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "request body must contain username and password")
		return authRequest{}, false
	}
	return request, true
}

func (h *AuthHandler) writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, identity.ErrInvalidUsername), errors.Is(err, identity.ErrInvalidPassword):
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	case errors.Is(err, identity.ErrUsernameTaken):
		writeError(c, http.StatusConflict, "USERNAME_TAKEN", "username is already registered")
	case errors.Is(err, identity.ErrInvalidCredentials):
		writeError(c, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid username or password")
	default:
		writeError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

func mapAuthResponse(user identity.User, token identity.AccessToken) authResponse {
	return authResponse{
		AccessToken: token.Value, TokenType: "Bearer", ExpiresAt: token.ExpiresAt,
		User: authUserData{ID: user.ID, Username: user.Username},
	}
}
