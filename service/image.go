package service

import (
	"AgentGo/common/llm"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
)

const (
	imageMaxSize   = 10 << 20 // 10MB
	imagePrompt    = "请详细描述这张图片的内容。"
)

var (
	ErrImageTooLarge   = errors.New("图片超过10MB限制")
	ErrImageTypeInvalid = errors.New("不支持的图片格式，仅支持 JPEG、PNG、GIF")
)

var allowedMIME = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/gif":  true,
}

type ImageService struct{}

func NewImageService() *ImageService {
	return &ImageService{}
}

// Recognize 校验图片并调用 GLM 多模态接口返回描述
func (s *ImageService) Recognize(ctx context.Context, file multipart.File, header *multipart.FileHeader) (string, error) {
	if header.Size > imageMaxSize {
		return "", ErrImageTooLarge
	}

	data, err := io.ReadAll(file)
	if err != nil {
		return "", fmt.Errorf("读取图片失败: %w", err)
	}

	mimeType := http.DetectContentType(data)
	if !allowedMIME[mimeType] {
		return "", ErrImageTypeInvalid
	}

	b64 := base64.StdEncoding.EncodeToString(data)
	desc, err := llm.DescribeImage(ctx, b64, mimeType, imagePrompt)
	if err != nil {
		return "", fmt.Errorf("图片识别失败: %w", err)
	}

	return desc, nil
}
