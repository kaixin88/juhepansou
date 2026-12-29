package aggregator

import (
	"strings"
	"testing"

	"github.com/kaixin88/qidianpansou/internal/model"
)

func TestMagnetLinksFilteredFromSearchResults(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{{
		SourceID:   "pan99",
		SourceType: model.SourceTypePan99,
		Items: []model.UnifiedResource{
			{
				ID:       "mixed",
				Title:    "测试资源合集",
				RawScore: 80,
				Sources:  []string{"pan99"},
				Links: []model.ResourceLink{
					{Platform: model.PlatformQuark, URL: "https://pan.quark.cn/s/keepme", ShareID: "keepme", Status: model.StatusValid},
					{Platform: "magnet", URL: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", Status: model.StatusValid},
				},
			},
			{
				ID:       "magnet-only",
				Title:    "测试资源磁力",
				RawScore: 80,
				Sources:  []string{"pan99"},
				Links: []model.ResourceLink{
					{Platform: "magnet", URL: "magnet:?xt=urn:btih:abcdef0123456789abcdef0123456789abcdef01", Status: model.StatusValid},
				},
			},
		},
	}}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "测试资源", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 1 {
		t.Fatalf("expected only the non-magnet card, got %d", len(resp.Items))
	}
	item := resp.Items[0]
	if len(item.Links) != 1 || item.Links[0].Platform != model.PlatformQuark {
		t.Fatalf("magnet link was not filtered out: %+v", item.Links)
	}
}

func TestMergeDedupAndOrder(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{
		{
			SourceID:   "pan666_web",
			SourceType: model.SourceTypePanSou,
			Items: []model.UnifiedResource{{
				ID:        "p1",
				Title:     "测试剧集4K全集",
				RawScore:  90,
				From99Pan: false,
				Sources:   []string{"pan666_web"},
				Links: []model.ResourceLink{{
					ID:       "l1",
					Platform: model.PlatformQuark,
					URL:      "https://pan.quark.cn/s/same123",
					ShareID:  "same123",
					Pwd:      "6666",
					Status:   model.StatusUnchecked,
					Sources:  []string{"pan666_web"},
				}},
			}},
		},
		{
			SourceID:   "99pan",
			SourceType: model.SourceTypePan99,
			Items: []model.UnifiedResource{{
				ID:        "s1",
				Title:     "测试剧集4K全集",
				RawScore:  80,
				From99Pan: true,
				Sources:   []string{"99pan"},
				Links: []model.ResourceLink{{
					ID:       "l1",
					Platform: model.PlatformQuark,
					URL:      "https://pan.quark.cn/s/same123",
					ShareID:  "same123",
					Status:   model.StatusValid,
					Sources:  []string{"99pan"},
				}},
			}, {
				ID:        "s2",
				Title:     "测试剧集另一条",
				RawScore:  80,
				From99Pan: false,
				Sources:   []string{"pan666_web"},
				Links: []model.ResourceLink{{
					ID:       "l2",
					Platform: model.PlatformBaidu,
					URL:      "https://pan.baidu.com/s/1other",
					ShareID:  "other",
					Status:   model.StatusValid,
					Sources:  []string{"pan666_web"},
				}},
			}},
		},
	}

	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "测试剧集", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 12)
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 merged cards, got %d", len(resp.Items))
	}
	top := resp.Items[0]
	if !top.From99Pan {
		t.Fatalf("unexpected first item: %+v", top)
	}
	if len(top.Sources) != 2 {
		t.Fatalf("expected consensus across 2 sources, got %+v", top.Sources)
	}
	if top.Links[0].Pwd != "6666" {
		t.Fatalf("expected merged pwd 6666, got %q", top.Links[0].Pwd)
	}
}

func TestTieBreakOrder(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{
		{
			SourceID: "ikantv",
			Items: []model.UnifiedResource{{
				ID:         "online-exact",
				Title:      "影视仓",
				RawScore:   80,
				BestStatus: model.StatusValid,
				Sources:    []string{"ikantv"},
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark,
					ShareID:  "online1",
					URL:      "https://pan.quark.cn/s/online1",
					Status:   model.StatusValid,
					Sources:  []string{"ikantv"},
				}},
			}},
		},
		{
			SourceID:   "99pan",
			SourceType: model.SourceTypePan99,
			Items: []model.UnifiedResource{{
				ID:         "pan99-match",
				Title:      "影视仓",
				RawScore:   80,
				From99Pan:  true,
				BestStatus: model.StatusValid,
				Sources:    []string{"99pan"},
				Links: []model.ResourceLink{{
					Platform: model.PlatformBaidu,
					ShareID:  "pan991",
					URL:      "https://pan.baidu.com/s/1pan991",
					Status:   model.StatusValid,
					Sources:  []string{"99pan"},
				}},
			}},
		},
	}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "影视仓", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 cards, got %+v", resp.Items)
	}
	if resp.Items[0].Score != resp.Items[1].Score {
		t.Fatalf("expected equal scores, got %.1f vs %.1f",
			resp.Items[0].Score, resp.Items[1].Score)
	}
	if !resp.Items[0].From99Pan {
		t.Fatalf("unexpected order: %q before %q", resp.Items[0].Title, resp.Items[1].Title)
	}
}

