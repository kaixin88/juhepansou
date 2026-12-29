package subscription

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/kaixin88/qidianpansou/internal/aggregator"
	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/netutil"
	"github.com/kaixin88/qidianpansou/internal/store"
	"github.com/kaixin88/qidianpansou/internal/verifier"
)

// linkPatrolInterval is how often a saved share link is re-checked in the
// background for status/content updates.
const linkPatrolInterval = 6 * time.Hour

// Manager handles Share Link Watches and Media Keyword Watches (strictly zero-cookie, recommend-only).
type Manager struct {
	store    *store.Store
	agg      *aggregator.Aggregator
	verifier *verifier.Engine
}

// NewManager creates a subscription manager.
func NewManager(st *store.Store, agg *aggregator.Aggregator, ver *verifier.Engine) *Manager {
	return &Manager{
		store:    st,
		agg:      agg,
		verifier: ver,
	}
}

// AddOrUpdateLink creates/updates a share link subscription and normalizes its URL/platform.
func (m *Manager) AddOrUpdateLink(ctx context.Context, input model.LinkSubscription, checkNow bool) (model.LinkSubscription, error) {
	if netutil.IsMagnetURL(input.URL) {
		return model.LinkSubscription{}, fmt.Errorf("暂不支持磁力链接，请粘贴网盘分享链接")
	}
	parsed := netutil.ParseShareURL(input.URL)
	if parsed.URL == "" {
		return model.LinkSubscription{}, fmt.Errorf("分享链接不能为空")
	}
	input.URL = parsed.URL
	input.Platform = parsed.Platform
	input.ShareID = parsed.ShareID
	if strings.TrimSpace(input.Pwd) == "" {
		input.Pwd = parsed.Pwd
	}
	// Re-adding the same share link (from search, MCP or the form) must update
	// the existing bookmark instead of creating a duplicate. Preserve fields the
	// caller left blank, such as a custom group or note.
	if strings.TrimSpace(input.ID) == "" {
		if list, err := m.store.ListLinkSubscriptions(); err == nil {
			for _, ex := range list {
				sameShare := input.ShareID != "" && ex.Platform == input.Platform && ex.ShareID == input.ShareID
				sameURL := input.ShareID == "" && ex.Platform == input.Platform &&
					strings.TrimRight(strings.TrimSpace(ex.URL), "/") == strings.TrimRight(strings.TrimSpace(input.URL), "/")
				if !sameShare && !sameURL {
					continue
				}
				input.ID = ex.ID
				if strings.TrimSpace(input.Title) == "" {
					input.Title = ex.Title
				}
				if strings.TrimSpace(input.Pwd) == "" {
					input.Pwd = ex.Pwd
				}
				if strings.TrimSpace(input.GroupName) == "" {
					input.GroupName = ex.GroupName
				}
				if strings.TrimSpace(input.Note) == "" {
					input.Note = ex.Note
				}
				break
			}
		}
	}
	if strings.TrimSpace(input.Title) == "" {
		input.Title = defaultLinkTitle(parsed.Platform)
	}
	saved, err := m.store.UpsertLinkSubscription(input)
	if err != nil {
		return saved, err
	}
	if checkNow {
		if checked, cerr := m.CheckLinkByID(ctx, saved.ID); cerr == nil {
			return checked, nil
		}
	}
	return saved, nil
}

// defaultLinkTitle builds a friendly default title for saved share links.
func defaultLinkTitle(platform string) string {
	switch platform {
	case model.PlatformQuark:
		return "夸克网盘分享资源"
	case model.PlatformBaidu:
		return "百度网盘分享资源"
	case model.PlatformUC:
		return "UC网盘分享资源"
	case model.Platform139:
		return "移动云盘分享资源"
	case model.PlatformAliyun:
		return "阿里云盘分享资源"
	case model.Platform115:
		return "115网盘分享资源"
	case model.Platform123:
		return "123云盘分享资源"
	case model.PlatformTianyi:
		return "天翼云盘分享资源"
	case model.PlatformXunlei:
		return "迅雷云盘分享资源"
	case model.PlatformPikPak:
		return "PikPak 分享资源"
	default:
		return "分享资源"
	}
}

