package router

import (
	"AgentGo/handler"

	"github.com/gin-gonic/gin"
)

func InitRouter(userHandler *handler.UserHandler, captchaHandler *handler.CaptchaHandler, chatHandler *handler.ChatHandler, imageHandler *handler.ImageHandler) *gin.Engine {
	r := gin.Default()

	Router := r.Group("/api/v1")
	{
		UserRouter(Router.Group("/user"), userHandler)          // 无需鉴权
		CaptchaRouter(Router.Group("/captcha"), captchaHandler) // 无需鉴权
		ChatRouter(Router.Group("/chat"), chatHandler)          // JWT 鉴权在 ChatRouter 内部挂
		ImageRouter(Router.Group("/image"), imageHandler)       // JWT 鉴权在 ImageRouter 内部挂
	}

	return r
}