func TestOrderAcrossSources(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{
		{
			SourceID: "pansou_public",
			Items: []model.UnifiedResource{{
				ID:         "pansou-hq",
				Title:      "庆余年 第二季 (2024) 4K 全集 完结 杜比视界",
				RawScore:   100,
				BestStatus: model.StatusValid,
				Sources:    []string{"pansou_public"},
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark,
					ShareID:  "ps1",
					URL:      "https://pan.quark.cn/s/ps1",
					Status:   model.StatusValid,
					Sources:  []string{"pansou_public"},
				}},
			}},
		},
		{
			SourceID:   "99pan",
			SourceType: model.SourceTypePan99,
			Items: []model.UnifiedResource{{
				ID:         "pan99-plain",
				Title:      "庆余年第二季（2024）",
				RawScore:   80,
				From99Pan:  true,
				BestStatus: model.StatusUnchecked,
				Sources:    []string{"99pan"},
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark,
					ShareID:  "p99",
					URL:      "https://pan.quark.cn/s/p99",
					Status:   model.StatusUnchecked,
					Sources:  []string{"99pan"},
				}},
			}},
		},
	}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "庆余年", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 cards, got %+v", resp.Items)
	}
	if resp.Items[0].Score >= resp.Items[1].Score {
		t.Fatalf("unexpected scores: %.1f vs %.1f",
			resp.Items[0].Score, resp.Items[1].Score)
	}
	if !resp.Items[0].From99Pan {
		t.Fatalf("unexpected order: %q before %q", resp.Items[0].Title, resp.Items[1].Title)
	}
}

func TestRowRankOrdering(t *testing.T) {
	bestPansou := rowRank(100, 0, false)
	worstPan99 := rowRank(0, 5, true)
	if worstPan99 >= bestPansou {
		t.Fatalf("unexpected row rank ordering: %d vs %d", worstPan99, bestPansou)
	}
	if rowRank(90, 0, false) >= rowRank(50, 0, false) {
		t.Fatalf("unexpected row rank order")
	}
	if rowRank(90, 0, true) >= rowRank(50, 0, true) {
		t.Fatalf("unexpected row rank order")
	}
}

func TestAppTitleOrdering(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	mk := func(id, title string) model.SourceResult {
		return model.SourceResult{
			SourceID:   "99pan",
			SourceType: model.SourceTypePan99,
			Items: []model.UnifiedResource{{
				ID:         id,
				Title:      title,
				RawScore:   100,
				From99Pan:  true,
				BestStatus: model.StatusValid,
				Sources:    []string{"99pan"},
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark,
					ShareID:  id,
					URL:      "https://pan.quark.cn/s/" + id,
					Status:   model.StatusValid,
				}},
			}},
		}
	}
	results := []model.SourceResult{
		mk("config", "影视仓最新接口配置地址多仓"),
		mk("app", "+TV-影视仓 v6.2.1/v3.3.0 盒子版"),
	}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "影视仓", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 cards, got %+v", resp.Items)
	}
	if resp.Items[0].ID == resp.Items[1].ID || resp.Items[0].Title != "+TV-影视仓 v6.2.1/v3.3.0 盒子版" {
		t.Fatalf("unexpected order: %q (score %.1f) before %q (score %.1f)",
			resp.Items[0].Title, resp.Items[0].Score, resp.Items[1].Title, resp.Items[1].Score)
	}
}

