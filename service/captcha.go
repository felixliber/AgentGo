package service

import (
	"AgentGo/common/email"
	"AgentGo/common/redis"
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
"time"
)

const (
	captchaExpire = 2 * time.Minute
	captchaLength = 6
)

func captchaKey(addr string) string {
	return fmt.Sprintf("captcha:%s", addr)
}

func generateCaptcha() (string, error) {
	digits := make([]byte, captchaLength)
	for i := range digits {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", fmt.Errorf("生成验证码失败: %w", err)
		}
		digits[i] = byte('0' + n.Int64())
	}
	return string(digits), nil
}

func SendCaptcha(ctx context.Context, addr string) error {
	captcha, err := generateCaptcha()
	if err != nil {
		return err
	}
	if err := redis.Set(ctx, captchaKey(addr), captcha, captchaExpire); err != nil {
		return fmt.Errorf("存储验证码失败: %w", err)
	}
	if err := email.SendCaptcha(addr, captcha); err != nil {
		return fmt.Errorf("发送验证码邮件失败: %w", err)
	}
	return nil
}

func VerifyCaptcha(ctx context.Context, addr, input string) (bool, error) {
	stored, err := redis.Get(ctx, captchaKey(addr))
	if err != nil {
		return false, err
	}
	if stored == "" {
		return false, nil
	}
	if stored != input {
		return false, nil
	}
	if err := redis.Del(ctx, captchaKey(addr)); err != nil {
		return true, fmt.Errorf("删除验证码key失败: %w", err)
	}
	return true, nil
}
