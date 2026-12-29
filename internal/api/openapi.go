package api

// BuildOpenAPISpec returns the OpenAPI 3.0 specification for 聚合网盘搜索.
func BuildOpenAPISpec(serverURL string) map[string]any {
	if serverURL == "" {
		serverURL = "http://localhost:8080"
	}
	return map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "聚合网盘搜索 API",
			"version":     "1.0.0",
			"description": "零登录、零 Cookie 的多网盘聚合搜索服务，搜索结果经匿名检测后仅返回可访问链接，支持常用分享地址收藏与内容更新提醒。",
		},
		"servers": []map[string]any{
			{"url": serverURL},
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"ApiKeyHeader": map[string]any{
					"type": "apiKey",
					"in":   "header",
					"name": "X-API-Key",
				},
				"BearerAuth": map[string]any{
					"type":   "http",
					"scheme": "bearer",
				},
			},
		},
		"security": []map[string]any{
			{"ApiKeyHeader": []string{}},
			{"BearerAuth": []string{}},
		},
		"paths": map[string]any{
			"/api/v1/health": map[string]any{
				"get": map[string]any{
					"summary":  "健康检查（无需 API Key）",
					"security": []any{},
					"responses": map[string]any{
						"200": map[string]any{"description": "OK"},
					},
				},
			},
			"/api/v1/search": map[string]any{
				"get": map[string]any{
					"summary": "多源聚合搜索",
					"parameters": []map[string]any{
						{"name": "q", "in": "query", "required": false, "schema": map[string]any{"type": "string"}, "description": "搜索关键词；为空时返回最新收录"},
						{"name": "page", "in": "query", "schema": map[string]any{"type": "integer", "default": 1}},
						{"name": "page_size", "in": "query", "schema": map[string]any{"type": "integer", "default": 20}},
						{"name": "platform", "in": "query", "schema": map[string]any{"type": "string"}, "description": "quark/baidu/uc/139/aliyun/115/123/tianyi/xunlei/pikpak/magnet/direct"},
						{"name": "category", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "sort", "in": "query", "schema": map[string]any{"type": "string", "enum": []string{"relevance", "updated"}}},
						{"name": "only_valid", "in": "query", "schema": map[string]any{"type": "boolean"}},
						{"name": "verify", "in": "query", "schema": map[string]any{"type": "string", "enum": []string{"stream", "cache", "lazy", "none"}, "default": "stream"}, "description": "默认为 stream：逐条匿名检测所有候选链接并仅返回有效/需提取码的结果（失效或无法确认的已过滤）"},
						{"name": "format", "in": "query", "schema": map[string]any{"type": "string", "enum": []string{"json", "text"}}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "聚合搜索结果"}},
				},
			},
			"/api/v1/search/stream": map[string]any{
				"get": map[string]any{
					"summary":   "SSE 流式聚合搜索（link 事件逐条推送已检测可用的链接，progress 显示检测进度，complete 结束）",
					"responses": map[string]any{"200": map[string]any{"description": "text/event-stream"}},
				},
			},
			"/api/v1/items/{id}": map[string]any{
				"get": map[string]any{
					"summary": "获取单条聚合资源详情",
					"parameters": []map[string]any{
						{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "资源详情"}},
				},
			},
			"/api/v1/verify": map[string]any{
				"post": map[string]any{
					"summary": "批量/单条匿名验活网盘分享链接",
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"force": map[string]any{"type": "boolean"},
										"links": map[string]any{
											"type": "array",
											"items": map[string]any{
												"type": "object",
												"properties": map[string]any{
													"url": map[string]any{"type": "string"},
													"pwd": map[string]any{"type": "string"},
												},
											},
										},
									},
								},
							},
						},
					},
					"responses": map[string]any{"200": map[string]any{"description": "验活结果"}},
				},
			},
			"/api/v1/sources": map[string]any{
				"get": map[string]any{
					"summary":   "查看 99盘搜索与内置 PanSou 插件状态",
					"responses": map[string]any{"200": map[string]any{"description": "数据源状态"}},
				},
			},

			"/api/v1/subscriptions/links": map[string]any{
				"get":  map[string]any{"summary": "列出常用分享地址收藏（含状态、内容摘要与更新提示）", "responses": map[string]any{"200": map[string]any{"description": "OK"}}},
				"post": map[string]any{"summary": "添加常用分享地址收藏", "responses": map[string]any{"200": map[string]any{"description": "OK"}}},
			},
			"/mcp": map[string]any{
				"post": map[string]any{
					"summary":   "MCP JSON-RPC 2.0 工具端点（需 API Key；需在控制台「AI 调用」中开启，默认关闭）",
					"responses": map[string]any{"200": map[string]any{"description": "JSON-RPC 2.0 Response"}, "403": map[string]any{"description": "AI 调用未开启"}},
				},
			},
		},
	}
}
