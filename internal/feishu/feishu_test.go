package feishu_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"clipkb/internal/config"
	"clipkb/internal/feishu"
	"clipkb/internal/obsidian"
)

func TestFeishuWebhookChallengeAndBotFlow(t *testing.T) {
	var (
		mu          sync.Mutex
		repliedBody string
	)
	mockAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/tenant_access_token/internal"):
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"tok_123","expire":7200}`))
		case strings.Contains(r.URL.Path, "/bitable/v1/apps/"):
			_, _ = w.Write([]byte(`{"code":0,"data":{"record":{"record_id":"rec_999"}}}`))
		case strings.Contains(r.URL.Path, "/im/v1/messages/"):
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			repliedBody = body["content"]
			mu.Unlock()
			_, _ = w.Write([]byte(`{"code":0}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockAPI.Close()

	vault, err := obsidian.NewVault(t.TempDir(), "00-Inbox", []string{"01-Tech"}, false)
	if err != nil {
		t.Fatal(err)
	}

	cli := feishu.NewClient(config.FeishuConfig{
		AppID:             "cli_test",
		AppSecret:         "sec_test",
		VerificationToken: "verify_ok",
		BitableAppToken:   "app_tok",
		BitableTableID:    "tbl_1",
		AutoSync:          true,
	})
	cli.SetAPIBase(mockAPI.URL)

	// 1. Test Bitable sync
	note, err := vault.AddInbox("Obsidian 支持双链和本地 Markdown 存储。", "Test", nil)
	if err != nil {
		t.Fatal(err)
	}
	recID, err := cli.SyncNoteToBitable(context.Background(), note)
	if err != nil || recID != "rec_999" {
		t.Fatalf("expected rec_999, got %q (err=%v)", recID, err)
	}

	// 2. Test Bot URL verification
	bot := feishu.NewBotHandler(cli, vault, nil)
	req := httptest.NewRequest(http.MethodPost, "/feishu/webhook", bytes.NewBufferString(`{"type":"url_verification","token":"verify_ok","challenge":"abc123"}`))
	rec := httptest.NewRecorder()
	bot.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "abc123") {
		t.Fatalf("challenge failed: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. Test Bot /s search command
	searchEvent := `{"header":{"event_type":"im.message.receive_v1","token":"verify_ok"},"event":{"message":{"message_id":"om_1","message_type":"text","content":"{\"text\":\"/s Obsidian\"}"}}}`
	req2 := httptest.NewRequest(http.MethodPost, "/feishu/webhook", bytes.NewBufferString(searchEvent))
	rec2 := httptest.NewRecorder()
	bot.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec2.Code)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := repliedBody
		mu.Unlock()
		if strings.Contains(got, "Obsidian") {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("expected Feishu bot search card reply containing Obsidian, got: %q", repliedBody)
}
