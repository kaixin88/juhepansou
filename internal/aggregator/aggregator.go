package aggregator

import (
	"context"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kaixin88/qidianpansou/internal/model"
	"github.com/kaixin88/qidianpansou/internal/netutil"
	"github.com/kaixin88/qidianpansou/internal/source/pan99"
	"github.com/kaixin88/qidianpansou/internal/source/pansou"
	"github.com/kaixin88/qidianpansou/internal/tokenizer"
	"github.com/kaixin88/qidianpansou/internal/verifier"
)

// Aggregator coordinates search sources, deduplication, anonymous link
// verification enrichment and result assembly.
type Aggregator struct {
	pan99Eng  *pan99.Engine
	pansouEng *pansou.Engine
	verifier  *verifier.Engine

	mu            sync.RWMutex
	verifyTopN    int
	recentItemsMu sync.RWMutex
	recentItems   map[string]model.UnifiedResource
}

// New creates a new Aggregator.
func New(pan99Eng *pan99.Engine, pansouEng *pansou.Engine, ver *verifier.Engine, verifyTopN int) *Aggregator {
	if verifyTopN <= 0 {
		verifyTopN = 5
	}
	return &Aggregator{
		pan99Eng:    pan99Eng,
		pansouEng:   pansouEng,
		verifier:    ver,
		verifyTopN:  verifyTopN,
		recentItems: make(map[string]model.UnifiedResource),
	}
}

// UpdateOptions adjusts lazy verify depth.
func (a *Aggregator) UpdateOptions(verifyTopN int) {
	a.mu.Lock()
	if verifyTopN >= 0 {
		a.verifyTopN = verifyTopN
	}
	a.mu.Unlock()
}

// GetItem returns a recently seen aggregated resource by ID.
func (a *Aggregator) GetItem(id string) (model.UnifiedResource, bool) {
	a.recentItemsMu.RLock()
	defer a.recentItemsMu.RUnlock()
	it, ok := a.recentItems[id]
	return it, ok
}

// StreamEvent describes incremental SSE events during search.
type StreamEvent struct {
	Stage    string                   `json:"stage"` // partial | complete | verified | link | progress
	Payload  *model.SearchResponse    `json:"payload,omitempty"`
	Link     *model.StreamLinkPayload `json:"link,omitempty"`
	Progress *model.StreamProgress    `json:"progress,omitempty"`
}

func (a *Aggregator) Search(ctx context.Context, req model.SearchRequest, preferMedia bool) model.SearchResponse {
	resp := a.SearchStream(ctx, req, preferMedia, nil)
	// JSON/MCP callers expect page_size to be an upper bound, so trim the
	// final JSON response to the requested size.
	if req.VerifyMode == "stream" && a.verifier != nil {
		ps := req.PageSize
		if ps <= 0 {
			ps = 20
		}
		if ps > 50 {
			ps = 50
		}
		if len(resp.Items) > ps {
			extra := len(resp.Items) - ps
			resp.Items = resp.Items[:ps]
			resp.Total = len(resp.Items)
			resp.OmittedCount += extra
		}
	}
	return resp
}

// SearchStream runs the configured search sources and emits partial snapshots
// as results arrive.
func (a *Aggregator) SearchStream(ctx context.Context, req model.SearchRequest, preferMedia bool, onEvent func(StreamEvent)) model.SearchResponse {
	start := time.Now()
	req.Query = strings.TrimSpace(req.Query)
	if req.Page < 1 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}
	if req.PageSize > 50 {
		req.PageSize = 50
	}
	if req.VerifyMode == "" {
		req.VerifyMode = "cache"
	}

	mode := "search"
	if req.Query == "" {
		mode = "latest"
	}

	// Stream-verify mode: verify every candidate link and release each usable
	// row over SSE as soon as its check completes. Unchecked links never reach
	// the user; dead/undetermined ones are hidden and counted.
	if req.VerifyMode == "stream" && a.verifier != nil {
		return a.searchVerifiedStream(ctx, req, preferMedia, mode, onEvent, start)
	}

	var mu sync.Mutex
	var allResults []model.SourceResult
	var summaries []model.SourceStatusSummary

	pan99Done := make(chan struct{})
	pansouDone := make(chan struct{})

	// Source 1: 99pan aggregate search API (skipped for empty query latest browsing).
	go func() {
		defer close(pan99Done)
		if req.Query == "" || a.pan99Eng == nil {
			return
		}
		sRes := a.pan99Eng.SearchAll(ctx, req)
		mu.Lock()
		allResults = append(allResults, sRes...)
		for _, r := range sRes {
			summaries = append(summaries, toSummary(r))
		}
		mu.Unlock()
	}()

	// Source 2: embedded PanSou plugins, running in parallel with 99pan.
	go func() {
		defer close(pansouDone)
		if req.Query == "" || a.pansouEng == nil {
			return
		}
		pRes := a.pansouEng.SearchAll(ctx, req)
		mu.Lock()
		allResults = append(allResults, pRes...)
		for _, r := range pRes {
			summaries = append(summaries, toSummary(r))
		}
		mu.Unlock()
	}()

	// Emit a partial snapshot as soon as the first source finishes.
	var partialOnce sync.Once
	emitPartial := func() {
		if onEvent == nil {
			return
		}
		partialOnce.Do(func() {
			mu.Lock()
			snap := a.mergeAndRank(allResults, req, mode, time.Since(start).Milliseconds())
			snap.Sources = append([]model.SourceStatusSummary(nil), summaries...)
			mu.Unlock()
			if len(snap.Items) > 0 {
				onEvent(StreamEvent{Stage: "partial", Payload: &snap})
			}
		})
	}
	waiting := 2
	for waiting > 0 {
		select {
		case <-pan99Done:
			pan99Done = nil
			waiting--
			emitPartial()
		case <-pansouDone:
			pansouDone = nil
			waiting--
			emitPartial()
		}
	}

	mu.Lock()
	finalResp := a.mergeAndRank(allResults, req, mode, time.Since(start).Milliseconds())
	finalResp.Sources = summaries
	mu.Unlock()

	if onEvent != nil {
		onEvent(StreamEvent{Stage: "complete", Payload: &finalResp})
	}

	// Optional lazy verification of top N cards' primary links.
	if req.VerifyMode == "lazy" && a.verifier != nil && len(finalResp.Items) > 0 {
		a.mu.RLock()
		topN := a.verifyTopN
		a.mu.RUnlock()
		if topN > len(finalResp.Items) {
			topN = len(finalResp.Items)
		}
		changed := false
		var vwg sync.WaitGroup
		var vmu sync.Mutex
		for i := 0; i < topN; i++ {
			if len(finalResp.Items[i].Links) == 0 {
				continue
			}
			vwg.Add(1)
			go func(idx int) {
				defer vwg.Done()
				// Verify at most the three most promising links per card. The
				// previous code passed every link but only verified the first
				// three, which could leave the displayed best status based on
				// an unchecked link. Filter in list order before calling.
				links := rankLinksForVerify(finalResp.Items[idx].Links)
				if len(links) > 3 {
					links = links[:3]
				}
				vLinks := a.verifier.VerifyBatch(ctx, links, false, len(links))
				vmu.Lock()
				oldLinks := finalResp.Items[idx].Links
				mergedLinks := mergeVerifiedLinks(oldLinks, vLinks)
				if linksStatusChanged(oldLinks, mergedLinks) {
					changed = true
				}
				finalResp.Items[idx].Links = mergedLinks
				finalResp.Items[idx].BestStatus = computeBestStatus(mergedLinks)
				vmu.Unlock()
			}(i)
		}
		vwg.Wait()
		if changed {
			// Update results after fresh verification results arrive.
			a.recomputeScoresAndSort(finalResp.Items, req)
			finalResp.TookMS = time.Since(start).Milliseconds()
			if onEvent != nil {
				onEvent(StreamEvent{Stage: "verified", Payload: &finalResp})
			}
		}
	}

	// Cache recently returned items for /api/v1/items/{id}.
	a.recentItemsMu.Lock()
	if len(a.recentItems) > 1000 {
		a.recentItems = make(map[string]model.UnifiedResource)
	}
	for _, it := range finalResp.Items {
		a.recentItems[it.ID] = it
	}
	a.recentItemsMu.Unlock()

	return finalResp
}

