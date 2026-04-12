package router

import (
	"AgentGo/handler"
	"AgentGo/middleware/jwt"

	"github.com/gin-gonic/gin"
)

func ChatRouter(r *gin.RouterGroup, h *handler.ChatHandler) {
	// 需要 JWT 鉴权的接口
	auth := r.Group("", jwt.Middleware())
	{
		auth.POST("/session", h.CreateSession)
		auth.POST("/message", h.SendMessage)
		auth.GET("/sessions", h.GetSessions)
		auth.GET("/session/:id/messages", h.GetMessages)
		auth.POST("/ticket", h.IssueTicket) // 换取 SSE ticket
	}

	// SSE 接口：用 ticket 鉴权，不走 JWT 中间件
	r.GET("/message/stream", h.StreamMessage)
}
