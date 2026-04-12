package handler

import (
	"AgentGo/common/code"
	"AgentGo/common/logger"
	"AgentGo/service"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type ImageHandler struct {
	imageService *service.ImageService
}

func NewImageHandler(s *service.ImageService) *ImageHandler {
	return &ImageHandler{imageService: s}
}

func (h *ImageHandler) Recognize(c *gin.Context) {
	userID := c.GetInt64("user_id")

	fileHeader, err := c.FormFile("image")
	if err != nil {
		c.JSON(http.StatusOK, Fail(code.CodeInvalidParam))
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		logger.Log.Error("打开上传文件失败", zap.Int64("user_id", userID), zap.Error(err))
		c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		return
	}
	defer file.Close()

	desc, err := h.imageService.Recognize(c.Request.Context(), file, fileHeader)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrImageTooLarge), errors.Is(err, service.ErrImageTypeInvalid):
			c.JSON(http.StatusOK, Fail(code.CodeImageInvalid))
		default:
			logger.Log.Error("图片识别失败", zap.Int64("user_id", userID), zap.Error(err))
			c.JSON(http.StatusOK, Fail(code.CodeServerBusy))
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status_code": code.CodeSuccess,
		"status_msg":  code.CodeSuccess.Msg(),
		"description": desc,
	})
}
