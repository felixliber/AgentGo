package router

import (
	"AgentGo/handler"

	"github.com/gin-gonic/gin"
)

func CaptchaRouter(r *gin.RouterGroup, h *handler.CaptchaHandler) {
	r.POST("/send", h.SendCaptcha)
}