type streamLinkTask struct {
	id         string
	cardID     string
	link       model.ResourceLink
	seq        int
	rank       int
	fromPublic bool
	tier       int
}

type rankedRow struct {
	rank int
	item model.UnifiedResource
}

// heldStreamRow is a verified row buffered for later emission.
type heldStreamRow struct {
	task   streamLinkTask
	single model.UnifiedResource
	res    model.ResourceLink
	rank   int
}

const (
	streamMaxCards   = 80
	streamMaxWorkers = 16
)

// searchVerifiedStream verifies candidate links and emits a "link" SSE event
// as soon as one usable link is confirmed, so the UI can show rows
// progressively while the rest are still being checked. Links that are
// invalid, undetermined or unchecked are never emitted.
func (a *Aggregator) searchVerifiedStream(ctx context.Context, req model.SearchRequest, preferMedia bool, mode string, onEvent func(StreamEvent), start time.Time) model.SearchResponse {
	target := req.PageSize
	if target < 5 {
		target = 5
	}
	if target > 50 {
		target = 50
	}
	emitLimit := target + 20
	if emitLimit > 60 {
		emitLimit = 60
	}

	emit := func(ev StreamEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	pan99Ch := make(chan []model.SourceResult, 1)
	go func() {
		var res []model.SourceResult
		if a.pan99Eng != nil {
			res = a.pan99Eng.SearchAll(ctx, req)
		}
		pan99Ch <- res
	}()
	pansouCh := make(chan model.SourceResult, 16)
	go func() {
		defer close(pansouCh)
		if req.Query == "" || a.pansouEng == nil {
			return
		}
		// 每个插件完成就单独回传，公共聚合源慢或失败时不会拖住其他来源。
		a.pansouEng.SearchAllStream(ctx, req, func(r model.SourceResult) {
			pansouCh <- r
		})
	}()

	verifyCtx, cancelVerify := context.WithCancel(ctx)
	defer cancelVerify()

	pan99IsPrimary := false
	if a.pan99Eng != nil && sourceRequested(req, pan99.SourceID) {
		st := a.pan99Eng.Status()
		pan99IsPrimary = st.Enabled && effectiveTier(st.Tier, true) == 1
	}
	pansouPrimaryCount := 0
	if a.pansouEng != nil && req.Query != "" {
		pansouPrimaryCount = a.pansouEng.PrimarySourceCount(req)
	}
	pansouPrimaryRemaining := pansouPrimaryCount
	primarySourcesPending := pansouPrimaryCount
	if pan99IsPrimary {
		primarySourcesPending++
	}

	var mu sync.Mutex
	var allResults []model.SourceResult
	var summaries []model.SourceStatusSummary
	cards := map[string]model.UnifiedResource{}
	submitted := map[string]bool{}
	var emittedRows []rankedRow
	usableCount, hiddenCount, omittedCount, checked, pendingTasks, pendingPrimaryTasks, taskSeq := 0, 0, 0, 0, 0, 0, 0
	worstRank := -1
	var heldRows []heldStreamRow

	primaryPendingLocked := func() bool {
		return primarySourcesPending > 0 || pendingPrimaryTasks > 0
	}

	// 来源抓取、链接检测与结果下发并发执行。
	primaryTaskCh := make(chan streamLinkTask, 512)
	taskCh := make(chan streamLinkTask, 2048)

	// flushHeldLocked returns buffered rows and clears the buffer. Caller must
	// hold mu; the returned events must be emitted after unlocking.
	flushHeldLocked := func() []StreamEvent {
		if len(heldRows) == 0 {
			return nil
		}
		rows := heldRows
		heldRows = nil
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].rank != rows[j].rank {
				return rows[i].rank < rows[j].rank
			}
			return rows[i].task.seq < rows[j].task.seq
		})
		events := make([]StreamEvent, 0, len(rows))
		for _, h := range rows {
			limit := target
			if h.task.fromPublic {
				limit = emitLimit
			}
			if usableCount >= limit || len(emittedRows) >= streamMaxCards {
				omittedCount++
				continue
			}
			usableCount++
			if h.rank > worstRank {
				worstRank = h.rank
			}
			emittedRows = append(emittedRows, rankedRow{rank: h.rank, item: h.single})
			payload := model.StreamLinkPayload{
				Item:    h.single,
				Link:    h.res,
				Rank:    h.rank,
				Index:   usableCount,
				Pending: pendingTasks,
				Checked: checked,
				Usable:  usableCount,
				Hidden:  hiddenCount,
				Target:  target,
				TookMS:  time.Since(start).Milliseconds(),
			}
			events = append(events, StreamEvent{Stage: "link", Link: &payload})
		}
		return events
	}

	var wg sync.WaitGroup
	for i := 0; i < streamMaxWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			priorityCh := (chan streamLinkTask)(primaryTaskCh)
			normalCh := (chan streamLinkTask)(taskCh)
			for priorityCh != nil || normalCh != nil {
				var task streamLinkTask
				var ok bool
				select {
				case task, ok = <-priorityCh:
					if !ok {
						priorityCh = nil
						continue
					}
				default:
					select {
					case task, ok = <-priorityCh:
						if !ok {
							priorityCh = nil
							continue
						}
					case task, ok = <-normalCh:
						if !ok {
							normalCh = nil
							continue
						}
					}
				}
				dropPending := func() {
					mu.Lock()
					pendingTasks--
					var events []StreamEvent
					if task.tier == 1 && pendingPrimaryTasks > 0 {
						pendingPrimaryTasks--
						if !primaryPendingLocked() {
							events = flushHeldLocked()
						}
					}
					mu.Unlock()
					for _, ev := range events {
						emit(ev)
					}
				}
				if verifyCtx.Err() != nil {
					dropPending()
					continue
				}
				res := a.verifier.VerifyLink(verifyCtx, task.link, false)
				if res.Status == model.StatusUnchecked && !a.verifier.IsEnabled() {
					// Even if background verification is switched off, search rows
					// must never be shown unchecked; probe on demand instead.
					res = a.verifier.VerifyLink(verifyCtx, task.link, true)
				}
				if res.Status == model.StatusPwdRequired && strings.TrimSpace(res.Pwd) != "" {
					// 已经有提取码的资源直接视为有效，不再提示“需要提取码”。
					res.Status = model.StatusValid
					res.StatusMsg = "有效（已带提取码）"
				}
				if verifyCtx.Err() != nil {
					dropPending()
					continue
				}
				usable := res.Status == model.StatusValid || res.Status == model.StatusPwdRequired
				if usable && req.OnlyValid && !isUsableStatus(res.Status, []model.ResourceLink{res}) {
					usable = false
				}

				mu.Lock()
				pendingTasks--
				gateOpened := false
				var pendingEvents []StreamEvent
				if task.tier == 1 && pendingPrimaryTasks > 0 {
					pendingPrimaryTasks--
					if !primaryPendingLocked() {
						gateOpened = true
					}
				}
				checked++
				var single model.UnifiedResource
				verifiedRank := 0
				cardOK := false
				if usable {
					if cardSnap, ok := cards[task.cardID]; ok {
						single = cardSnap
						single.Links = []model.ResourceLink{res}
						single.Platforms = []string{res.Platform}
						single.BestStatus = res.Status
						if res.UpdatedAt != "" {
							single.UpdatedAt = res.UpdatedAt
						}
						single.ID = netutil.HashID("row", cardSnap.ID, linkCompositeKey(res))
						// Recalculate the row after verification.
						scoreCard(&single, req)
						verifiedRank = rowRankTier(single.Score, task.seq, task.tier, single.From99Pan)
						cardOK = true
					}
				}
				isPrimaryRow := task.tier == 1 || (cardOK && effectiveTier(single.Tier, single.From99Pan) == 1)
				if cardOK && !isPrimaryRow && primaryPendingLocked() {
					heldRows = append(heldRows, heldStreamRow{task: task, single: single, res: res, rank: verifiedRank})
					prog := model.StreamProgress{
						Checked: checked, Usable: usableCount, Hidden: hiddenCount,
						Pending: pendingTasks, Held: len(heldRows), Target: target, TookMS: time.Since(start).Milliseconds(),
					}
					mu.Unlock()
					emit(StreamEvent{Stage: "progress", Progress: &prog})
					continue
				}
				limit := target
				if task.fromPublic && !primaryPendingLocked() {
					limit = emitLimit
				}
				canEmit := cardOK && usableCount < limit
				if cardOK && !canEmit && !primaryPendingLocked() && verifiedRank < worstRank {
					withinEmit := usableCount < emitLimit && task.fromPublic
					latePrimary := isPrimaryRow && len(emittedRows) < streamMaxCards
					if withinEmit || latePrimary {
						canEmit = true
					}
				}
				if cardOK && canEmit {
					usableCount++
					if verifiedRank > worstRank {
						worstRank = verifiedRank
					}
					emittedRows = append(emittedRows, rankedRow{rank: verifiedRank, item: single})
					payload := model.StreamLinkPayload{
						Item:    single,
						Link:    res,
						Rank:    verifiedRank,
						Index:   usableCount,
						Pending: pendingTasks,
						Checked: checked,
						Usable:  usableCount,
						Hidden:  hiddenCount,
						Target:  target,
						TookMS:  time.Since(start).Milliseconds(),
					}
					stop := task.fromPublic && !primaryPendingLocked() && usableCount >= emitLimit
					pendingEvents = append(pendingEvents, StreamEvent{Stage: "link", Link: &payload})
					if gateOpened {
						pendingEvents = append(pendingEvents, flushHeldLocked()...)
						if usableCount >= emitLimit {
							stop = true
						}
					}
					mu.Unlock()
					for _, ev := range pendingEvents {
						emit(ev)
					}
					if stop {
						cancelVerify()
					}
					continue
				}
				if cardOK {
					// Usable but beyond the display quota: not an invalid link, so do
					// not report it to the user as "filtered / 失效或无法确认".
					omittedCount++
				} else {
					hiddenCount++
				}
				stopAfterFlush := false
				if gateOpened {
					pendingEvents = flushHeldLocked()
					stopAfterFlush = usableCount >= emitLimit
				}
				prog := model.StreamProgress{
					Checked: checked, Usable: usableCount, Hidden: hiddenCount,
					Pending: pendingTasks, Held: len(heldRows), Target: target, TookMS: time.Since(start).Milliseconds(),
				}
				mu.Unlock()
				for _, ev := range pendingEvents {
					emit(ev)
				}
				emit(StreamEvent{Stage: "progress", Progress: &prog})
				if stopAfterFlush {
					cancelVerify()
				}
			}
		}()
	}

	completePrimarySource := func(n int) {
		if n <= 0 {
			return
		}
		mu.Lock()
		if primarySourcesPending >= n {
			primarySourcesPending -= n
		} else {
			primarySourcesPending = 0
		}
		var flushed []StreamEvent
		if !primaryPendingLocked() {
			flushed = flushHeldLocked()
		}
		mu.Unlock()
		for _, ev := range flushed {
			emit(ev)
		}
	}

	processBatch := func(batchRes []model.SourceResult, fromPublic bool, primarySourceDone bool) {
		mu.Lock()
		allResults = append(allResults, batchRes...)
		for _, r := range batchRes {
			summaries = append(summaries, toSummary(r))
		}
		// Merge everything received so far, then queue unseen links for verification.
		reqAll := req
		reqAll.Page = 1
		reqAll.PageSize = 10000
		reqAll.OnlyValid = false
		snap := a.mergeAndRank(allResults, reqAll, mode, time.Since(start).Milliseconds())

		cardList := snap.Items
		if len(cardList) > streamMaxCards {
			cardList = cardList[:streamMaxCards]
		}
		for _, it := range cardList {
			cards[it.ID] = it
		}
		var newTasks []streamLinkTask
		for _, it := range cardList {
			taskTier := effectiveTier(it.Tier, it.From99Pan)
			for _, l := range it.Links {
				key := it.ID + "|" + linkCompositeKey(l)
				if submitted[key] {
					continue
				}
				submitted[key] = true
				if strings.TrimSpace(l.URL) == "" && strings.TrimSpace(l.ShareID) == "" {
					hiddenCount++
					continue
				}
				if l.Status == model.StatusInvalid && !req.ForceCheck {
					hiddenCount++
					continue
				}
				pendingTasks++
				if taskTier == 1 {
					pendingPrimaryTasks++
				}
				newTasks = append(newTasks, streamLinkTask{
					id: key, cardID: it.ID, link: l, seq: taskSeq,
					rank:       rowRankTier(it.Score, taskSeq, taskTier, it.From99Pan),
					fromPublic: fromPublic, tier: taskTier,
				})
				taskSeq++
			}
		}
		if primarySourceDone && primarySourcesPending > 0 {
			primarySourcesPending--
		}
		var flushed []StreamEvent
		if !primaryPendingLocked() {
			flushed = flushHeldLocked()
		}
		mu.Unlock()
		for _, ev := range flushed {
			emit(ev)
		}
		for _, t := range newTasks {
			if verifyCtx.Err() != nil {
				mu.Lock()
				pendingTasks--
				if t.tier == 1 && pendingPrimaryTasks > 0 {
					pendingPrimaryTasks--
				}
				mu.Unlock()
				continue
			}
			if t.tier == 1 {
				primaryTaskCh <- t
			} else {
				taskCh <- t
			}
		}
	}

	pan99Done := false
	pansouOpen := true
	for !pan99Done || pansouOpen {
		select {
		case batchRes, ok := <-pan99Ch:
			pan99Ch = nil
			pan99Done = true
			if ok && len(batchRes) > 0 {
				processBatch(batchRes, false, pan99IsPrimary)
			} else if pan99IsPrimary {
				completePrimarySource(1)
			}
		case res, ok := <-pansouCh:
			if !ok {
				pansouCh = nil
				pansouOpen = false
				if pansouPrimaryRemaining > 0 {
					completePrimarySource(pansouPrimaryRemaining)
					pansouPrimaryRemaining = 0
				}
				continue
			}
			isPrimaryRes := effectiveTier(res.Tier, false) == 1
			if isPrimaryRes && pansouPrimaryRemaining > 0 {
				pansouPrimaryRemaining--
			}
			processBatch([]model.SourceResult{res}, res.SourceID == "pansou_public", isPrimaryRes)
		}
	}
	// Any tier-1 source whose completion was lost must not keep lower tiers
	// buffered forever.
	completePrimarySource(primarySourcesPending)
	close(primaryTaskCh)
	close(taskCh)
	wg.Wait()

	mu.Lock()
	// Rows still buffered here were only kept waiting for the preferred source
	// and never released (e.g. verification was cut short); count them so the
	// "另有 N 条可用未展开" figure stays truthful.
	omittedCount += len(heldRows)
	heldRows = nil
	if req.Sort == "updated" {
		sort.SliceStable(emittedRows, func(i, j int) bool {
			ti := effectiveTier(emittedRows[i].item.Tier, emittedRows[i].item.From99Pan)
			tj := effectiveTier(emittedRows[j].item.Tier, emittedRows[j].item.From99Pan)
			if ti != tj {
				return ti < tj
			}
			if emittedRows[i].item.From99Pan != emittedRows[j].item.From99Pan {
				return emittedRows[i].item.From99Pan
			}
			ti2, tj2 := parseUpdatedTimestamp(emittedRows[i].item.UpdatedAt), parseUpdatedTimestamp(emittedRows[j].item.UpdatedAt)
			if ti2 != tj2 {
				return ti2 > tj2
			}
			return emittedRows[i].rank < emittedRows[j].rank
		})
	} else {
		sort.SliceStable(emittedRows, func(i, j int) bool { return emittedRows[i].rank < emittedRows[j].rank })
	}
	items := make([]model.UnifiedResource, 0, len(emittedRows))
	for _, r := range emittedRows {
		items = append(items, r.item)
	}
	finalResp := model.SearchResponse{
		OK:            true,
		Query:         req.Query,
		Total:         len(items),
		Page:          1,
		PageSize:      target,
		TookMS:        time.Since(start).Milliseconds(),
		Mode:          mode,
		Items:         items,
		Sources:       summaries,
		VerifiedCount: checked,
		FilteredCount: hiddenCount,
		OmittedCount:  omittedCount,
	}
	mu.Unlock()

	emit(StreamEvent{Stage: "complete", Payload: &finalResp})

	// Cache recently returned items for /api/v1/items/{id}.
	a.recentItemsMu.Lock()
	if len(a.recentItems) > 1000 {
		a.recentItems = make(map[string]model.UnifiedResource)
	}
	for _, it := range finalResp.Items {
		a.recentItems[it.ID] = it
	}
	a.recentItemsMu.Unlock()

	return finalResp
}

