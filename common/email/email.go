package email

import (
	"AgentGo/common/logger"
	"AgentGo/config"
	"fmt"

	"go.uber.org/zap"
	"gopkg.in/gomail.v2"
)

func SendCaptcha(to, captcha string) error {

	m := gomail.NewMessage()
	{
		m.SetHeader("From", config.Email.Email)
		m.SetHeader("To", to)
		m.SetHeader("Subject", "AgentGo 验证码")
		m.SetBody("text/plain", fmt.Sprintf("您的验证码为：%s，2分钟内有效。", captcha))
	}

	d := gomail.NewDialer("smtp.qq.com", 587, config.Email.Email, config.Email.Authcode)
	if err := d.DialAndSend(m); err != nil {
		logger.Log.Error("邮件发送失败", zap.String("to", to), zap.Error(err))
		return err
	}
	return nil
}
