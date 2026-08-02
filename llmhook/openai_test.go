package llmhook

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewOpenAIHook_sendsCorrectRequestAndParsesResponse(t *testing.T) {
	var gotAuth, gotContentType, gotPath string
	var gotBody chatRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		// Response mengandung reasoning_content spt QWEN_PROXY nyata --
		// verifikasi field ini DIABAIKAN, cuma content yg dipakai.
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"id": "chatcmpl-test",
			"choices": [{
				"index": 0,
				"message": {
					"role": "assistant",
					"content": "Halo, apa kabar?",
					"reasoning_content": "user sedang menyapa, saya balas ramah"
				},
				"finish_reason": "stop"
			}]
		}`))
	}))
	defer srv.Close()

	hook := NewOpenAIHook(OpenAIConfig{
		BaseURL: srv.URL,
		APIKey:  "test-key-jangan-dicetak",
		Model:   "qwen3.7-plus",
	})

	history := []ChatMessage{
		{Role: "user", Content: "halo"},
		{Role: "assistant", Content: "hai"},
	}
	reply, err := hook(context.Background(), history, "apa kabar")
	if err != nil {
		t.Fatalf("hook: %v", err)
	}

	if reply != "Halo, apa kabar?" {
		t.Errorf("reply = %q, want %q (reasoning_content harus diabaikan)", reply, "Halo, apa kabar?")
	}
	if gotPath != "/v1/chat/completions" {
		t.Errorf("path = %q, want /v1/chat/completions", gotPath)
	}
	if gotAuth != "Bearer test-key-jangan-dicetak" {
		t.Errorf("Authorization header salah: %q", gotAuth)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if gotBody.Model != "qwen3.7-plus" {
		t.Errorf("request model = %q, want qwen3.7-plus", gotBody.Model)
	}
	wantMessages := []chatMessage{
		{Role: "user", Content: "halo"},
		{Role: "assistant", Content: "hai"},
		{Role: "user", Content: "apa kabar"},
	}
	if len(gotBody.Messages) != len(wantMessages) {
		t.Fatalf("jumlah messages = %d, want %d", len(gotBody.Messages), len(wantMessages))
	}
	for i, m := range wantMessages {
		if gotBody.Messages[i] != m {
			t.Errorf("messages[%d] = %+v, want %+v", i, gotBody.Messages[i], m)
		}
	}
}

func TestNewOpenAIHook_nonOKStatusReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"invalid api key"}`))
	}))
	defer srv.Close()

	hook := NewOpenAIHook(OpenAIConfig{BaseURL: srv.URL, APIKey: "wrong", Model: "m"})
	_, err := hook(context.Background(), nil, "halo")
	if err == nil {
		t.Fatal("HTTP 401 seharusnya menghasilkan error, bukan nil")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Errorf("error seharusnya menyebut status code 401: %v", err)
	}
}

func TestNewOpenAIHook_emptyChoicesReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[]}`))
	}))
	defer srv.Close()

	hook := NewOpenAIHook(OpenAIConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	_, err := hook(context.Background(), nil, "halo")
	if err == nil {
		t.Fatal("response tanpa choices seharusnya error, bukan nil")
	}
}

func TestNewOpenAIHook_respectsContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.Write([]byte(`{"choices":[{"message":{"content":"terlambat"}}]}`))
	}))
	defer srv.Close()

	hook := NewOpenAIHook(OpenAIConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	_, err := hook(ctx, nil, "halo")
	if err == nil {
		t.Fatal("ctx timeout seharusnya menghasilkan error, bukan nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error seharusnya wrap context.DeadlineExceeded, got: %v", err)
	}
}
