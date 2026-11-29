package feishu_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"clipkb/internal/config"
	"clipkb/internal/feishu"
	"clipkb/internal/obsidian"
)

func TestFeishuWikiAutoFolderAndDocxCreation(t *testing.T) {
	var (
		mu             sync.Mutex
		createdNodes   []map[string]string
		writtenDocIDs  []string
		nodeSeq        int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()

		switch {
		case strings.HasSuffix(r.URL.Path, "/tenant_access_token/internal"):
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"tok_wiki","expire":7200}`))

		case r.Method == http.MethodGet && r.URL.Path == "/open-apis/wiki/v2/spaces":
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"space_id":"spc_auto_1","name":"我的个人知识库"}]}}`))

		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/nodes"):
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[]}}`))

		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/nodes"):
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			nodeSeq++
			nt := fmt.Sprintf("wikcn_%d", nodeSeq)
			ot := fmt.Sprintf("doxcn_%d", nodeSeq)
			createdNodes = append(createdNodes, map[string]string{
				"title":  req["title"],
				"parent": req["parent_node_token"],
				"node":   nt,
				"doc":    ot,
			})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"node": map[string]any{
						"node_token": nt,
						"obj_token":  ot,
						"title":      req["title"],
					},
				},
			})

		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/open-apis/docx/v1/documents/"):
			writtenDocIDs = append(writtenDocIDs, r.URL.Path)
			_, _ = w.Write([]byte(`{"code":0}`))

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	vault, err := obsidian.NewVault(t.TempDir(), "00-Inbox", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	n1, _ := vault.AddInbox("第一篇 Go 并发笔记内容", "Test", nil)
	n1, _ = vault.OrganizeNote(n1, obsidian.OrganizeResult{
		Title:    "Go 并发实战",
		Category: "技术笔记",
		Tags:     []string{"go"},
		Summary:  "总结 Go 并发模式",
	})
	n2, _ := vault.AddInbox("第二篇同分类笔记内容", "Test", nil)
	n2, _ = vault.OrganizeNote(n2, obsidian.OrganizeResult{
		Title:    "Linux 性能调优",
		Category: "技术笔记",
		Tags:     []string{"linux"},
		Summary:  "总结 Linux 调优",
	})

	cli := feishu.NewClient(config.FeishuConfig{
		Domain:      srv.URL,
		AppID:       "cli_wiki_test",
		AppSecret:   "sec_wiki_test",
		WikiEnabled: true,
		WikiSpaceID: "", // empty -> must auto-discover spc_auto_1!
		AutoSync:    true,
	})

	nt1, doc1, created1, err := cli.SyncNoteToWiki(context.Background(), n1)
	if err != nil || !created1 || nt1 == "" || doc1 == "" {
		t.Fatalf("SyncNoteToWiki n1 failed: nt=%q doc=%q created=%v err=%v", nt1, doc1, created1, err)
	}
	nt2, doc2, created2, err := cli.SyncNoteToWiki(context.Background(), n2)
	if err != nil || !created2 || nt2 == "" || doc2 == "" {
		t.Fatalf("SyncNoteToWiki n2 failed: nt=%q doc=%q created=%v err=%v", nt2, doc2, created2, err)
	}

	mu.Lock()
	defer mu.Unlock()
	// Expect exactly 3 nodes created: 1 category folder ("技术笔记") + 2 child docs under it!
	if len(createdNodes) != 3 {
		t.Fatalf("expected 3 created nodes (1 category + 2 docs), got %+v", createdNodes)
	}
	catToken := createdNodes[0]["node"]
	if createdNodes[0]["title"] != "技术笔记" || createdNodes[0]["parent"] != "" {
		t.Fatalf("expected first node to be top-level category 技术笔记, got %+v", createdNodes[0])
	}
	if createdNodes[1]["parent"] != catToken || createdNodes[2]["parent"] != catToken {
		t.Fatalf("expected both docs to be children of category %s, got %+v", catToken, createdNodes)
	}
	if len(writtenDocIDs) != 2 {
		t.Fatalf("expected 2 Docx block writes, got %d", len(writtenDocIDs))
	}
}
