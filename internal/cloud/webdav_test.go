package cloud_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"clipkb/internal/cloud"
	"clipkb/internal/config"
	"clipkb/internal/obsidian"
)

func TestWebDAVSyncExcludesInboxAndIsIncremental(t *testing.T) {
	var (
		mu      sync.Mutex
		putURLs []string
		mkcols  []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "user" || p != "pass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "PROPFIND":
			w.WriteHeader(http.StatusMultiStatus)
		case "MKCOL":
			mkcols = append(mkcols, r.URL.Path)
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			_, _ = io.ReadAll(r.Body)
			putURLs = append(putURLs, r.URL.Path)
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	vault, err := obsidian.NewVault(t.TempDir(), "00-Inbox", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	// 1. Add an inbox note (MUST NOT be uploaded)
	if _, err := vault.AddInbox("这条在 Inbox 里的草稿不应该同步到 WebDAV", "Test", nil); err != nil {
		t.Fatal(err)
	}
	// 2. Add & organize a note into a real category folder (MUST be uploaded)
	n2, err := vault.AddInbox("WebDAV 同步测试正式内容", "Test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vault.OrganizeNote(n2, obsidian.OrganizeResult{
		Title:    "WebDAV同步指南",
		Category: "技术笔记",
		Tags:     []string{"webdav"},
		Summary:  "测试 WebDAV 同步",
	}); err != nil {
		t.Fatal(err)
	}

	cli := cloud.NewWebDAVClient(config.WebDAVConfig{
		Enabled:  true,
		URL:      srv.URL + "/dav/kb",
		Username: "user",
		Password: "pass",
		AutoSync: true,
	})

	if err := cli.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection failed: %v", err)
	}

	uploaded, skipped, errs := cli.SyncVaultOrganized(context.Background(), vault)
	if len(errs) != 0 {
		t.Fatalf("unexpected sync errors: %v", errs)
	}
	if uploaded < 1 {
		t.Fatalf("expected >=1 uploaded file, got uploaded=%d skipped=%d", uploaded, skipped)
	}

	mu.Lock()
	for _, u := range putURLs {
		if strings.Contains(u, "00-Inbox") {
			t.Fatalf("Inbox file must NEVER be uploaded to WebDAV, got %s", u)
		}
	}
	mu.Unlock()

	// Second run should skip unchanged files incrementally
	uploaded2, skipped2, errs2 := cli.SyncVaultOrganized(context.Background(), vault)
	if len(errs2) != 0 || uploaded2 != 0 || skipped2 < 1 {
		t.Fatalf("expected incremental skip on 2nd run, got uploaded=%d skipped=%d errs=%v", uploaded2, skipped2, errs2)
	}
}
