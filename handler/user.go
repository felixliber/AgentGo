package handler

import (
	"AgentGo/common/code"
	"AgentGo/common/logger"
	"AgentGo/service"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type UserHandler struct {
	userService *service.UserService
}

func NewUserHandler(s *service.UserService) *UserHandler {
	return &UserHandler{userService: s}
}

type registerReq struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6,max=72"`
	Captcha  string `json:"captcha" binding:"required,len=6"`
}

type registerResp struct {
	*Response
	Username string `json:"username,omitempty"`
}

func (h *UserHandler) Register(c *gin.Context) {
	var req registerReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, Fail(code.CodeInvalidParam))
		return
	}

	user, err := h.userService.Register(c.Request.Context(), req.Email, req.Password, req.Captcha)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrCaptchaInvalid):
			c.JSON(http.StatusOK, Fail(code.CodeCaptchaInvalid))
		case errors.Is(err, service.ErrUserExist):
			c.JSON(http.StatusOK, Fail(code.CodeUserExist))
		default:
			logger.Log.Error("注册失败", zap.String("email", req.Email), zap.Error(err))
			c.JSON(http.StatusOK, Fail(code.CodeRegisterFailed))
		}
		return
	}

	c.JSON(http.StatusOK, registerResp{
		Response: Success(),
		Username: user.Username,
	})
}

type loginReq struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type loginResp struct {
	*Response
	Token string `json:"token,omitempty"`
}

func (h *UserHandler) Login(c *gin.Context) {
	var req loginReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, Fail(code.CodeInvalidParam))
		return
	}

	token, err := h.userService.Login(c.Request.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, service.ErrLoginFailed) {
			c.JSON(http.StatusOK, Fail(code.CodeLoginFailed))
			return
		}
		logger.Log.Error("登录失败", zap.String("username", req.Username), zap.Error(err))
		c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		return
	}

	c.JSON(http.StatusOK, loginResp{
		Response: Success(),
		Token:    token,
	})
}