func rankLinksForVerify(links []model.ResourceLink) []model.ResourceLink {
	out := append([]model.ResourceLink(nil), links...)
	sort.SliceStable(out, func(i, j int) bool {
		return linkRankWeight(out[i]) > linkRankWeight(out[j])
	})
	return out
}

// linksStatusChanged reports whether verification produced any new status
// information, so callers can skip re-ranking/emitting when nothing changed.
func linksStatusChanged(before, after []model.ResourceLink) bool {
	prev := make(map[string]model.ResourceLink, len(before))
	for _, l := range before {
		prev[l.Platform+":"+l.ShareID+":"+strings.TrimSpace(l.Pwd)] = l
	}
	for _, l := range after {
		key := l.Platform + ":" + l.ShareID + ":" + strings.TrimSpace(l.Pwd)
		old, ok := prev[key]
		if !ok {
			return true
		}
		if old.Status != l.Status || old.StatusMsg != l.StatusMsg || old.CheckedAt != l.CheckedAt || old.UpdatedAt != l.UpdatedAt {
			return true
		}
	}
	return false
}

func mergeVerifiedLinks(original, verified []model.ResourceLink) []model.ResourceLink {
	byKey := make(map[string]model.ResourceLink, len(verified))
	for _, l := range verified {
		byKey[l.Platform+":"+l.ShareID+":"+strings.TrimSpace(l.Pwd)] = l
	}
	out := make([]model.ResourceLink, len(original))
	for i, l := range original {
		if v, ok := byKey[l.Platform+":"+l.ShareID+":"+strings.TrimSpace(l.Pwd)]; ok {
			out[i] = v
		} else {
			out[i] = l
		}
	}
	return out
}

