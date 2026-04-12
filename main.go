package main

import (
	"AgentGo/common/llm"
	"AgentGo/common/logger"
	"AgentGo/common/mq"
	"AgentGo/common/mysql"
	"AgentGo/common/redis"
	"AgentGo/config"
	chatDao "AgentGo/dao/chat"
	userDao "AgentGo/dao/user"
	"AgentGo/handler"
	"AgentGo/router"
	"AgentGo/service"
	"context"
	"fmt"

	"go.uber.org/zap"
)

func main() {
	logger.Init()
	config.Init()
	mysql.Init()
	if err := redis.Init(context.Background()); err != nil {
		logger.Log.Fatal("Redis初始化失败", zap.Error(err))
	}
	if err := mq.Init(); err != nil {
		logger.Log.Fatal("RabbitMQ初始化失败", zap.Error(err))
	}
	defer mq.Close()
	llm.Init()

	// 依赖注入组装
	userDAO := userDao.NewUserDAO(mysql.DB)
	userService := service.NewUserService(userDAO)
	userHandler := handler.NewUserHandler(userService)
	captchaHandler := handler.NewCaptchaHandler()

	chatDAO := chatDao.NewChatDAO(mysql.DB)
	chatService := service.NewChatService(chatDAO)
	chatHandler := handler.NewChatHandler(chatService)

	go chatService.StartMessageConsumer()

	imageService := service.NewImageService()
	imageHandler := handler.NewImageHandler(imageService)

	r := router.InitRouter(userHandler, captchaHandler, chatHandler, imageHandler)

	logger.Log.Info("服务启动成功", zap.String("host", config.Main.Host), zap.Int("port", config.Main.Port))
	if err := r.Run(fmt.Sprintf("%s:%d", config.Main.Host, config.Main.Port)); err != nil {
		logger.Log.Fatal("服务启动失败", zap.Error(err))
	}
	
}
