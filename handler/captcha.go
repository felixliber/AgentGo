package handler

import (
	"AgentGo/common/code"
	"AgentGo/common/logger"
	"AgentGo/service"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type CaptchaHandler struct{}

func NewCaptchaHandler() *CaptchaHandler {
	return &CaptchaHandler{}
}

type sendCaptchaReq struct {
	Email string `json:"email" binding:"required,email"`
}

func (h *CaptchaHandler) SendCaptcha(c *gin.Context) {
	var req sendCaptchaReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, Fail(code.CodeEmailInvalid))
		return
	}

	if err := service.SendCaptcha(c.Request.Context(), req.Email); err != nil {
		logger.Log.Error("发送验证码失败", zap.String("email", req.Email), zap.Error(err))
		c.JSON(http.StatusOK, Fail(code.CodeSendCaptcha))
		return
	}

	c.JSON(http.StatusOK, Success())
}
