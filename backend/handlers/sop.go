package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// SOPHandler handles SOP (Standard Operating Procedure) management.
// SOPs are stored in the GA memory directory.
type SOPHandler struct {
	gaRoot string
}

func NewSOPHandler(gaRoot string) *SOPHandler {
	return &SOPHandler{gaRoot: gaRoot}
}

func (h *SOPHandler) memDir() string {
	return filepath.Join(h.gaRoot, "memory")
}

// sopItem represents a single SOP file entry.
type sopItem struct {
	Name string `json:"name"`
	Type string `json:"type"` // "md", "py", "txt", "dir", "file"
	Size int64  `json:"size"`
}

// List returns all SOPs in the memory directory.
// GET /api/sops/local
func (h *SOPHandler) List(w http.ResponseWriter, r *http.Request) {
	entries, err := os.ReadDir(h.memDir())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{"sops": []string{}, "error": err.Error()})
		return
	}
	var sops []sopItem
	for _, e := range entries {
		name := e.Name()
		if name == "__pycache__" || name == ".git" || strings.HasPrefix(name, ".") {
			continue
		}
		info, _ := e.Info()
		item := sopItem{Name: name}
		if e.IsDir() {
			item.Type = "dir"
		} else if strings.HasSuffix(name, ".md") {
			item.Type = "md"
		} else if strings.HasSuffix(name, ".py") {
			item.Type = "py"
		} else if strings.HasSuffix(name, ".txt") {
			item.Type = "txt"
		} else {
			item.Type = "file"
		}
		if info != nil {
			item.Size = info.Size()
		}
		sops = append(sops, item)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"sops": sops, "count": len(sops)})
}

// Get reads a specific SOP file or lists directory contents.
// GET /api/sops/local/{name...}
func (h *SOPHandler) Get(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	if strings.Contains(name, "..") {
		writeError(w, http.StatusBadRequest, "invalid name")
		return
	}
	fullPath := filepath.Clean(filepath.Join(h.memDir(), name))
	if !strings.HasPrefix(fullPath, filepath.Clean(h.memDir())+string(filepath.Separator)) && fullPath != filepath.Clean(h.memDir()) {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	info, err := os.Stat(fullPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if info.IsDir() {
		entries, _ := os.ReadDir(fullPath)
		var files []string
		for _, e := range entries {
			files = append(files, e.Name())
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"name": name, "type": "dir", "files": files})
		return
	}
	if info.Size() > 200*1024 {
		writeJSON(w, http.StatusOK, map[string]interface{}{"name": name, "type": "file", "content": "[File too large to display]", "size": info.Size()})
		return
	}
	content, err := os.ReadFile(fullPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"name": name, "type": "file", "content": string(content), "size": info.Size()})
}

// Update writes content to an existing SOP file.
// PUT /api/sops/local/{name...}
func (h *SOPHandler) Update(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || strings.Contains(name, "..") {
		writeError(w, http.StatusBadRequest, "invalid name")
		return
	}
	fullPath := filepath.Clean(filepath.Join(h.memDir(), name))
	if !strings.HasPrefix(fullPath, filepath.Clean(h.memDir())+string(filepath.Separator)) {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(body.Content) > 500*1024 {
		writeError(w, http.StatusBadRequest, "content too large (max 500KB)")
		return
	}
	// Backup existing file
	if _, err := os.Stat(fullPath); err == nil {
		os.Rename(fullPath, fullPath+".bak")
	}
	os.MkdirAll(filepath.Dir(fullPath), 0755)
	if err := os.WriteFile(fullPath, []byte(body.Content), 0644); err != nil {
		writeError(w, http.StatusInternalServerError, "write failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "name": name})
}

// Create creates a new SOP file.
// POST /api/sops/local
func (h *SOPHandler) Create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if body.Name == "" || strings.Contains(body.Name, "..") || strings.Contains(body.Name, "/") || strings.Contains(body.Name, "\\") {
		writeError(w, http.StatusBadRequest, "invalid name")
		return
	}
	fullPath := filepath.Join(h.memDir(), body.Name)
	if _, err := os.Stat(fullPath); err == nil {
		writeError(w, http.StatusConflict, "file already exists")
		return
	}
	if err := os.WriteFile(fullPath, []byte(body.Content), 0644); err != nil {
		writeError(w, http.StatusInternalServerError, "write failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "name": body.Name})
}

// Delete soft-deletes a SOP file (renames to .deleted).
// DELETE /api/sops/local/{name...}
func (h *SOPHandler) Delete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || strings.Contains(name, "..") {
		writeError(w, http.StatusBadRequest, "invalid name")
		return
	}
	fullPath := filepath.Clean(filepath.Join(h.memDir(), name))
	if !strings.HasPrefix(fullPath, filepath.Clean(h.memDir())+string(filepath.Separator)) {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	if _, err := os.Stat(fullPath); err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	os.Rename(fullPath, fullPath+".deleted")
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "name": name})
}

// SophubSearch proxies search requests to the SopHub platform.
// GET /api/sophub/search?q=...
func (h *SOPHandler) SophubSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	resp, err := http.Get("https://fudankw.cn/sophub/api/sops?q=" + q)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	io.Copy(w, resp.Body)
}

// SophubDownload proxies download requests to the SopHub platform.
// GET /api/sophub/download/{sopId}
func (h *SOPHandler) SophubDownload(w http.ResponseWriter, r *http.Request) {
	sopId := r.PathValue("sopId")
	if sopId == "" {
		parts := strings.Split(r.URL.Path, "/")
		if len(parts) > 0 {
			sopId = parts[len(parts)-1]
		}
	}
	resp, err := http.Get("https://fudankw.cn/sophub/api/sops/" + sopId + "/download")
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	for k, v := range resp.Header {
		w.Header().Set(k, v[0])
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}
