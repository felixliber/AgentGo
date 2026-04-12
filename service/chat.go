package service

import (
	"AgentGo/common/llm"
	"AgentGo/common/logger"
	"AgentGo/common/mq"
	"AgentGo/common/redis"
	chatDao "AgentGo/dao/chat"
	"AgentGo/model"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"go.uber.org/zap"
)

const (
	contextMessageLimit = 20
	sessionTitleMaxLen  = 20
	systemPrompt        = "你是一个有帮助的AI助手。"
	ticketTTL           = 30 * time.Second
)

var (
	ErrSessionNotFound  = errors.New("会话不存在")
	ErrSessionForbidden = errors.New("无权访问该会话")
	ErrTicketInvalid    = errors.New("ticket无效或已过期")
)

// mqMessage 是投递到 RabbitMQ 的消息格式
type mqMessage struct {
	SessionID int64  `json:"session_id"`
	Role      string `json:"role"`
	Content   string `json:"content"`
}

type ChatService struct {
	dao *chatDao.ChatDAO
}

func NewChatService(dao *chatDao.ChatDAO) *ChatService {
	return &ChatService{dao: dao}
}

func (s *ChatService) CreateSession(ctx context.Context, userID int64) (*model.Session, error) {
	session := &model.Session{
		UserID: userID,
		Title:  "新会话",
	}
	if err := s.dao.CreateSession(session); err != nil {
		return nil, fmt.Errorf("创建会话失败: %w", err)
	}
	return session, nil
}

// SendMessage 同步发送消息，返回 AI 回复内容
func (s *ChatService) SendMessage(ctx context.Context, userID, sessionID int64, content string) (string, error) {
	if err := s.verifySession(userID, sessionID); err != nil {
		return "", err
	}

	// 保存用户消息
	userMsg := &model.Message{SessionID: sessionID, Role: "user", Content: content}
	if err := s.dao.CreateMessage(userMsg); err != nil {
		return "", fmt.Errorf("保存用户消息失败: %w", err)
	}

	// 更新会话标题（首条消息）
	s.updateTitleIfNeeded(sessionID, content)

	// 组装上下文并调用 LLM
	messages, err := s.buildContext(sessionID)
	if err != nil {
		return "", err
	}
	reply, err := llm.Chat(ctx, messages)
	if err != nil {
		return "", fmt.Errorf("调用LLM失败: %w", err)
	}

	// AI 回复异步写库
	if err := s.publishMessage(sessionID, "assistant", reply); err != nil {
		logger.Log.Warn("AI回复投递MQ失败，降级直接写库", zap.Error(err))
		_ = s.dao.CreateMessage(&model.Message{SessionID: sessionID, Role: "assistant", Content: reply})
	}

	return reply, nil
}

// SendMessageStream 流式发送，返回 stream 供 handler 逐块推送 SSE
// handler 读完 stream 后需调用 SaveAssistantMessage 落库
func (s *ChatService) SendMessageStream(ctx context.Context, userID, sessionID int64, content string) (*openai.ChatCompletionStream, error) {
	if err := s.verifySession(userID, sessionID); err != nil {
		return nil, err
	}

	userMsg := &model.Message{SessionID: sessionID, Role: "user", Content: content}
	if err := s.dao.CreateMessage(userMsg); err != nil {
		return nil, fmt.Errorf("保存用户消息失败: %w", err)
	}

	s.updateTitleIfNeeded(sessionID, content)

	messages, err := s.buildContext(sessionID)
	if err != nil {
		return nil, err
	}

	return llm.ChatStream(ctx, messages)
}

// SaveAssistantMessage 将 AI 回复投递到 MQ 异步落库，供 handler 在 stream 结束后调用
func (s *ChatService) SaveAssistantMessage(sessionID int64, content string) {
	if err := s.publishMessage(sessionID, "assistant", content); err != nil {
		logger.Log.Warn("AI回复投递MQ失败，降级直接写库", zap.Error(err))
		_ = s.dao.CreateMessage(&model.Message{SessionID: sessionID, Role: "assistant", Content: content})
	}
}

func (s *ChatService) GetSessions(ctx context.Context, userID int64) ([]*model.Session, error) {
	sessions, err := s.dao.GetSessionsByUserID(userID)
	if err != nil {
		return nil, fmt.Errorf("获取会话列表失败: %w", err)
	}
	return sessions, nil
}

func (s *ChatService) GetMessages(ctx context.Context, userID, sessionID int64) ([]*model.Message, error) {
	if err := s.verifySession(userID, sessionID); err != nil {
		return nil, err
	}
	messages, err := s.dao.GetMessagesBySessionID(sessionID, 100)
	if err != nil {
		return nil, fmt.Errorf("获取消息列表失败: %w", err)
	}
	return messages, nil
}

