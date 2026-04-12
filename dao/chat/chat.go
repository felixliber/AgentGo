package chat

import (
	"AgentGo/model"
	"errors"

	"gorm.io/gorm"
)

type ChatDAO struct {
	db *gorm.DB
}

func NewChatDAO(db *gorm.DB) *ChatDAO {
	return &ChatDAO{db: db}
}

func (d *ChatDAO) CreateSession(session *model.Session) error {
	return d.db.Create(session).Error
}

func (d *ChatDAO) GetSessionsByUserID(userID int64) ([]*model.Session, error) {
	var sessions []*model.Session
	err := d.db.Where("user_id = ?", userID).Order("updated_at DESC").Find(&sessions).Error
	return sessions, err
}

func (d *ChatDAO) GetSessionByID(sessionID int64) (*model.Session, error) {
	var session model.Session
	err := d.db.First(&session, sessionID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &session, err
}

func (d *ChatDAO) UpdateSessionTitle(sessionID int64, title string) error {
	return d.db.Model(&model.Session{}).Where("id = ?", sessionID).Update("title", title).Error
}

func (d *ChatDAO) CreateMessage(message *model.Message) error {
	return d.db.Create(message).Error
}

func (d *ChatDAO) GetMessagesBySessionID(sessionID int64, limit int) ([]*model.Message, error) {
	var messages []*model.Message
	err := d.db.Where("session_id = ?", sessionID).
		Order("created_at DESC").
		Limit(limit).
		Find(&messages).Error
	if err != nil {
		return nil, err
	}
	// 反转为正序（oldest → newest），便于上层直接构造 LLM 上下文
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	return messages, nil
}