func isMagnetLink(l model.ResourceLink) bool {
	return strings.EqualFold(strings.TrimSpace(l.Platform), "magnet") || netutil.IsMagnetURL(l.URL)
}

func (a *Aggregator) mergeAndRank(results []model.SourceResult, req model.SearchRequest, mode string, tookMS int64) model.SearchResponse {
	degraded := false
	// Collect normalized items across all sources.
	cardMap := make(map[string]*model.UnifiedResource) // normTitle or link key -> card
	linkIndex := make(map[string]string)               // platform:share_id -> cardKey

	for _, sr := range results {
		if sr.Degraded {
			degraded = true
		}
		sourceTier := sr.Tier
		if sourceTier < 1 {
			if sr.SourceType == model.SourceTypePan99 || sr.SourceID == pan99.SourceID {
				sourceTier = 1
			} else {
				sourceTier = 2
			}
		}
		maxRaw := 1.0
		for _, it := range sr.Items {
			if it.RawScore > maxRaw {
				maxRaw = it.RawScore
			}
		}
		for _, sourceItem := range sr.Items {
			// Strip legacy magnet links (including results restored from older
			// caches) so they never surface as cards, verification tasks or
			// bookmark suggestions.
			cleanedLinks := make([]model.ResourceLink, 0, len(sourceItem.Links))
			for _, l := range sourceItem.Links {
				if isMagnetLink(l) {
					continue
				}
				cleanedLinks = append(cleanedLinks, l)
			}
			if len(cleanedLinks) == 0 {
				continue
			}
			sourceItem.Links = cleanedLinks
			sourceItem.Tier = sourceTier
			for _, it := range splitItemByPlatform(sourceItem) {
				if it.Tier < 1 {
					it.Tier = sourceTier
				}
				// A card without any link cannot be opened by the user; drop it
				// so totals and pagination stay consistent with visible items.
				if len(it.Links) == 0 {
					continue
				}
				normScore := 55.0
				if it.RawScore > 0 {
					normScore = math.Min(100, (it.RawScore/maxRaw)*100)
				}
				it.RawScore = normScore

				// Platform filter check (ensures plugins obey filter too).
				if req.Platform != "" {
					wantP := netutil.NormalizePlatform(req.Platform)
					var filtered []model.ResourceLink
					for _, l := range it.Links {
						if l.Platform == wantP {
							filtered = append(filtered, l)
						}
					}
					if len(filtered) == 0 {
						continue
					}
					it.Links = filtered
					it.Platforms = []string{wantP}
				}

				// Find existing card by shared link first, then normalized title.
				cardKey := ""
				for _, l := range it.Links {
					if existingKey, ok := linkIndex[linkCompositeKey(l)]; ok {
						cardKey = existingKey
						break
					}
				}
				nt := tokenizer.Normalize(it.Title)
				primaryPlatform := itemPlatform(it)
				if cardKey == "" && nt != "" {
					titleKey := "t:" + nt + "|p:" + primaryPlatform
					if _, ok := cardMap[titleKey]; ok {
						cardKey = titleKey
					}
				}
				if cardKey == "" {
					if nt != "" {
						cardKey = "t:" + nt + "|p:" + primaryPlatform
					} else {
						cardKey = "i:" + it.ID
					}
					cp := it
					cp.ID = netutil.HashID("agg", cardKey)
					cp.Links = dedupLinks(it.Links)
					cp.Sources = dedupStrings(it.Sources)
					cp.Platforms = platformsFromLinks(cp.Links)
					cardMap[cardKey] = &cp
				} else {
					dst := cardMap[cardKey]
					wasPan99 := dst.From99Pan
					dstTierBefore := effectiveTier(dst.Tier, dst.From99Pan)
					itemTier := effectiveTier(it.Tier, it.From99Pan)
					if itemTier < dstTierBefore {
						dst.Tier = itemTier
					}
					if it.From99Pan {
						dst.From99Pan = true
					}
					takeMeta := itemTier < dstTierBefore || (itemTier == dstTierBefore && it.From99Pan && !wasPan99)
					if it.RawScore > dst.RawScore {
						dst.RawScore = it.RawScore
					}
					if dst.Size == "" && it.Size != "" {
						dst.Size = it.Size
					}
					if dst.Cover == "" && it.Cover != "" {
						dst.Cover = it.Cover
					}
					if dst.Category == "" && it.Category != "" {
						dst.Category = it.Category
					}
					if it.UpdatedAt > dst.UpdatedAt {
						dst.UpdatedAt = it.UpdatedAt
					}
					if it.Year > dst.Year {
						dst.Year = it.Year
					}
					// 合并同一资源的字段：优先采用更高等级搜索源的标题等信息。
					if takeMeta {
						if it.Title != "" {
							dst.Title = it.Title
						}
						if it.Category != "" {
							dst.Category = it.Category
						}
						if it.Size != "" {
							dst.Size = it.Size
						}
						if it.UpdatedAt != "" {
							dst.UpdatedAt = it.UpdatedAt
						}
						if len(it.Tags) > 0 {
							dst.Tags = it.Tags
						}
					}
					dst.Sources = dedupStrings(append(dst.Sources, it.Sources...))
					dst.Links = mergeLinks(dst.Links, it.Links)
					dst.Platforms = platformsFromLinks(dst.Links)
				}

				for _, l := range cardMap[cardKey].Links {
					linkIndex[linkCompositeKey(l)] = cardKey
				}
			}
		}
	}

	items := make([]model.UnifiedResource, 0, len(cardMap))
	for _, ptr := range cardMap {
		if req.VerifyMode != "none" && a.verifier != nil {
			a.verifier.EnrichFromCache(ptr.Links)
		}
		normalizeKnownPwdStatuses(ptr.Links)
		ptr.BestStatus = computeBestStatus(ptr.Links)
		if req.OnlyValid && !isUsableStatus(ptr.BestStatus, ptr.Links) {
			continue
		}
		items = append(items, *ptr)
	}

	// 关键词过滤。
	if req.Query != "" && mode == "search" && len(items) > 0 {
		relevant := make([]model.UnifiedResource, 0, len(items))
		for _, it := range items {
			if tier, _ := titleRelevance(req.Query, it.Title); tier > 0 {
				relevant = append(relevant, it)
			}
		}
		items = relevant
	}

	if len(items) > 0 {
		a.recomputeScoresAndSort(items, req)
	}

	total := len(items)
	start := (req.Page - 1) * req.PageSize
	var pageItems []model.UnifiedResource
	if start < total {
		end := start + req.PageSize
		if end > total {
			end = total
		}
		pageItems = items[start:end]
	} else {
		pageItems = []model.UnifiedResource{}
	}

	return model.SearchResponse{
		OK:       true,
		Query:    req.Query,
		Total:    total,
		Page:     req.Page,
		PageSize: req.PageSize,
		TookMS:   tookMS,
		Mode:     mode,
		Items:    pageItems,
		Degraded: degraded,
	}
}

