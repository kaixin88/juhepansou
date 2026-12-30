package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kaixin88/qidianpansou/internal/model"
)

type jsonRPCReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	// AI (MCP) access is opt-in and off by default. The switch is managed from
	// the console's "AI 调用" page or the settings page.
	if cfg, err := s.store.GetSettings(); err != nil || !cfg.AIEnabled {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"ok":          false,
			"ai_disabled": true,
			"error":       "AI 调用功能未开启，请在控制台「AI 调用」中开启",
		})
		return
	}
	var req jsonRPCReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      nil,
			"error":   map[string]any{"code": -32700, "message": "parse error"},
		})
		return
	}
	// JSON-RPC notifications (no id), such as notifications/initialized, must
	// not receive a JSON-RPC response; Streamable HTTP expects 202 Accepted.
	if req.ID == nil && strings.HasPrefix(req.Method, "notifications/") {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	reply := func(result any) {
		writeJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  result,
		})
	}
	replyErr := func(code int, msg string) {
		writeJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"error":   map[string]any{"code": code, "message": msg},
		})
	}

	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		pv := strings.TrimSpace(p.ProtocolVersion)
		if pv == "" || len(pv) > 32 {
			pv = "2024-11-05"
		}
		reply(map[string]any{
			"protocolVersion": pv,
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "qidianpansou",
				"version": "1.3.1",
			},
		})
	case "ping":
		reply(map[string]any{})
	case "tools/list":
		reply(map[string]any{
			"tools": []map[string]any{
				{
					"name":        "search_resources",
					"description": "多源聚合搜索网盘资源，逐条匿名检测链接后仅返回可访问结果（失效/未确认链接已过滤）。",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"q":          map[string]any{"type": "string", "description": "搜索关键词"},
							"platform":   map[string]any{"type": "string", "description": "可选网盘过滤: quark/baidu/uc/139/aliyun/115/123/tianyi/xunlei/pikpak"},
							"page_size":  map[string]any{"type": "integer", "description": "返回条数，默认 10"},
							"only_valid": map[string]any{"type": "boolean", "description": "是否仅返回有效/带码资源"},
						},
						"required": []string{"q"},
					},
				},
				{
					"name":        "get_item",
					"description": "按聚合资源 ID 获取详情与全部网盘链接。",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{"id": map[string]any{"type": "string"}},
						"required":   []string{"id"},
					},
				},
				{
					"name":        "verify_links",
					"description": "匿名校验网盘分享链接是否有效（零 Cookie）。",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"urls": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						},
						"required": []string{"urls"},
					},
				},
				{
					"name":        "list_sources",
					"description": "查看当前所有搜索来源的状态：99盘搜索 API（含调用额度/最近延迟/错误）与内置 PanSou 插件。",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
				},
				{
					"name":        "list_subscriptions",
					"description": "查看用户的常用分享地址收藏（含链接状态、内容摘要与更新提示）。",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
				},
				{
					"name":        "add_link_subscription",
					"description": "添加一条常用分享地址收藏（自动识别网盘与提取码，保存后定期匿名检测状态与内容更新）。",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"url":   map[string]any{"type": "string"},
							"title": map[string]any{"type": "string"},
							"pwd":   map[string]any{"type": "string"},
						},
						"required": []string{"url"},
					},
				},
			},
		})
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			replyErr(-32602, "invalid params")
			return
		}
		out, err := s.execMCPTool(r, p.Name, p.Arguments)
		if err != nil {
			reply(map[string]any{
				"isError": true,
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
			})
			return
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		reply(map[string]any{
			"content": []map[string]any{{"type": "text", "text": string(b)}},
		})
	default:
		replyErr(-32601, "method not found: "+req.Method)
	}
}

func (s *Server) execMCPTool(r *http.Request, name string, args map[string]any) (any, error) {
	str := func(k string) string {
		if v, ok := args[k].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	switch name {
	case "search_resources":
		ps := 10
		if v, ok := args["page_size"].(float64); ok && v > 0 {
			ps = int(v)
		}
		ov, _ := args["only_valid"].(bool)
		// MCP results must also be verified: use the streaming full-verify
		// pipeline (blocks until rows are verified, returns only usable links).
		ctx, cancel := context.WithTimeout(r.Context(), s.searchTimeout(model.SearchRequest{VerifyMode: "stream"}))
		defer cancel()
		resp := s.agg.Search(ctx, model.SearchRequest{
			Query:      str("q"),
			Page:       1,
			PageSize:   ps,
			Platform:   str("platform"),
			OnlyValid:  ov,
			VerifyMode: "stream",
		}, false)
		return resp, nil
	case "get_item":
		it, ok := s.agg.GetItem(str("id"))
		if !ok {
			return nil, fmt.Errorf("item not found")
		}
		return it, nil
	case "verify_links":
		rawList, _ := args["urls"].([]any)
		var links []model.ResourceLink
		for _, u := range rawList {
			if len(links) >= 20 {
				break
			}
			if us, ok := u.(string); ok && strings.TrimSpace(us) != "" {
				links = append(links, model.ResourceLink{URL: us})
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		return s.verifier.VerifyBatch(ctx, links, true, len(links)), nil
	case "list_sources":
		return map[string]any{
			"pan99":   s.pan99Eng.Status(),
			"plugins": s.pansouEng.ListStatuses(),
		}, nil
	case "list_subscriptions":
		ls, _ := s.store.ListLinkSubscriptions()
		return map[string]any{"links": ls, "has_update_total": s.store.CountLinkUpdates()}, nil
	case "add_link_subscription":
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		saved, err := s.subs.AddOrUpdateLink(ctx, model.LinkSubscription{
			URL:       str("url"),
			Title:     str("title"),
			Pwd:       str("pwd"),
			AutoCheck: true,
		}, true)
		return saved, err
	default:
		return nil, fmt.Errorf("unknown tool: %s", name)
	}
}
