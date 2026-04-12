package mq

import (
	"AgentGo/config"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

const QueueChatMessage = "chat.message"

var (
	conn    *amqp.Connection
	channel *amqp.Channel
)

func Init() error {
	cfg := config.RabbitMQ
	url := fmt.Sprintf("amqp://%s:%s@%s:%d/%s",
		cfg.User, cfg.Password, cfg.Host, cfg.Port, cfg.Vhost,
	)

	var err error
	conn, err = amqp.Dial(url)
	if err != nil {
		return fmt.Errorf("rabbitmq连接失败: %w", err)
	}

	channel, err = conn.Channel()
	if err != nil {
		return fmt.Errorf("rabbitmq打开channel失败: %w", err)
	}

	// 声明持久化队列，服务重启后消息不丢失
	_, err = channel.QueueDeclare(
		QueueChatMessage,
		true,  // durable
		false, // auto-delete
		false, // exclusive
		false, // no-wait
		nil,
	)
	if err != nil {
		return fmt.Errorf("声明队列失败: %w", err)
	}

	return nil
}

// Publish 向聊天消息队列投递一条消息
func Publish(body []byte) error {
	return channel.Publish(
		"",               // exchange（默认交换机）
		QueueChatMessage, // routing key
		false,            // mandatory
		false,            // immediate
		amqp.Publishing{
			DeliveryMode: amqp.Persistent, // 消息持久化
			ContentType:  "application/json",
			Body:         body,
		},
	)
}

// Consume 返回消息消费通道，供后台 goroutine 读取
func Consume() (<-chan amqp.Delivery, error) {
	return channel.Consume(
		QueueChatMessage,
		"",    // consumer tag（自动生成）
		false, // auto-ack（关闭，手动 ack 保证不丢消息）
		false, // exclusive
		false, // no-local
		false, // no-wait
		nil,
	)
}

func Close() {
	if channel != nil {
		channel.Close()
	}
	if conn != nil {
		conn.Close()
	}
}