// StartMessageConsumer 从 MQ 消费消息并写入 MySQL，在 main.go 以 goroutine 启动
func (s *ChatService) StartMessageConsumer() {
	deliveries, err := mq.Consume()
	if err != nil {
		logger.Log.Error("启动MQ消费者失败", zap.Error(err))
		return
	}
	logger.Log.Info("MQ消费者已启动")
	for d := range deliveries {
		var msg mqMessage
		if err := json.Unmarshal(d.Body, &msg); err != nil {
			logger.Log.Error("MQ消息解析失败", zap.Error(err))
			d.Nack(false, false) // 解析失败不重试，丢弃
			continue
		}
		err := s.dao.CreateMessage(&model.Message{
			SessionID: msg.SessionID,
			Role:      msg.Role,
			Content:   msg.Content,
		})
		if err != nil {
			logger.Log.Error("MQ消息写库失败", zap.Error(err))
			d.Nack(false, true) // 写库失败重新入队
			continue
		}
		d.Ack(false)
	}
	logger.Log.Warn("MQ消费者通道已关闭")
}

// --- 内部辅助方法 ---

func (s *ChatService) verifySession(userID, sessionID int64) error {
	session, err := s.dao.GetSessionByID(sessionID)
	if err != nil {
		return fmt.Errorf("查询会话失败: %w", err)
	}
	if session == nil {
		return ErrSessionNotFound
	}
	if session.UserID != userID {
		return ErrSessionForbidden
	}
	return nil
}

func (s *ChatService) buildContext(sessionID int64) ([]openai.ChatCompletionMessage, error) {
	history, err := s.dao.GetMessagesBySessionID(sessionID, contextMessageLimit)
	if err != nil {
		return nil, fmt.Errorf("获取历史消息失败: %w", err)
	}

	messages := make([]openai.ChatCompletionMessage, 0, len(history)+1)
	messages = append(messages, openai.ChatCompletionMessage{
		Role:    openai.ChatMessageRoleSystem,
		Content: systemPrompt,
	})
	for _, m := range history {
		messages = append(messages, openai.ChatCompletionMessage{
			Role:    m.Role,
			Content: m.Content,
		})
	}
	return messages, nil
}

func (s *ChatService) publishMessage(sessionID int64, role, content string) error {
	body, err := json.Marshal(mqMessage{SessionID: sessionID, Role: role, Content: content})
	if err != nil {
		return fmt.Errorf("序列化MQ消息失败: %w", err)
	}
	return mq.Publish(body)
}

func (s *ChatService) updateTitleIfNeeded(sessionID int64, content string) {
	// 取历史消息条数：此时用户消息刚入库，若只有 1 条说明是首条
	history, err := s.dao.GetMessagesBySessionID(sessionID, 2)
	if err != nil || len(history) != 1 {
		return
	}
	title := []rune(content)
	if len(title) > sessionTitleMaxLen {
		title = title[:sessionTitleMaxLen]
	}
	_ = s.dao.UpdateSessionTitle(sessionID, string(title))
}

// StreamToString 从 stream 中读取全部内容，返回完整字符串（工具函数，供 handler 使用）
func StreamToString(stream *openai.ChatCompletionStream) (string, error) {
	var result []byte
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		if len(resp.Choices) > 0 {
			result = append(result, resp.Choices[0].Delta.Content...)
		}
	}
	return string(result), nil
}

// IssueTicket 为已登录用户签发一个 30s 有效的一次性 SSE ticket
func (s *ChatService) IssueTicket(ctx context.Context, userID int64) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成ticket失败: %w", err)
	}
	ticket := hex.EncodeToString(b)
	key := ticketKey(ticket)
	if err := redis.Set(ctx, key, strconv.FormatInt(userID, 10), ticketTTL); err != nil {
		return "", fmt.Errorf("存储ticket失败: %w", err)
	}
	return ticket, nil
}

// ValidateAndConsumeTicket 校验 ticket 并立即删除（一次性），返回对应的 userID
func (s *ChatService) ValidateAndConsumeTicket(ctx context.Context, ticket string) (int64, error) {
	key := ticketKey(ticket)
	val, err := redis.Get(ctx, key)
	if err != nil {
		return 0, fmt.Errorf("查询ticket失败: %w", err)
	}
	if val == "" {
		return 0, ErrTicketInvalid
	}
	userID, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return 0, ErrTicketInvalid
	}
	// 立即删除，保证一次性
	_ = redis.Del(ctx, key)
	return userID, nil
}

func ticketKey(ticket string) string {
	return fmt.Sprintf("sseticket:%s", ticket)
}