// CheckLinkByID performs an anonymous fresh verification on one saved share
// link, compares the result with the previous snapshot and records whether the
// link changed (status change or share content update).
func (m *Manager) CheckLinkByID(ctx context.Context, id string) (model.LinkSubscription, error) {
	list, err := m.store.ListLinkSubscriptions()
	if err != nil {
		return model.LinkSubscription{}, err
	}
	var target *model.LinkSubscription
	for i := range list {
		if list[i].ID == id {
			target = &list[i]
			break
		}
	}
	if target == nil {
		return model.LinkSubscription{}, fmt.Errorf("订阅链接不存在")
	}
	res, info := m.verifier.VerifyLinkWithContent(ctx, model.ResourceLink{
		Platform: target.Platform,
		URL:      target.URL,
		ShareID:  target.ShareID,
		Pwd:      target.Pwd,
	}, true)
	res = normalizeCheckedLink(res, target.Pwd)
	note := DescribeLinkUpdate(*target, res, info)
	target.Status = res.Status
	target.StatusMsg = res.StatusMsg
	target.LastCheckedAt = res.CheckedAt
	if info.Sig != "" {
		target.ContentSig = info.Sig
		target.ContentSummary = info.Summary
	}
	if note != "" {
		target.HasUpdate = true
		target.UpdateNote = note
		target.UpdateAt = res.CheckedAt
	}
	if err := m.store.UpdateLinkSubCheckResult(*target); err != nil {
		return *target, err
	}
	return *target, nil
}

// normalizeCheckedLink mirrors the search pipeline: when a bookmark already has
// a passcode, a "pwd_required" probe result means the share is reachable with
// the saved code, so it should be stored as valid instead of triggering a
// bogus "now requires a passcode" update alert.
func normalizeCheckedLink(res model.ResourceLink, pwd string) model.ResourceLink {
	if res.Status == model.StatusPwdRequired && strings.TrimSpace(pwd) != "" {
		res.Status = model.StatusValid
		res.StatusMsg = "有效（已带提取码）"
	}
	return res
}

// CheckAllLinks re-checks every saved share link (bounded concurrency) and
// returns the updated list.
func (m *Manager) CheckAllLinks(ctx context.Context) ([]model.LinkSubscription, error) {
	list, err := m.store.ListLinkSubscriptions()
	if err != nil {
		return nil, err
	}
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for i := range list {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			_, _ = m.CheckLinkByID(ctx, id)
		}(list[i].ID)
	}
	wg.Wait()
	return m.store.ListLinkSubscriptions()
}

func statusText(status string) string {
	switch status {
	case model.StatusValid:
		return "链接有效"
	case model.StatusPwdRequired:
		return "需要提取码"
	case model.StatusInvalid:
		return "链接已失效"
	case model.StatusUnknown:
		return "暂无法确认"
	default:
		return "尚未检测"
	}
}

// DescribeLinkUpdate compares the previous bookmark snapshot with a fresh
// check result and returns a human-readable update note ("" when unchanged).
// The first check (no previous checked_at) only records a baseline.
func DescribeLinkUpdate(prev model.LinkSubscription, res model.ResourceLink, info verifier.ContentInfo) string {
	if strings.TrimSpace(prev.LastCheckedAt) == "" {
		return ""
	}
	var notes []string
	// Only alert on meaningful transitions between definitive states; transient
	// "unknown" results (network hiccup/risk control) should not raise alarms.
	if prev.Status != "" && prev.Status != model.StatusUnchecked {
		switch {
		case res.Status == model.StatusInvalid && (prev.Status == model.StatusValid || prev.Status == model.StatusPwdRequired):
			notes = append(notes, "链接已失效")
		case prev.Status == model.StatusInvalid && res.Status == model.StatusValid:
			notes = append(notes, "链接已恢复有效")
		case prev.Status == model.StatusInvalid && res.Status == model.StatusPwdRequired:
			notes = append(notes, "链接已恢复，需要提取码")
		case prev.Status == model.StatusValid && res.Status == model.StatusPwdRequired:
			notes = append(notes, "链接现在需要提取码")
		case prev.Status == model.StatusPwdRequired && res.Status == model.StatusValid:
			notes = append(notes, "链接已确认有效（无需提取码）")
		}
	}
	if info.Sig != "" && prev.ContentSig != "" && info.Sig != prev.ContentSig {
		note := "分享内容有更新"
		switch {
		case prev.ContentSummary != "" && info.Summary != "" && info.Summary != prev.ContentSummary:
			note += fmt.Sprintf("（%s → %s）", prev.ContentSummary, info.Summary)
		case info.Summary != "":
			note += "（" + info.Summary + "）"
		}
		notes = append(notes, note)
	}
	return strings.Join(notes, "；")
}

