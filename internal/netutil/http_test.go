package netutil

import (
	"testing"

	"juhe-pan-search/internal/model"
)

func TestParseShareURLTianyiCodeIsNotPasscode(t *testing.T) {
	p := ParseShareURL("https://cloud.189.cn/web/share?code=Ab12Cd34")
	if p.Platform != model.PlatformTianyi {
		t.Fatalf("expected tianyi platform, got %q", p.Platform)
	}
	if p.ShareID != "Ab12Cd34" {
		t.Fatalf("expected share id Ab12Cd34, got %q", p.ShareID)
	}
	if p.Pwd != "" {
		t.Fatalf("share code must not be treated as passcode, got pwd=%q", p.Pwd)
	}
}

func TestParseShareURLKeepsBaiduPwd(t *testing.T) {
	p := ParseShareURL("https://pan.baidu.com/s/1kDYhVRLSh0gtEXGJpbZtWQ?pwd=yyds")
	if p.Platform != model.PlatformBaidu || p.ShareID != "kDYhVRLSh0gtEXGJpbZtWQ" {
		t.Fatalf("unexpected baidu parse: %+v", p)
	}
	if p.Pwd != "yyds" {
		t.Fatalf("expected pwd yyds, got %q", p.Pwd)
	}
	if p.URL != "https://pan.baidu.com/s/1kDYhVRLSh0gtEXGJpbZtWQ?pwd=yyds" {
		t.Fatalf("unexpected clean url: %q", p.URL)
	}
}