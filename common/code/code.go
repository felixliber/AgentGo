package code

type Code int64

const (
	CodeSuccess        Code = 1000
	CodeInvalidParam   Code = 2001
	CodeEmailInvalid   Code = 2002
	CodeCaptchaInvalid Code = 2003
	CodeUserExist      Code = 2004
	CodeLoginFailed    Code = 2005
	CodeUnauthorized      Code = 2006
	CodeSessionNotFound   Code = 2007
	CodeSessionForbidden  Code = 2008
	CodeServerBusy        Code = 4001
	CodeSendCaptcha    Code = 4002
	CodeRegisterFailed Code = 4003
	CodeImageInvalid   Code = 4004
)

var msg = map[Code]string{
	CodeSuccess:        "success",
	CodeInvalidParam:   "请求参数错误",
	CodeEmailInvalid:   "邮箱格式错误",
	CodeCaptchaInvalid: "验证码错误或已过期",
	CodeUserExist:      "该邮箱已注册",
	CodeLoginFailed:    "账号或密码错误",
	CodeUnauthorized:     "未授权或token无效",
	CodeSessionNotFound:  "会话不存在",
	CodeSessionForbidden: "无权访问该会话",
	CodeServerBusy:       "服务器繁忙",
	CodeSendCaptcha:    "验证码发送失败",
	CodeRegisterFailed: "注册失败",
	CodeImageInvalid:   "图片格式或大小不合法",
}

func (c Code) Msg() string {
	if v, ok := msg[c]; ok {
		return v
	}
	return msg[CodeServerBusy]
}
