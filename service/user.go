package service

import (
	userDao "AgentGo/dao/user"
	"AgentGo/model"
	"AgentGo/util"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
)

const (
	usernameLength     = 11
	usernameMaxRetries = 3
)

var (
	ErrCaptchaInvalid   = errors.New("验证码错误或已过期")
	ErrUserExist        = errors.New("该邮箱已注册")
	ErrUsernameConflict = errors.New("用户账号生成冲突")
	ErrLoginFailed      = errors.New("账号或密码错误")
)

type UserService struct {
	dao *userDao.UserDAO
}

func NewUserService(dao *userDao.UserDAO) *UserService {
	return &UserService{dao: dao}
}

func generateUsername() (string, error) {
	digits := make([]byte, usernameLength)
	// 首位非0，保证是 11 位数字账号
	first, err := rand.Int(rand.Reader, big.NewInt(9))
	if err != nil {
		return "", fmt.Errorf("生成账号失败: %w", err)
	}
	digits[0] = byte('1' + first.Int64())
	for i := 1; i < usernameLength; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", fmt.Errorf("生成账号失败: %w", err)
		}
		digits[i] = byte('0' + n.Int64())
	}
	return string(digits), nil
}

func (s *UserService) Register(ctx context.Context, email, password, captcha string) (*model.User, error) {
	// 1. 校验验证码
	ok, err := VerifyCaptcha(ctx, email, captcha)
	if err != nil {
		return nil, fmt.Errorf("校验验证码失败: %w", err)
	}
	if !ok {
		return nil, ErrCaptchaInvalid
	}

	// 2. 确认邮箱未注册
	existing, err := s.dao.FindUserByEmail(email)
	if err != nil {
		return nil, fmt.Errorf("查询邮箱失败: %w", err)
	}
	if existing != nil {
		return nil, ErrUserExist
	}

	// 3. 密码 bcrypt 加密
	hashed, err := util.HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("密码加密失败: %w", err)
	}

	// 4. 生成唯一 11 位账号，最多重试 3 次
	for attempt := 0; attempt < usernameMaxRetries; attempt++ {
		username, err := generateUsername()
		if err != nil {
			return nil, err
		}

		conflict, err := s.dao.FindUserByName(username)
		if err != nil {
			return nil, fmt.Errorf("查询账号失败: %w", err)
		}
		if conflict != nil {
			continue
		}

		user := &model.User{
			Name:     username,
			Email:    email,
			Username: username,
			Password: hashed,
		}
		if err := s.dao.Create(user); err != nil {
			return nil, fmt.Errorf("创建用户失败: %w", err)
		}
		return user, nil
	}

	return nil, ErrUsernameConflict
}

func (s *UserService) Login(ctx context.Context, username, password string) (string, error) {
	user, err := s.dao.FindUserByName(username)
	if err != nil {
		return "", fmt.Errorf("查询用户失败: %w", err)
	}
	if user == nil {
		return "", ErrLoginFailed
	}

	if !util.CheckPassword(password, user.Password) {
		return "", ErrLoginFailed
	}

	token, err := util.GenerateToken(user.ID)
	if err != nil {
		return "", fmt.Errorf("生成token失败: %w", err)
	}
	return token, nil
}
