package handler

import "AgentGo/common/code"

type Response struct {
	StatusCode code.Code `json:"status_code"`
	StatusMsg  string    `json:"status_msg,omitempty"`
}

func NewResponse(code code.Code) *Response {
	return &Response{
		StatusCode: code,
		StatusMsg:  code.Msg(),
	}
}

func Success() *Response {
	return NewResponse(code.CodeSuccess)
}

func Fail(c code.Code) *Response {
	return NewResponse(c)
}