func TestOnlyValidKeepsUsableStatuses(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{{
		SourceID: "online",
		Items: []model.UnifiedResource{
			{
				ID:         "valid",
				Title:      "有效资源",
				RawScore:   60,
				BestStatus: model.StatusValid,
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark,
					ShareID:  "valid123",
					URL:      "https://pan.quark.cn/s/valid123",
					Status:   model.StatusValid,
				}},
			},
			{
				ID:         "empty",
				Title:      "未确认资源",
				RawScore:   60,
				BestStatus: model.StatusUnchecked,
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark,
					ShareID:  "empty123",
					URL:      "https://pan.quark.cn/s/empty123",
					Status:   model.StatusUnchecked,
				}},
			},
		},
	}}

	resp := agg.mergeAndRank(results, model.SearchRequest{
		Query:      "资源",
		Page:       1,
		PageSize:   10,
		OnlyValid:  true,
		VerifyMode: "cache",
	}, "search", 5)
	if len(resp.Items) != 1 || resp.Items[0].Title != "有效资源" {
		t.Fatalf("only_valid should exclude unchecked items, got %+v", resp.Items)
	}
}

func TestDifferentPlatformsStaySeparateCards(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{{
		SourceID: "online",
		Items: []model.UnifiedResource{{
			ID:        "multi",
			Title:     "同名剧集",
			RawScore:  80,
			Platforms: []string{model.PlatformQuark, model.PlatformXunlei},
			Links: []model.ResourceLink{
				{Platform: model.PlatformQuark, ShareID: "q1", URL: "https://pan.quark.cn/s/q1", Status: model.StatusValid},
				{Platform: model.PlatformXunlei, ShareID: "x1", URL: "https://pan.xunlei.com/s/x1", Status: model.StatusValid},
			},
		}},
	}}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "同名剧集", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 2 {
		t.Fatalf("expected one card per platform, got %d: %+v", len(resp.Items), resp.Items)
	}
	for _, it := range resp.Items {
		if len(it.Links) != 1 {
			t.Fatalf("expected one platform link per card, got %+v", it)
		}
	}
}

func TestSharedLinkMergeTitle(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{
		{
			SourceID: "online",
			Items: []model.UnifiedResource{{
				ID:       "o1",
				Title:    "测试剧 4K [在线标题]",
				RawScore: 70,
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark,
					ShareID:  "same123",
					URL:      "https://pan.quark.cn/s/same123",
					Status:   model.StatusUnchecked,
				}},
			}},
		},
		{
			SourceID:   "static",
			SourceType: model.SourceTypePan99,
			Items: []model.UnifiedResource{{
				ID:        "s1",
				Title:     "测试剧4K全集",
				RawScore:  80,
				From99Pan: true,
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark,
					ShareID:  "same123",
					URL:      "https://pan.quark.cn/s/same123",
					Status:   model.StatusValid,
				}},
			}},
		},
	}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "测试剧", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 1 {
		t.Fatalf("expected one merged card, got %+v", resp.Items)
	}
	if resp.Items[0].Title != "测试剧4K全集" {
		t.Fatalf("unexpected title after merge: %q", resp.Items[0].Title)
	}
}

func TestLinklessItemsDroppedAndTotalConsistent(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{{
		SourceID: "online",
		Items: []model.UnifiedResource{
			{ID: "no-links", Title: "没有链接的卡片", RawScore: 90},
			{
				ID:       "with-link",
				Title:    "正常卡片",
				RawScore: 60,
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark,
					ShareID:  "ok1",
					URL:      "https://pan.quark.cn/s/ok1",
					Status:   model.StatusValid,
				}},
			},
		},
	}}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "卡片", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 1 || resp.Items[0].ID == "" || resp.Total != 1 {
		t.Fatalf("linkless item should be dropped and total stay consistent, got items=%+v total=%d", resp.Items, resp.Total)
	}
}

func TestQueryFilterAndOrder(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{{
		SourceID: "melost",
		Items: []model.UnifiedResource{
			{
				ID:       "junk",
				Title:    "初云之初",
				RawScore: 54,
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark, ShareID: "j1", URL: "https://pan.quark.cn/s/j1", Status: model.StatusValid,
				}},
			},
			{
				ID:       "contains",
				Title:    "云初令 第三集",
				RawScore: 54,
				Links: []model.ResourceLink{{
					Platform: model.PlatformQuark, ShareID: "c1", URL: "https://pan.quark.cn/s/c1", Status: model.StatusValid,
				}},
			},
			{
				ID:       "exact",
				Title:    "云初令",
				RawScore: 54,
				Links: []model.ResourceLink{{
					Platform: model.PlatformXunlei, ShareID: "e1", URL: "https://pan.xunlei.com/s/e1", Status: model.StatusValid,
				}},
			},
		},
	}}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "云初令", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 2 {
		t.Fatalf("expected unrelated fuzzy item filtered, got %+v", resp.Items)
	}
	if resp.Items[0].Title != "云初令" {
		t.Fatalf("expected exact title first, got %+v", resp.Items)
	}
}

