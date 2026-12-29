package verifier

import (
	"context"
	"testing"

	"juhe-pan-search/internal/model"
)

func TestMagnetValidation(t *testing.T) {
	e := NewEngine(nil, "", true)
	validMag := e.VerifyLink(context.Background(), model.ResourceLink{
		Platform: model.PlatformMagnet,
		URL:      "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567",
	}, true)
	if validMag.Status != model.StatusUnknown {
		t.Fatalf("expected unknown for valid magnet (no central server), got %s", validMag.Status)
	}
	badMag := e.VerifyLink(context.Background(), model.ResourceLink{
		Platform: model.PlatformMagnet,
		URL:      "magnet:?broken",
	}, true)
	if badMag.Status != model.StatusInvalid {
		t.Fatalf("expected invalid for malformed magnet, got %s", badMag.Status)
	}
}

func TestLinkCacheKeyIsolatesPasscodes(t *testing.T) {
	base := model.ResourceLink{
		Platform: model.PlatformBaidu,
		URL:      "https://pan.baidu.com/s/1abc",
		ShareID:  "abc",
		Status:   model.StatusUnchecked,
	}
	withPwd := base
	withPwd.Pwd = "1234"

	if linkCacheKey(base) == linkCacheKey(withPwd) {
		t.Fatalf("links with different passcodes must not share a cache bucket")
	}
}

func TestBaiduDeadPageSignals(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{name: "title dead", body: "<title>百度网盘-链接不存在</title>", want: true},
		{name: "title dead with generic share context", body: `<title>百度网盘-链接不存在</title><script>locals.mset({"shareid":"123","share_uk":"456"})</script>`, want: true},
		{name: "error page", body: "该分享已删除或已取消", want: true},
		{name: "valid page", body: `<title>某资源</title>`, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := baiduDeadPage("https://pan.baidu.com/s/1abc", tc.body); got != tc.want {
				t.Fatalf("baiduDeadPage() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestQuarkListFingerprintDetectsNewFiles(t *testing.T) {
	base := []any{
		map[string]any{"file_name": "EP01.mp4", "size": float64(100), "file_type": float64(1)},
		map[string]any{"file_name": "EP02.mp4", "size": float64(120), "file_type": float64(1)},
	}
	sig1, sum1 := quarkListFingerprint(base, 2)
	sig1b, _ := quarkListFingerprint(base, 2)
	if sig1 == "" || sig1 != sig1b {
		t.Fatalf("fingerprint must be stable: %q vs %q", sig1, sig1b)
	}
	added := append(append([]any{}, base...), map[string]any{"file_name": "EP03.mp4", "size": float64(150), "file_type": float64(1)})
	sig2, sum2 := quarkListFingerprint(added, 3)
	if sig2 == sig1 {
		t.Fatalf("adding a file must change the fingerprint")
	}
	if sum1 == sum2 {
		t.Fatalf("summary should reflect new file count: %q vs %q", sum1, sum2)
	}
}

func TestBaiduListFingerprintDetectsChanges(t *testing.T) {
	base := []any{
		map[string]any{"server_filename": "剧集", "size": float64(1024), "isdir": float64(0), "server_mtime": float64(1700000000)},
	}
	sig1, _ := baiduListFingerprint(base)
	changed := []any{
		map[string]any{"server_filename": "剧集", "size": float64(1024), "isdir": float64(0), "server_mtime": float64(1700000100)},
	}
	sig2, _ := baiduListFingerprint(changed)
	if sig1 == "" || sig1 == sig2 {
		t.Fatalf("modified file metadata must change the baidu fingerprint: %q vs %q", sig1, sig2)
	}
}

func TestRecordContentUpdatedAt(t *testing.T) {
	ctx, info := withContentInfo(context.Background())
	// Quark-style millisecond timestamp: 2026-12-19 18:46:20 Beijing time.
	recordContentUpdatedAt(ctx, 1797677180490)
	if info.UpdatedAt != "2026-12-19 18:46:20" {
		t.Fatalf("unexpected quark updated_at: %q", info.UpdatedAt)
	}
	// Older value must not override a newer timestamp.
	recordContentUpdatedAt(ctx, 1700000000)
	if info.UpdatedAt != "2026-12-19 18:46:20" {
		t.Fatalf("older timestamp overwrote newer value: %q", info.UpdatedAt)
	}
	ctx2, info2 := withContentInfo(context.Background())
	// Baidu-style seconds timestamp: 2023-11-14 22:13:20 UTC -> 2023-11-15 06:13:20 CST.
	recordContentUpdatedAt(ctx2, 1700000000)
	if info2.UpdatedAt != "2023-11-15 06:13:20" {
		t.Fatalf("unexpected baidu updated_at: %q", info2.UpdatedAt)
	}
}

func TestLatestListTimestamp(t *testing.T) {
	list := []any{
		map[string]any{"updated_at": float64(1796671349273), "last_update_at": float64(1796671349273)},
		map[string]any{"updated_at": float64(1797677180490)},
	}
	if got := latestListTimestamp(list, "updated_at", "last_update_at"); got != 1797677180490 {
		t.Fatalf("latestListTimestamp() = %d", got)
	}
}