// splitItemByPlatform keeps links from different cloud drives in separate
// result cards. Users asked for one drive per row; merging Quark + Baidu +
// Xunlei into one card forces them to expand a card to compare unrelated
// links and makes validity states harder to understand.
func splitItemByPlatform(item model.UnifiedResource) []model.UnifiedResource {
	if len(item.Links) <= 1 {
		return []model.UnifiedResource{item}
	}
	groups := make(map[string][]model.ResourceLink)
	order := make([]string, 0, 2)
	for _, link := range item.Links {
		platform := link.Platform
		if platform == "" {
			platform = model.PlatformOther
		}
		if _, ok := groups[platform]; !ok {
			order = append(order, platform)
		}
		groups[platform] = append(groups[platform], link)
	}
	if len(order) <= 1 {
		return []model.UnifiedResource{item}
	}
	out := make([]model.UnifiedResource, 0, len(order))
	for _, platform := range order {
		cp := item
		cp.Links = groups[platform]
		cp.Platforms = []string{platform}
		cp.ID = netutil.HashID("plat", item.ID, platform)
		out = append(out, cp)
	}
	return out
}

func itemPlatform(item model.UnifiedResource) string {
	if len(item.Platforms) > 0 && item.Platforms[0] != "" {
		return item.Platforms[0]
	}
	if len(item.Links) > 0 {
		return item.Links[0].Platform
	}
	return model.PlatformOther
}

