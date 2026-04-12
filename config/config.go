package config

import (
	"AgentGo/common/logger"
	"AgentGo/config/cfgtype"
	"sync"

	"github.com/spf13/viper"
	"go.uber.org/zap"
)

var (
	Main     *cfgtype.Main
	Email    *cfgtype.Email
	Redis    *cfgtype.Redis
	Mysql    *cfgtype.Mysql
	Jwt      *cfgtype.Jwt
	GLM      *cfgtype.GLM
	RabbitMQ *cfgtype.RabbitMQ

	once sync.Once
)

func Init() {
	once.Do(func() {
		v := viper.New()
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath("./config")

		if err := v.ReadInConfig(); err != nil {
			logger.Log.Fatal("读取配置文件失败", zap.Error(err))
		}

		Main     = new(cfgtype.Main)
		Email    = new(cfgtype.Email)
		Redis    = new(cfgtype.Redis)
		Mysql    = new(cfgtype.Mysql)
		Jwt      = new(cfgtype.Jwt)
		GLM      = new(cfgtype.GLM)
		RabbitMQ = new(cfgtype.RabbitMQ)

		_ = v.UnmarshalKey("mainConfig", Main)
		_ = v.UnmarshalKey("emailConfig", Email)
		_ = v.UnmarshalKey("redisConfig", Redis)
		_ = v.UnmarshalKey("mysqlConfig", Mysql)
		_ = v.UnmarshalKey("jwtConfig", Jwt)
		_ = v.UnmarshalKey("glmConfig", GLM)
		_ = v.UnmarshalKey("rabbitMQConfig", RabbitMQ)

		logger.Log.Info("配置加载成功")
	})
}
