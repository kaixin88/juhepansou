package subscription

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/store"
	"github.com/kaixin88/qidianpansou/internal/verifier"
)

func TestAddSameShareLinkUpdatesExistingBookmark(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "bookmarks.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	m := NewManager(st, nil, nil)
	ctx := context.Background()

	first, err := m.AddOrUpdateLink(ctx, model.LinkSubscription{
		URL:       "https://pan.quark.cn/s/abc123",
		Title:     "原始标题",
		GroupName: "剧集",
		Note:      "4K",
		AutoCheck: true,
	}, false)
	if err != nil {
		t.Fatalf("first save: %v", err)
	}
	second, err := m.AddOrUpdateLink(ctx, model.LinkSubscription{
		URL:       "https://pan.quark.cn/s/abc123",
		Title:     "新的标题",
		GroupName: "",
		Note:      "",
		AutoCheck: true,
	}, false)
	if err != nil {
		t.Fatalf("second save: %v", err)
	}
	list, err := st.ListLinkSubscriptions()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].ID != first.ID || second.ID != first.ID {
		t.Fatalf("same share link must update one bookmark, got %d items (%+v / %+v)", len(list), first, second)
	}
	if list[0].Title != "新的标题" {
		t.Fatalf("new non-empty title should update, got %q", list[0].Title)
	}
	if list[0].GroupName != "剧集" || list[0].Note != "4K" {
		t.Fatalf("blank group/note must preserve existing values, got group=%q note=%q", list[0].GroupName, list[0].Note)
	}
}

func TestDescribeLinkUpdate(t *testing.T) {
	prev := model.LinkSubscription{
		Status:         model.StatusValid,
		LastCheckedAt:  "2026-12-22T10:00:00+08:00",
		ContentSig:     "sig-a",
		ContentSummary: "2 个文件 · 200 MB",
	}

	// Unchanged content/status → no update.
	if got := DescribeLinkUpdate(prev, model.ResourceLink{Status: model.StatusValid}, verifier.ContentInfo{Sig: "sig-a", Summary: prev.ContentSummary}); got != "" {
		t.Fatalf("expected no update, got %q", got)
	}

	// First check only establishes a baseline.
	first := model.LinkSubscription{Status: model.StatusUnchecked}
	if got := DescribeLinkUpdate(first, model.ResourceLink{Status: model.StatusValid}, verifier.ContentInfo{Sig: "sig-a"}); got != "" {
		t.Fatalf("first check must not report an update, got %q", got)
	}

	// Share content changed (e.g. new episode added).
	got := DescribeLinkUpdate(prev, model.ResourceLink{Status: model.StatusValid}, verifier.ContentInfo{Sig: "sig-b", Summary: "3 个文件 · 300 MB"})
	if !strings.Contains(got, "分享内容有更新") || !strings.Contains(got, "2 个文件 · 200 MB → 3 个文件 · 300 MB") {
		t.Fatalf("content change not detected: %q", got)
	}

	// Link became invalid.
	got = DescribeLinkUpdate(prev, model.ResourceLink{Status: model.StatusInvalid}, verifier.ContentInfo{})
	if !strings.Contains(got, "失效") {
		t.Fatalf("invalid transition not detected: %q", got)
	}

	// Transient unknown must not trigger a false update alarm.
	got = DescribeLinkUpdate(prev, model.ResourceLink{Status: model.StatusUnknown}, verifier.ContentInfo{})
	if got != "" {
		t.Fatalf("transient unknown should not alert, got %q", got)
	}

	// Dead link recovered.
	dead := prev
	dead.Status = model.StatusInvalid
	got = DescribeLinkUpdate(dead, model.ResourceLink{Status: model.StatusValid}, verifier.ContentInfo{})
	if !strings.Contains(got, "恢复") {
		t.Fatalf("recovery not detected: %q", got)
	}
}

func TestNormalizeCheckedLinkWithSavedPwd(t *testing.T) {
	res := normalizeCheckedLink(model.ResourceLink{Status: model.StatusPwdRequired, StatusMsg: "需提取码（已附带）"}, "8888")
	if res.Status != model.StatusValid || !strings.Contains(res.StatusMsg, "有效") {
		t.Fatalf("saved pwd should normalize to valid, got %+v", res)
	}
	prev := model.LinkSubscription{Status: model.StatusValid, LastCheckedAt: "2026-12-22T10:00:00+08:00"}
	if note := DescribeLinkUpdate(prev, res, verifier.ContentInfo{}); note != "" {
		t.Fatalf("normalized saved-pwd result must not alert, got %q", note)
	}
	// Without a passcode the link genuinely needs one.
	res = normalizeCheckedLink(model.ResourceLink{Status: model.StatusPwdRequired}, "")
	if res.Status != model.StatusPwdRequired {
		t.Fatalf("no pwd should stay pwd_required, got %s", res.Status)
	}
}