func (a *Aggregator) recomputeScoresAndSort(items []model.UnifiedResource, req model.SearchRequest) {
	if len(items) == 0 {
		return
	}
	for i := range items {
		scoreCard(&items[i], req)
	}

	if req.Sort == "updated" {
		sort.SliceStable(items, func(i, j int) bool {
			ti := effectiveTier(items[i].Tier, items[i].From99Pan)
			tj := effectiveTier(items[j].Tier, items[j].From99Pan)
			if ti != tj {
				return ti < tj
			}
			if items[i].From99Pan != items[j].From99Pan {
				return items[i].From99Pan
			}
			ti2, tj2 := parseUpdatedTimestamp(items[i].UpdatedAt), parseUpdatedTimestamp(items[j].UpdatedAt)
			if ti2 != tj2 {
				return ti2 > tj2
			}
			if items[i].Score != items[j].Score {
				return items[i].Score > items[j].Score
			}
			return false
		})
		return
	}

	sort.SliceStable(items, func(i, j int) bool {
		ti := effectiveTier(items[i].Tier, items[i].From99Pan)
		tj := effectiveTier(items[j].Tier, items[j].From99Pan)
		if ti != tj {
			return ti < tj
		}
		if items[i].From99Pan != items[j].From99Pan {
			return items[i].From99Pan
		}
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		return items[i].UpdatedAt > items[j].UpdatedAt
	})
}