func TestMediaTitleOrder(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{{
		SourceID: "pansou_public",
		Items: []model.UnifiedResource{
			{
				ID: "fuzzy", Title: "初云之初", RawScore: 60,
				Links: []model.ResourceLink{{Platform: model.PlatformQuark, ShareID: "f1", URL: "https://pan.quark.cn/s/f1", Status: model.StatusValid}},
			},
			{
				ID: "bare", Title: "云初令", RawScore: 60,
				Links: []model.ResourceLink{{Platform: model.PlatformQuark, ShareID: "b1", URL: "https://pan.quark.cn/s/b1", Status: model.StatusValid}},
			},
			{
				ID: "full", Title: "云初令 (2026) 全24集完结 4K HDR 中字", RawScore: 60, Size: "120GB",
				Links: []model.ResourceLink{{Platform: model.PlatformXunlei, ShareID: "v1", URL: "https://pan.xunlei.com/s/v1", Status: model.StatusValid}},
			},
		},
	}}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "云初令", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 2 {
		t.Fatalf("expected fuzzy item removed, got %+v", resp.Items)
	}
	if resp.Items[0].Title != "云初令 (2026) 全24集完结 4K HDR 中字" {
		t.Fatalf("unexpected order: %+v", resp.Items)
	}
	if strings.Contains(resp.Items[1].Title, "初云") {
		t.Fatalf("fuzzy title should not appear: %+v", resp.Items)
	}
}

func TestKnownPwdTreatedAsValid(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{{
		SourceID: "pansou_public",
		Items: []model.UnifiedResource{{
			ID:       "with-pwd",
			Title:    "两京十五日 4K 全26集",
			RawScore: 68,
			Links: []model.ResourceLink{{
				Platform: model.PlatformBaidu, ShareID: "1pwd", URL: "https://pan.baidu.com/s/1pwd",
				Pwd: "abcd", Status: model.StatusPwdRequired,
			}},
		}},
	}}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "两京十五日", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 1 {
		t.Fatalf("expected one item, got %+v", resp.Items)
	}
	it := resp.Items[0]
	if it.Links[0].Status != model.StatusValid || it.BestStatus != model.StatusValid {
		t.Fatalf("known pwd should be treated as valid, got link=%+v best=%s", it.Links[0], it.BestStatus)
	}
}

func TestEmptyShareIDLinksUseURLForKey(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{{
		SourceID: "online",
		Items: []model.UnifiedResource{
			{
				ID:       "a",
				Title:    "资源甲",
				RawScore: 60,
				Links: []model.ResourceLink{{
					Platform: model.PlatformDirect,
					URL:      "https://example.com/a.zip",
					Status:   model.StatusUnchecked,
				}},
			},
			{
				ID:       "b",
				Title:    "资源乙",
				RawScore: 60,
				Links: []model.ResourceLink{{
					Platform: model.PlatformDirect,
					URL:      "https://example.com/b.zip",
					Status:   model.StatusUnchecked,
				}},
			},
		},
	}}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "资源", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 2 {
		t.Fatalf("links without share_id must not collide, got %+v", resp.Items)
	}
}

func TestNonsenseQueryReturnsNoIrrelevantItems(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{{
		SourceID: "melost",
		Items: []model.UnifiedResource{{
			ID:       "junk",
			Title:    "夸克资源小海洋 四六级区",
			RawScore: 54,
			Links: []model.ResourceLink{{
				Platform: model.PlatformQuark, ShareID: "j1", URL: "https://pan.quark.cn/s/j1", Status: model.StatusValid,
			}},
		}},
	}}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "zzzz不存在的资源98765", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 0 || resp.Total != 0 {
		t.Fatalf("expected no irrelevant results for nonsense query, got items=%+v total=%d", resp.Items, resp.Total)
	}
}

