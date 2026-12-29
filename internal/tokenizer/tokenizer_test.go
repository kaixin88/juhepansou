package tokenizer

import (
	"testing"
)

func TestQueryTokensDictAndFallback(t *testing.T) {
	tk := New("三年级\n语文上册\n五三天天练\n数学")

	toks := tk.QueryTokensEx("三年级语文上册")
	if len(toks) == 0 {
		t.Fatal("expected tokens, got empty")
	}
	foundDict := map[string]bool{}
	foundSubBigram := false
	for _, qt := range toks {
		if qt.Kind == "d" {
			foundDict[qt.Token] = true
		}
		if qt.Token == "语文" && qt.Slot == -1 {
			foundSubBigram = true
		}
	}
	if !foundDict["三年级"] || !foundDict["语文上册"] {
		t.Fatalf("expected dict matches 三年级 & 语文上册, got %+v", toks)
	}
	if !foundSubBigram {
		t.Fatalf("expected sub-bigram 语文 with slot -1, got %+v", toks)
	}
}

func TestASCIISplitAndGradeRange(t *testing.T) {
	tk := New("")
	toks := tk.QueryTokensEx("Photoshop2025 1-3年级")
	set := map[string]bool{}
	for _, qt := range toks {
		set[qt.Token] = true
	}
	for _, want := range []string{"photoshop2025", "photoshop", "2025", "一年级", "二年级", "三年级"} {
		if !set[want] {
			t.Fatalf("missing expected token %q in %+v", want, toks)
		}
	}
}

func TestBucketAndFormat(t *testing.T) {
	b := BucketForToken("语文", 2048)
	if b != int('语')%2048 {
		t.Fatalf("unexpected bucket %d", b)
	}
	if got := FormatBucket(42, 4); got != "0042" {
		t.Fatalf("expected 0042, got %s", got)
	}
	if got := FormatBucket(7, 3); got != "007" {
		t.Fatalf("expected 007, got %s", got)
	}
}