const tierPriorityBand = 1_000_000_000

func sourceRequested(req model.SearchRequest, id string) bool {
	if len(req.Sources) == 0 {
		return true
	}
	for _, s := range req.Sources {
		if strings.EqualFold(strings.TrimSpace(s), id) {
			return true
		}
	}
	return false
}

func effectiveTier(tier int, from99 bool) int {
	if tier >= 1 {
		return tier
	}
	if from99 {
		return 1
	}
	return 2
}

// rowRank maps a score to an ascending integer rank.
func rowRank(score float64, seq int, from99Pan bool) int {
	return rowRankTier(score, seq, effectiveTier(0, from99Pan), from99Pan)
}

// rowRankTier maps a score and source tier to an ascending integer rank.
// Tier 1 always precedes tier 2, tier 2 always precedes tier 3, etc.
func rowRankTier(score float64, seq, tier int, from99Pan bool) int {
	if tier < 1 {
		tier = effectiveTier(0, from99Pan)
	}
	scoreRank := int(math.Round((100-score)*10)) * 200000
	if scoreRank < 0 {
		scoreRank = 0
	}
	band := (tier - 1) * tierPriorityBand
	return band + scoreRank + seq
}

// scoreCard computes one card's score without touching aggregator locks.
func scoreCard(it *model.UnifiedResource, req model.SearchRequest) {
	sort.SliceStable(it.Links, func(a, b int) bool {
		sa, sb := linkRankWeight(it.Links[a]), linkRankWeight(it.Links[b])
		if sa != sb {
			return sa > sb
		}
		pa, pb := linkFromPan99(it.Links[a]), linkFromPan99(it.Links[b])
		if pa != pb {
			return pa
		}
		return len(it.Links[a].Sources) > len(it.Links[b].Sources)
	})

	tier, relScore := titleRelevance(req.Query, it.Title)
	score := relScore

	score += it.RawScore * 0.12
	if tier == 0 && req.Query != "" {
		score -= 25
	}

	// Alive status
	switch it.BestStatus {
	case model.StatusValid:
		score += 22
	case model.StatusPwdRequired:
		if hasPwdLink(it.Links) {
			score += 22
		} else {
			score += 8
		}
	case model.StatusUnchecked:
		score += 3
	case model.StatusUnknown:
		score += 2
	case model.StatusInvalid:
		score -= 30
	}

	// Multi-source consensus
	if len(it.Sources) >= 2 {
		score += 6
	}

	// Completeness
	if it.Size != "" {
		score += 3
	}
	if hasPwdLink(it.Links) {
		score += 1
	}
	if len(it.Platforms) >= 2 {
		score += 2
	}
	score += mediaQualityBonus(it.Title)
	score += appQualityBonus(it.Title)

	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	it.Score = math.Round(score*10) / 10
}

// parseUpdatedTimestamp parses the mixed date formats returned by upstream
// sources (RFC3339, "2026-08-04 20:11:57", "2026/12/8 0:00:00", plain dates)
// so "最新更新" sorting is chronological instead of lexicographic.
func parseUpdatedTimestamp(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Unix()
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05", "2006/1/2 15:04:05", "2006/01/02 15:04:05",
		"2006-1-2 15:04:05", "2006-01-02 15:04", "2006/1/2 15:04",
		"2006-01-02", "2006/1/2", "2006-1-2",
	} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.Unix()
		}
	}
	return 0
}

func mediaQualityBonus(title string) float64 {
	t := strings.ToLower(title)
	bonus := 0.0
	for _, kw := range []string{"4k", "2160p", "1080p", "hdr", "web-dl", "蓝光", "原盘", "remux", "杜比"} {
		if strings.Contains(t, kw) {
			bonus += 8
			break
		}
	}
	for _, kw := range []string{"全集", "完结", "全24集", "全26集", "全36集", "全40集", "全1-", "合集", "更24集", "更26集"} {
		if strings.Contains(t, kw) {
			bonus += 6
			break
		}
	}
	return bonus
}

var appVersionPattern = regexp.MustCompile(`(?i)v\d+(?:\.\d+)+`)

func appQualityBonus(title string) float64 {
	t := strings.ToLower(strings.TrimSpace(title))
	if t == "" {
		return 0
	}
	if appVersionPattern.MatchString(t) {
		return 10
	}
	for _, kw := range []string{"盒子版", "tv版", "电视版", "手机版", "安卓版", "安装包", ".apk", "官方版", "正式版", "纯净版"} {
		if strings.Contains(t, kw) {
			return 10
		}
	}
	return 0
}

func linkRankWeight(l model.ResourceLink) int {
	w := 0
	switch l.Status {
	case model.StatusValid:
		w += 100
	case model.StatusPwdRequired:
		if strings.TrimSpace(l.Pwd) != "" {
			w += 100
		} else {
			w += 60
		}
	case model.StatusUnchecked, model.StatusUnknown:
		w += 40
	case model.StatusInvalid:
		w -= 50
	}
	if linkFromPan99(l) {
		w += 15
	}
	if l.Pwd != "" {
		w += 5
	}
	if len(l.Sources) > 1 {
		w += 10
	}
	return w
}

// linkFromPan99 reports whether a link was contributed by the 99pan source.
func linkFromPan99(l model.ResourceLink) bool {
	for _, s := range l.Sources {
		if s == pan99.SourceID {
			return true
		}
	}
	return false
}

