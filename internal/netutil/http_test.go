package netutil

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/kaixin88/qidianpansou/internal/model"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFallbackTransportRetriesWithBody(t *testing.T) {
	primaryErr := errors.New("primary unavailable")
	primaryCalls, fallbackCalls := 0, 0
	primary := roundTripFunc(func(*http.Request) (*http.Response, error) {
		primaryCalls++
		return nil, primaryErr
	})
	var gotBody string
	fallback := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		fallbackCalls++
		b, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatalf("read replay body: %v", err)
		}
		gotBody = string(b)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("ok")),
			Request:    req,
		}, nil
	})
	tr := &fallbackTransport{primary: primary, fallback: fallback}
	req, _ := http.NewRequest(http.MethodPost, "https://example.com/probe", strings.NewReader("payload"))
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("unexpected fallback error: %v", err)
	}
	defer resp.Body.Close()
	if primaryCalls != 1 || fallbackCalls != 1 || gotBody != "payload" {
		t.Fatalf("unexpected fallback state: primary=%d fallback=%d body=%q", primaryCalls, fallbackCalls, gotBody)
	}
}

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

func TestParseShareURLRejectsMagnet(t *testing.T) {
	p := ParseShareURL("magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567")
	if p.Platform != "" || p.ShareID != "" || p.URL != "" {
		t.Fatalf("magnet link must not be parsed as a share link: %+v", p)
	}
	if !IsMagnetURL(" MAGNET:?xt=urn:btih:abc ") || IsMagnetURL("https://pan.quark.cn/s/abc") {
		t.Fatalf("magnet URL detection failed")
	}
	if !IsMagnetLabel("磁力链接") || !IsMagnetLabel("bt") || IsMagnetLabel("quark") {
		t.Fatalf("magnet label detection failed")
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
