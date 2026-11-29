package ai_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"clipkb/internal/ai"
	"clipkb/internal/config"
	"clipkb/internal/obsidian"
)

func TestOrganizerWithMockLLM(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"role":    "assistant",
						"content": "```json\n{\"title\":\"Go 交叉编译指南\",\"category\":\"01-Tech\",\"tags\":[\"golang\",\"build\"],\"summary\":\"使用 CGO_ENABLED=0 可直接编译 Windows 与 Linux 二进制。\",\"related\":[\"Go语言\"]}\n```",
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	vault, err := obsidian.NewVault(t.TempDir(), "00-Inbox", []string{"01-Tech", "02-Work"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vault.AddInbox("CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/clipkb", "Terminal", nil); err != nil {
		t.Fatal(err)
	}

	org := ai.NewOrganizer(config.AIConfig{
		Enabled:    true,
		BaseURL:    srv.URL,
		APIKey:     "test-key",
		Model:      "qwen-test",
		TimeoutSec: 10,
	})

	count, errs := org.OrganizeInbox(context.Background(), vault, nil)
	if len(errs) != 0 || count != 1 {
		t.Fatalf("expected 1 organized, 0 errs; got count=%d errs=%v", count, errs)
	}

	orgNotes, err := vault.ListOrganized()
	if err != nil || len(orgNotes) != 1 {
		t.Fatalf("expected 1 organized note, got %d", len(orgNotes))
	}
	if orgNotes[0].Title != "Go 交叉编译指南" || orgNotes[0].Category != "01-Tech" {
		t.Fatalf("unexpected organized result: %+v", orgNotes[0])
	}
	pending, _ := vault.ListInbox()
	if len(pending) != 0 {
		t.Fatalf("expected 0 pending inbox notes, got %d", len(pending))
	}
}
