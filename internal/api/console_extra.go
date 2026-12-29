package api

import (
	"net/http"

	"github.com/kaixin88/qidianpansou/internal/appcatalog"
)

func (s *Server) handleSourcesConfig(w http.ResponseWriter, r *http.Request) {
	if s.fixedEdition {
		http.NotFound(w, r)
		return
	}
	if s.catalogMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "搜索源配置模块未初始化"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.writeSourcesView(w, s.catalogMgr.Views())
	case http.MethodPut, http.MethodPost:
		var body struct {
			Updates []appcatalog.SourceUpdate `json:"updates"`
			ID      string                    `json:"id"`
			Level   *int                      `json:"level"`
			Enabled *bool                     `json:"enabled"`
		}
		if err := decodeJSONBody(w, r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		updates := body.Updates
		if len(updates) == 0 && body.ID != "" {
			updates = append(updates, appcatalog.SourceUpdate{ID: body.ID, Level: body.Level, Enabled: body.Enabled})
		}
		view, err := s.catalogMgr.UpdateSources(updates)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.writeSourcesView(w, view)
	case http.MethodDelete:
		view, err := s.catalogMgr.ResetOverrides()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.writeSourcesView(w, view)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}

func (s *Server) handleSourcesSync(w http.ResponseWriter, r *http.Request) {
	if s.fixedEdition {
		http.NotFound(w, r)
		return
	}
	if s.catalogMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "搜索源配置模块未初始化"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	st, err := s.catalogMgr.Sync(r.Context(), true)
	view := s.catalogMgr.Views()
	resp := map[string]any{
		"ok":            err == nil,
		"status":        st,
		"sources":       view.Sources,
		"level_options": view.Levels,
	}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) writeSourcesView(w http.ResponseWriter, view appcatalog.ConfigView) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"status":        view.Status,
		"sources":       view.Sources,
		"level_options": view.Levels,
	})
}

func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if s.fixedEdition {
		http.NotFound(w, r)
		return
	}
	if s.updaterSvc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "更新模块未初始化"})
		return
	}
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "update": s.updaterSvc.Status()})
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if s.fixedEdition {
		http.NotFound(w, r)
		return
	}
	if s.updaterSvc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "更新模块未初始化"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	st, err := s.updaterSvc.Check(r.Context())
	resp := map[string]any{"ok": err == nil, "update": st}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if s.fixedEdition {
		http.NotFound(w, r)
		return
	}
	if s.updaterSvc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "更新模块未初始化"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	res, err := s.updaterSvc.Apply(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res, "update": s.updaterSvc.Status()})
}