func TestUpdatedSortHandlesMixedDateFormats(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{{
		SourceID: "mixed",
		Items: []model.UnifiedResource{
			{
				ID: "aug", Title: "庆余年 第一季 4K", UpdatedAt: "2026-08-04 20:11:57", RawScore: 60,
				Links: []model.ResourceLink{{Platform: model.PlatformQuark, ShareID: "a1", URL: "https://pan.quark.cn/s/a1", Status: model.StatusValid}},
			},
			{
				ID: "dec", Title: "庆余年 第二季 4K", UpdatedAt: "2026/12/8 0:00:00", RawScore: 60,
				Links: []model.ResourceLink{{Platform: model.PlatformQuark, ShareID: "a2", URL: "https://pan.quark.cn/s/a2", Status: model.StatusValid}},
			},
			{
				ID: "now", Title: "庆余年 全集", UpdatedAt: "2026-12-22 21:19:04", RawScore: 60,
				Links: []model.ResourceLink{{Platform: model.PlatformQuark, ShareID: "a3", URL: "https://pan.quark.cn/s/a3", Status: model.StatusValid}},
			},
		},
	}}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "庆余年", Page: 1, PageSize: 10, Sort: "updated", VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 3 {
		t.Fatalf("expected 3 items, got %+v", resp.Items)
	}
	if resp.Items[0].UpdatedAt != "2026-12-22 21:19:04" || resp.Items[1].UpdatedAt != "2026/12/8 0:00:00" || resp.Items[2].UpdatedAt != "2026-08-04 20:11:57" {
		t.Fatalf("expected chronological updated sort, got %q, %q, %q", resp.Items[0].UpdatedAt, resp.Items[1].UpdatedAt, resp.Items[2].UpdatedAt)
	}
}

func TestUpdatedSortOrder(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	results := []model.SourceResult{
		{
			SourceID: "pansou_public",
			Items: []model.UnifiedResource{{
				ID: "ps-new", Title: "新聊斋 2026 4K 全集", UpdatedAt: "2026-12-27 06:00:00", RawScore: 80,
				Links: []model.ResourceLink{{Platform: model.PlatformQuark, ShareID: "ps1", URL: "https://pan.quark.cn/s/ps1", Status: model.StatusValid}},
			}},
		},
		{
			SourceID: "99pan",
			Items: []model.UnifiedResource{{
				ID: "p99-old", Title: "新聊斋（2026）", UpdatedAt: "2026-12-20 10:00:00", RawScore: 80, From99Pan: true,
				Links: []model.ResourceLink{{Platform: model.PlatformBaidu, ShareID: "p99-1", URL: "https://pan.baidu.com/s/p99-1", Status: model.StatusValid}},
			}},
		},
	}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "新聊斋", Page: 1, PageSize: 10, Sort: "updated", VerifyMode: "none"}, "search", 5)
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 items, got %+v", resp.Items)
	}
	if !resp.Items[0].From99Pan || resp.Items[0].Title != "新聊斋（2026）" {
		t.Fatalf("unexpected updated order: %+v", resp.Items)
	}
	if resp.Items[1].From99Pan || resp.Items[1].Title != "新聊斋 2026 4K 全集" {
		t.Fatalf("unexpected second item: %+v", resp.Items)
	}
}

func TestTierOrderingOverridesLegacy99PanPriority(t *testing.T) {
	agg := New(nil, nil, nil, 5)
	mk := func(sourceID string, sourceType string, tier int, from99 bool, share string) model.SourceResult {
		platform := model.PlatformQuark
		base := "https://pan.quark.cn/s/"
		if from99 {
			platform = model.PlatformBaidu
			base = "https://pan.baidu.com/s/"
		}
		return model.SourceResult{
			SourceID:   sourceID,
			SourceType: sourceType,
			Tier:       tier,
			Items: []model.UnifiedResource{{
				ID:        sourceID + "-1",
				Title:     "影视仓",
				RawScore:  80,
				Tier:      tier,
				From99Pan: from99,
				BestStatus: model.StatusValid,
				Sources:   []string{sourceID},
				Links: []model.ResourceLink{{
					Platform: platform,
					ShareID:  share,
					URL:      base + share,
					Status:   model.StatusValid,
					Sources:  []string{sourceID},
				}},
			}},
		}
	}
	// 99pan is configured down to tier 2, ikantv is promoted to tier 1.
	results := []model.SourceResult{
		mk("99pan", model.SourceTypePan99, 2, true, "pan99tier2"),
		mk("ikantv", model.SourceTypePanSou, 1, false, "ikantvtier1"),
	}
	resp := agg.mergeAndRank(results, model.SearchRequest{Query: "影视仓", Page: 1, PageSize: 10, VerifyMode: "none"}, "search", 2)
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(resp.Items))
	}
	if resp.Items[0].Tier != 1 || resp.Items[0].Sources[0] != "ikantv" {
		t.Fatalf("tier 1 source should outrank tier 2 99pan, got %+v", resp.Items[0])
	}
	if resp.Items[1].Tier != 2 {
		t.Fatalf("expected tier 2 item second, got %+v", resp.Items[1])
	}
}
