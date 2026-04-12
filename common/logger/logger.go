package logger

import (
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var Log *zap.Logger

func Init() {
	encoderCfg := zapcore.EncoderConfig{
		TimeKey:     "time",
		LevelKey:    "level",
		MessageKey:  "msg",
		EncodeTime:  zapcore.TimeEncoderOfLayout("2006-01-02 15:04:05"),
		EncodeLevel: zapcore.CapitalColorLevelEncoder, // 彩色level
	}

	core := zapcore.NewCore(
		zapcore.NewConsoleEncoder(encoderCfg), // 控制台友好格式
		zapcore.AddSync(os.Stdout),
		zapcore.DebugLevel,
	)

	Log = zap.New(core, zap.AddCaller()) // AddCaller 显示调用文件和行号
}
