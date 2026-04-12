package router

import (
	"AgentGo/handler"

	"github.com/gin-gonic/gin"
)

func UserRouter(r *gin.RouterGroup, h *handler.UserHandler) {
	r.POST("/register", h.Register)
	r.POST("/login", h.Login)
}
