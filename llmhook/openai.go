package llmhook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// defaultTimeout: batas waktu satu panggilan chat-completion — cukup
// longgar utk model reasoning (lihat komentar chatResponse.Content soal
// reasoning_content) tapi tetap terbatas krn talk-mode menunggu balasan
// ini sebelum TTS bisa mulai (lihat talkmode/turn.go's RunTurn).
const defaultTimeout = 30 * time.Second

// OpenAIConfig: parameter client HTTP OpenAI-compatible chat-completions.
type OpenAIConfig struct {
	BaseURL string // mis. https://qwenapi.wibudev.com (TANPA trailing /v1/chat/completions)
	APIKey  string
	Model   string
	Timeout time.Duration // 0 = defaultTimeout
}

// chatRequest & chatResponse: subset field format OpenAI chat-completions
// yg dipakai — diverifikasi LANGSUNG thd endpoint QWEN_PROXY nyata (bukan
// asumsi dari dokumentasi), termasuk field reasoning_content yg model
// reasoning (mis. Qwen3.7) sertakan di response tapi SENGAJA diabaikan di
// sini — cuma message.content yg diucapkan via TTS, reasoning_content itu
// "pikiran" internal model, bukan balasan utk user.
type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
			// ReasoningContent SENGAJA tidak dipetakan -- lihat komentar tipe.
		} `json:"message"`
	} `json:"choices"`
}

// NewOpenAIHook membuat llmhook.Hook yg memanggil POST
// {BaseURL}/v1/chat/completions format OpenAI chat-completions standar.
// Cocok utk proxy OpenAI-compatible apa pun (qwen-proxy, claude-proxy milik
// user, dst) — sesuai desain llmhook.Hook: satu titik ekstensi generik,
// bukan spesifik satu vendor.
func NewOpenAIHook(cfg OpenAIConfig) Hook {
	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = defaultTimeout
	}
	client := &http.Client{Timeout: timeout}

	return func(ctx context.Context, history []ChatMessage, transcript string) (string, error) {
		messages := make([]chatMessage, 0, len(history)+1)
		for _, m := range history {
			messages = append(messages, chatMessage{Role: m.Role, Content: m.Content})
		}
		messages = append(messages, chatMessage{Role: "user", Content: transcript})

		reqBody, err := json.Marshal(chatRequest{Model: cfg.Model, Messages: messages})
		if err != nil {
			return "", fmt.Errorf("llmhook: marshal request: %w", err)
		}

		url := cfg.BaseURL + "/v1/chat/completions"
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
		if err != nil {
			return "", fmt.Errorf("llmhook: buat request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey) // JANGAN log/cetak header ini (Rule 7)

		resp, err := client.Do(req)
		if err != nil {
			return "", fmt.Errorf("llmhook: request ke %s: %w", cfg.BaseURL, err)
		}
		defer resp.Body.Close()

		body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024)) // cap 64KB, cukup utk error body/balasan wajar
		if err != nil {
			return "", fmt.Errorf("llmhook: baca response: %w", err)
		}

		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("llmhook: HTTP %d dari %s: %s", resp.StatusCode, cfg.BaseURL, string(body))
		}

		var parsed chatResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			return "", fmt.Errorf("llmhook: parse response: %w", err)
		}
		if len(parsed.Choices) == 0 {
			return "", fmt.Errorf("llmhook: response tanpa choices (model=%s)", cfg.Model)
		}
		return parsed.Choices[0].Message.Content, nil
	}
}