func isUsableStatus(status string, links []model.ResourceLink) bool {
	switch status {
	case model.StatusValid:
		return true
	case model.StatusPwdRequired:
		return hasPwdLink(links)
	default:
		return false
	}
}

func computeBestStatus(links []model.ResourceLink) string {
	if len(links) == 0 {
		return model.StatusUnchecked
	}
	hasPwd := false
	hasUnknown := false
	hasUnchecked := false
	allInvalid := true
	normalizeKnownPwdStatuses(links)
	for _, l := range links {
		switch l.Status {
		case model.StatusValid:
			return model.StatusValid
		case model.StatusPwdRequired:
			hasPwd = true
			allInvalid = false
		case model.StatusUnknown:
			hasUnknown = true
			allInvalid = false
		case model.StatusUnchecked:
			hasUnchecked = true
			allInvalid = false
		case model.StatusInvalid:
		default:
			allInvalid = false
		}
	}
	if hasPwd {
		return model.StatusPwdRequired
	}
	if hasUnchecked {
		return model.StatusUnchecked
	}
	if hasUnknown {
		return model.StatusUnknown
	}
	if allInvalid {
		return model.StatusInvalid
	}
	return model.StatusUnchecked
}

func hasPwdLink(links []model.ResourceLink) bool {
	for _, l := range links {
		if strings.TrimSpace(l.Pwd) != "" {
			return true
		}
	}
	return false
}

// normalizeKnownPwdStatuses treats a share that already carries an extraction
// code as usable instead of showing "需要提取码".
func normalizeKnownPwdStatuses(links []model.ResourceLink) {
	for i := range links {
		if links[i].Status == model.StatusPwdRequired && strings.TrimSpace(links[i].Pwd) != "" {
			links[i].Status = model.StatusValid
			links[i].StatusMsg = "有效（已带提取码）"
		}
	}
}

// titleRelevance returns a match tier and score for a title against the query.
func titleRelevance(query, title string) (int, float64) {
	nq := tokenizer.Normalize(query)
	nt := tokenizer.Normalize(title)
	if nq == "" || nt == "" {
		return 0, 0
	}
	if nt == nq {
		return 4, 46
	}
	if strings.HasPrefix(nt, nq) {
		return 3, 40
	}
	if strings.Contains(nt, nq) {
		return 2, 32
	}
	tokens := queryMatchTokens(nq)
	if len(tokens) == 0 {
		return 0, 0
	}
	hit := 0
	for _, tk := range tokens {
		if strings.Contains(nt, tk) {
			hit++
		}
	}
	if float64(hit)/float64(len(tokens)) >= 0.75 {
		return 1, 18
	}
	return 0, 0
}

func queryMatchTokens(nq string) []string {
	rs := []rune(nq)
	if len(rs) < 2 {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for i := 0; i < len(rs)-1; i++ {
		tok := string(rs[i : i+2])
		if _, ok := seen[tok]; ok {
			continue
		}
		seen[tok] = struct{}{}
		out = append(out, tok)
	}
	return out
}

func dedupLinks(links []model.ResourceLink) []model.ResourceLink {
	return mergeLinks(nil, links)
}

// linkCompositeKey identifies a link inside a platform. Links without a
// share id fall back to their URL so unrelated links never collide.
func linkCompositeKey(l model.ResourceLink) string {
	if l.ShareID == "" {
		if l.URL != "" {
			return l.Platform + ":url:" + l.URL
		}
		return l.Platform + ":id:" + l.ID
	}
	return l.Platform + ":" + l.ShareID
}

func mergeLinks(a, b []model.ResourceLink) []model.ResourceLink {
	idxMap := make(map[string]int, len(a)+len(b))
	out := make([]model.ResourceLink, 0, len(a)+len(b))
	add := func(l model.ResourceLink) {
		key := linkCompositeKey(l)
		if idx, ok := idxMap[key]; ok {
			dst := &out[idx]
			if dst.Pwd == "" && l.Pwd != "" {
				dst.Pwd = l.Pwd
			}
			// 99盘返回的链接附带 jump_url / provider_name 等信息，缺失时补齐。
			if len(l.Extra) > 0 {
				if dst.Extra == nil {
					dst.Extra = make(map[string]string, len(l.Extra))
				}
				for k, v := range l.Extra {
					if strings.TrimSpace(dst.Extra[k]) == "" && strings.TrimSpace(v) != "" {
						dst.Extra[k] = v
					}
				}
			}
			// Keep the most informative verification state when the same share
			// arrives from multiple sources (e.g. unchecked online + valid 99pan).
			if linkRankWeight(l) > linkRankWeight(*dst) {
				if l.Status != "" {
					dst.Status = l.Status
					dst.StatusMsg = l.StatusMsg
					dst.CheckedAt = l.CheckedAt
				}
				if dst.URL == "" {
					dst.URL = l.URL
				}
			}
			dst.Sources = dedupStrings(append(dst.Sources, l.Sources...))
			return
		}
		cp := l
		cp.Sources = dedupStrings(cp.Sources)
		idxMap[key] = len(out)
		out = append(out, cp)
	}
	for _, l := range a {
		add(l)
	}
	for _, l := range b {
		add(l)
	}
	return out
}

func dedupStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func platformsFromLinks(links []model.ResourceLink) []string {
	seen := make(map[string]struct{}, len(links))
	for _, l := range links {
		seen[l.Platform] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func toSummary(r model.SourceResult) model.SourceStatusSummary {
	status := "ok"
	if r.Degraded {
		status = "degraded"
	} else if r.Error != "" && len(r.Items) == 0 {
		status = "error"
	}
	return model.SourceStatusSummary{
		ID:        r.SourceID,
		Name:      r.SourceName,
		Type:      r.SourceType,
		Tier:      r.Tier,
		Count:     len(r.Items),
		LatencyMS: r.LatencyMS,
		Status:    status,
		Error:     r.Error,
		Version:   r.Version,
		CacheHit:  r.CacheHit,
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
