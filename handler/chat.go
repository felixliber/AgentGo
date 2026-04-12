package handler

import (
	"AgentGo/common/code"
	"AgentGo/common/logger"
	"AgentGo/service"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type ChatHandler struct {
	chatService *service.ChatService
}

func NewChatHandler(s *service.ChatService) *ChatHandler {
	return &ChatHandler{chatService: s}
}

func (h *ChatHandler) CreateSession(c *gin.Context) {
	userID := c.GetInt64("user_id")

	session, err := h.chatService.CreateSession(c.Request.Context(), userID)
	if err != nil {
		logger.Log.Error("创建会话失败", zap.Int64("user_id", userID), zap.Error(err))
		c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status_code": code.CodeSuccess,
		"status_msg":  code.CodeSuccess.Msg(),
		"session_id":  session.ID,
		"title":       session.Title,
		"created_at":  session.CreatedAt,
	})
}

type sendMessageReq struct {
	SessionID int64  `json:"session_id" binding:"required"`
	Content   string `json:"content" binding:"required"`
}

func (h *ChatHandler) SendMessage(c *gin.Context) {
	userID := c.GetInt64("user_id")

	var req sendMessageReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, Fail(code.CodeInvalidParam))
		return
	}

	reply, err := h.chatService.SendMessage(c.Request.Context(), userID, req.SessionID, req.Content)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrSessionNotFound):
			c.JSON(http.StatusOK, Fail(code.CodeSessionNotFound))
		case errors.Is(err, service.ErrSessionForbidden):
			c.JSON(http.StatusOK, Fail(code.CodeSessionForbidden))
		default:
			logger.Log.Error("发送消息失败", zap.Int64("user_id", userID), zap.Error(err))
			c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status_code": code.CodeSuccess,
		"status_msg":  code.CodeSuccess.Msg(),
		"reply":       reply,
	})
}

func (h *ChatHandler) GetSessions(c *gin.Context) {
	userID := c.GetInt64("user_id")

	sessions, err := h.chatService.GetSessions(c.Request.Context(), userID)
	if err != nil {
		logger.Log.Error("获取会话列表失败", zap.Int64("user_id", userID), zap.Error(err))
		c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status_code": code.CodeSuccess,
		"status_msg":  code.CodeSuccess.Msg(),
		"sessions":    sessions,
	})
}

func (h *ChatHandler) IssueTicket(c *gin.Context) {
	userID := c.GetInt64("user_id")

	ticket, err := h.chatService.IssueTicket(c.Request.Context(), userID)
	if err != nil {
		logger.Log.Error("签发ticket失败", zap.Int64("user_id", userID), zap.Error(err))
		c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status_code": code.CodeSuccess,
		"status_msg":  code.CodeSuccess.Msg(),
		"ticket":      ticket,
	})
}

func (h *ChatHandler) StreamMessage(c *gin.Context) {
	ticket := c.Query("ticket")
	if ticket == "" {
		c.JSON(http.StatusUnauthorized, Fail(code.CodeUnauthorized))
		return
	}

	userID, err := h.chatService.ValidateAndConsumeTicket(c.Request.Context(), ticket)
	if err != nil {
		if errors.Is(err, service.ErrTicketInvalid) {
			c.JSON(http.StatusUnauthorized, Fail(code.CodeUnauthorized))
		} else {
			c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		}
		return
	}

	sessionIDStr := c.Query("session_id")
	sessionID, err := strconv.ParseInt(sessionIDStr, 10, 64)
	if err != nil {
		c.JSON(http.StatusOK, Fail(code.CodeInvalidParam))
		return
	}
	content := c.Query("content")
	if content == "" {
		c.JSON(http.StatusOK, Fail(code.CodeInvalidParam))
		return
	}

	stream, err := h.chatService.SendMessageStream(c.Request.Context(), userID, sessionID, content)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrSessionNotFound):
			c.JSON(http.StatusOK, Fail(code.CodeSessionNotFound))
		case errors.Is(err, service.ErrSessionForbidden):
			c.JSON(http.StatusOK, Fail(code.CodeSessionForbidden))
		default:
			logger.Log.Error("流式消息失败", zap.Int64("user_id", userID), zap.Error(err))
			c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		}
		return
	}
	defer stream.Close()

	// 设置 SSE 响应头
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no") // 关闭 nginx 缓冲

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		return
	}

	var fullReply []byte
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			logger.Log.Error("读取stream失败", zap.Error(err))
			break
		}
		if len(resp.Choices) == 0 {
			continue
		}
		chunk := resp.Choices[0].Delta.Content
		if chunk == "" {
			continue
		}
		fullReply = append(fullReply, chunk...)
		fmt.Fprintf(c.Writer, "data: %s\n\n", chunk)
		flusher.Flush()
	}

	// 流结束信号
	fmt.Fprintf(c.Writer, "data: [DONE]\n\n")
	flusher.Flush()

	// 异步落库
	if len(fullReply) > 0 {
		h.chatService.SaveAssistantMessage(sessionID, string(fullReply))
	}
}

func (h *ChatHandler) GetMessages(c *gin.Context) {
	userID := c.GetInt64("user_id")

	sessionID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusOK, Fail(code.CodeInvalidParam))
		return
	}

	messages, err := h.chatService.GetMessages(c.Request.Context(), userID, sessionID)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrSessionNotFound):
			c.JSON(http.StatusOK, Fail(code.CodeSessionNotFound))
		case errors.Is(err, service.ErrSessionForbidden):
			c.JSON(http.StatusOK, Fail(code.CodeSessionForbidden))
		default:
			logger.Log.Error("获取消息列表失败", zap.Int64("user_id", userID), zap.Error(err))
			c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status_code": code.CodeSuccess,
		"status_msg":  code.CodeSuccess.Msg(),
		"messages":    messages,
	})
}
