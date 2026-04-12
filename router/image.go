package router

import (
	"AgentGo/handler"
	"AgentGo/middleware/jwt"

	"github.com/gin-gonic/gin"
)

func ImageRouter(r *gin.RouterGroup, h *handler.ImageHandler) {
	auth := r.Group("", jwt.Middleware())
	{
		auth.POST("/recognize", h.Recognize)
	}
}
