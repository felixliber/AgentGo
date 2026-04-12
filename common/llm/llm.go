package llm

import (
	"AgentGo/config"
	"context"

	openai "github.com/sashabaranov/go-openai"
)

var client *openai.Client

func Init() {
	cfg := config.GLM
	clientConfig := openai.DefaultConfig(cfg.APIKey)
	clientConfig.BaseURL = cfg.BaseURL
	client = openai.NewClientWithConfig(clientConfig)
}

// Chat 同步调用，返回完整回复内容
func Chat(ctx context.Context, messages []openai.ChatCompletionMessage) (string, error) {
	resp, err := client.CreateChatCompletion(ctx, openai.ChatCompletionRequest{
		Model:    config.GLM.Model,
		Messages: messages,
	})
	if err != nil {
		return "", err
	}
	return resp.Choices[0].Message.Content, nil
}

// ChatStream 流式调用，返回 stream 由调用方逐块读取
func ChatStream(ctx context.Context, messages []openai.ChatCompletionMessage) (*openai.ChatCompletionStream, error) {
	return client.CreateChatCompletionStream(ctx, openai.ChatCompletionRequest{
		Model:    config.GLM.Model,
		Messages: messages,
		Stream:   true,
	})
}

// DescribeImage 多模态调用，传入 base64 编码的图片数据和 MIME 类型，返回图片描述
func DescribeImage(ctx context.Context, base64Data, mimeType, prompt string) (string, error) {
	dataURI := "data:" + mimeType + ";base64," + base64Data
	resp, err := client.CreateChatCompletion(ctx, openai.ChatCompletionRequest{
		Model: config.GLM.VisionModel,
		Messages: []openai.ChatCompletionMessage{
			{
				Role: openai.ChatMessageRoleUser,
				MultiContent: []openai.ChatMessagePart{
					{
						Type: openai.ChatMessagePartTypeImageURL,
						ImageURL: &openai.ChatMessageImageURL{
							URL: dataURI,
						},
					},
					{
						Type: openai.ChatMessagePartTypeText,
						Text: prompt,
					},
				},
			},
		},
	})
	if err != nil {
		return "", err
	}
	return resp.Choices[0].Message.Content, nil
}