// RunKeywordCheck executes a search for one keyword subscription,
// anonymously checks top candidates, and stores new unique recommendations (never auto-transfers).
func (m *Manager) RunKeywordCheck(ctx context.Context, id string) (int, string, error) {
	list, err := m.store.ListKeywordSubscriptions()
	if err != nil {
		return 0, "", err
	}
	var sub *model.KeywordSubscription
	for i := range list {
		if list[i].ID == id {
			sub = &list[i]
			break
		}
	}
	if sub == nil {
		return 0, "", fmt.Errorf("关键词订阅不存在")
	}

	queries := append([]string{sub.Keyword}, sub.Aliases...)
	prefMap := make(map[string]int, len(sub.PreferredPlatforms))
	for i, p := range sub.PreferredPlatforms {
		prefMap[netutil.NormalizePlatform(p)] = len(sub.PreferredPlatforms) - i
	}

	addedCount := 0
	totalCandidates := 0
	type candidateKey struct{ platform, shareID string }
	batchSeen := make(map[candidateKey]struct{})
	for _, q := range queries {
		q = strings.TrimSpace(q)
		if q == "" {
			continue
		}
		resp := m.agg.Search(ctx, model.SearchRequest{
			Query:      q,
			Page:       1,
			PageSize:   15,
			VerifyMode: "lazy",
		}, true)

		for _, it := range resp.Items {
			titleLow := strings.ToLower(it.Title)
			if !matchesTerms(titleLow, sub.IncludeTerms, sub.ExcludeTerms) {
				continue
			}
			for _, l := range it.Links {
				// 推荐列表里只保留已经确认可用，或明确需要提取码且已有提取码的链接。
				// unknown/unchecked 只留在搜索结果里等待用户主动检测，不进入候选推荐。
				if l.Status == model.StatusInvalid {
					continue
				}
				if l.Status == model.StatusUnchecked || l.Status == model.StatusUnknown {
					continue
				}
				if l.Status == model.StatusPwdRequired && strings.TrimSpace(l.Pwd) == "" {
					continue
				}
				ck := candidateKey{platform: l.Platform, shareID: l.ShareID}
				if _, seen := batchSeen[ck]; seen {
					continue
				}
				batchSeen[ck] = struct{}{}
				totalCandidates++
				score := it.Score
				if bonus, ok := prefMap[l.Platform]; ok {
					score += float64(bonus * 5)
				}
				if it.From99Pan {
					score += 10
				}
				if l.Status == model.StatusValid {
					score += 8
				}
				srcLabel := strings.Join(it.Sources, ",")
				inserted, ierr := m.store.InsertSubscriptionUpdate(model.SubscriptionUpdate{
					SubscriptionID: sub.ID,
					Title:          it.Title,
					Platform:       l.Platform,
					URL:            l.URL,
					ShareID:        l.ShareID,
					Pwd:            l.Pwd,
					Source:         srcLabel,
					From99Pan:      it.From99Pan,
					Status:         l.Status,
					Score:          score,
					State:          "unread",
					ResourceSize:   it.Size,
				})
				if ierr == nil && inserted {
					addedCount++
				}
			}
		}
	}

	// A cancelled/expired context means the scan was cut short; keep last_run_at
	// untouched so the next patrol retries instead of waiting a full interval.
	if ctx.Err() != nil {
		summary := fmt.Sprintf("检测被中断，已新增推荐 %d 条，稍后重试", addedCount)
		return addedCount, summary, ctx.Err()
	}

	now := model.NowISO()
	summary := fmt.Sprintf("检查候选 %d 条，新增推荐 %d 条", totalCandidates, addedCount)
	_ = m.store.UpdateKeywordRunMeta(sub.ID, now, summary)
	return addedCount, summary, nil
}

// RunScheduledPatrol periodically re-checks saved share-link bookmarks so the
// user sees status changes and content updates ("有更新") without asking.
// Keyword chasing is intentionally not scheduled: the product only watches
// saved share addresses.
func (m *Manager) RunScheduledPatrol(ctx context.Context) {
	settings, err := m.store.GetSettings()
	if err != nil || !settings.AutoSubCheckEnabled {
		return
	}
	// 关闭「自动检测分享链接」后不再后台探测，手动重新检测仍可正常使用。
	if !settings.VerifyEnabled {
		return
	}
	links, err := m.store.ListLinkSubscriptions()
	if err != nil {
		return
	}
	for _, ls := range links {
		if ctx.Err() != nil {
			return
		}
		if !ls.AutoCheck {
			continue
		}
		due := ls.LastCheckedAt == ""
		if !due {
			if t, terr := time.Parse(time.RFC3339, ls.LastCheckedAt); terr == nil {
				if time.Since(t) >= linkPatrolInterval {
					due = true
				}
			} else {
				due = true
			}
		}
		if due {
			_, _ = m.CheckLinkByID(ctx, ls.ID)
		}
	}
}

func matchesTerms(titleLow string, include, exclude []string) bool {
	for _, ex := range exclude {
		ex = strings.ToLower(strings.TrimSpace(ex))
		if ex != "" && strings.Contains(titleLow, ex) {
			return false
		}
	}
	if len(include) == 0 {
		return true
	}
	for _, inc := range include {
		inc = strings.ToLower(strings.TrimSpace(inc))
		if inc == "" {
			continue
		}
		if !strings.Contains(titleLow, inc) {
			return false
		}
	}
	return true
}
