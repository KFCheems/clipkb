package obsidian_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"clipkb/internal/obsidian"
	"clipkb/internal/search"
)

func TestVaultInboxOrganizeAndSearch(t *testing.T) {
	dir := t.TempDir()
	vault, err := obsidian.NewVault(dir, "00-Inbox", []string{"01-Tech", "02-Work"}, true)
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}

	note, err := vault.AddInbox("Tailscale P2P 连接异常时可以通过重启 tailscaled 或检查防火墙端口恢复。", "Firefox", []string{"network"})
	if err != nil {
		t.Fatalf("AddInbox: %v", err)
	}
	if note.Status != "inbox" {
		t.Fatalf("expected status inbox, got %s", note.Status)
	}

	inbox, err := vault.ListInbox()
	if err != nil || len(inbox) != 1 {
		t.Fatalf("expected 1 inbox note, got %d (err=%v)", len(inbox), err)
	}

	// Search before organization
	hits := search.Search(inbox, "Tailscale 恢复", "", "", 5)
	if len(hits) != 1 || hits[0].Note.ID != note.ID {
		t.Fatalf("expected search hit for inbox note, got %+v", hits)
	}

	// Organize note
	org, err := vault.OrganizeNote(note, obsidian.OrganizeResult{
		Title:    "Tailscale P2P 连接排查方法",
		Category: "01-Tech",
		Tags:     []string{"tailscale", "network"},
		Summary:  "记录 Tailscale P2P 故障恢复思路。",
		Related:  []string{"Tailscale", "内网穿透"},
	})
	if err != nil {
		t.Fatalf("OrganizeNote: %v", err)
	}
	if org.Status != "organized" || org.Category != "01-Tech" {
		t.Fatalf("unexpected organized note: %+v", org)
	}

	// Verify original inbox file is PRESERVED verbatim and marked status=processed
	rawInbox, err := os.ReadFile(note.AbsPath)
	if err != nil {
		t.Fatalf("expected original inbox file to be preserved: %v", err)
	}
	if !strings.Contains(string(rawInbox), "status: processed") || !strings.Contains(string(rawInbox), "archived_to:") {
		t.Fatalf("expected original inbox file to be marked processed with archived_to, got:\n%s", string(rawInbox))
	}
	// Pending inbox should now be empty
	pendingInbox, err := vault.ListInbox()
	if err != nil || len(pendingInbox) != 0 {
		t.Fatalf("expected 0 pending inbox notes after organizing, got %d (err=%v)", len(pendingInbox), err)
	}
	mocBytes, err := os.ReadFile(filepath.Join(dir, "01-Tech", "_Index.md"))
	if err != nil || !strings.Contains(string(mocBytes), "[[Tailscale P2P 连接排查方法]]") {
		t.Fatalf("expected MOC index to contain wikilink, got: %s (err=%v)", string(mocBytes), err)
	}

	// Verify re-reading from disk preserves frontmatter & summary
	all, err := vault.ListNotes()
	if err != nil || len(all) != 2 {
		t.Fatalf("expected 1 total note, got %d (err=%v)", len(all), err)
	}
	// Verify DiscoverCategories & ListOrganized strictly exclude Inbox
	if _, err := vault.AddInbox("另一条未整理的草稿", "Test", nil); err != nil {
		t.Fatal(err)
	}
	orgOnly, err := vault.ListOrganized()
	if err != nil || len(orgOnly) != 1 || orgOnly[0].Category != "01-Tech" {
		t.Fatalf("ListOrganized should exclude Inbox, got %+v (err=%v)", orgOnly, err)
	}
	cats := vault.DiscoverCategories()
	if len(cats) != 1 || cats[0] != "01-Tech" {
		t.Fatalf("DiscoverCategories should exclude Inbox and return [01-Tech], got %+v", cats)
	}
	if orgOnly[0].Summary != "记录 Tailscale P2P 故障恢复思路。" {
		t.Fatalf("summary mismatch: %q", all[0].Summary)
	}
}
