package mysql

import (
	"AgentGo/common/logger"
	"AgentGo/config"
	"AgentGo/model"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

var DB *gorm.DB

var models = []interface{}{
	&model.User{},
	&model.Session{},
	&model.Message{},
}

func Init() {
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=%s&parseTime=true&loc=Local",
		config.Mysql.User,
		config.Mysql.Password,
		config.Mysql.Host,
		config.Mysql.Port,
		config.Mysql.DatabaseName,
		config.Mysql.Charset,
	)

	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		logger.Log.Fatal("数据库连接异常", zap.Error(err))
	}

	sqlDB, err := db.DB()
	if err != nil {
		logger.Log.Fatal("数据库配置异常", zap.Error(err))
	}
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)

	DB = db
	migration()
}

func migration() {
	if err := DB.AutoMigrate(models...); err != nil {
		logger.Log.Fatal("mysql建表失败", zap.Error(err))
	}
}
