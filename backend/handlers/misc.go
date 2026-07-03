package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"ga_manager/models"
	"ga_manager/services"
)

// MiscHandler handles plugins, health, shutdown, file serving, and GA update.
type MiscHandler struct {
	cfg        *models.AppConfig
	instanceMgr *services.InstanceManager
}

func NewMiscHandler(cfg *models.AppConfig, mgr *services.InstanceManager) *MiscHandler {
	return &MiscHandler{cfg: cfg, instanceMgr: mgr}
}

// ListPlugins returns the list of plugin directories.
// GET /api/plugins
func (h *MiscHandler) ListPlugins(w http.ResponseWriter, r *http.Request) {
	pluginsDir := filepath.Join(h.cfg.GARoot, "plugins")
	entries, err := os.ReadDir(pluginsDir)
	if err != nil {
		writeJSON(w, http.StatusOK, []string{})
		return
	}
	var plugins []map[string]string
	for _, e := range entries {
		if e.IsDir() {
			plugins = append(plugins, map[string]string{
				"name": e.Name(),
				"path": filepath.Join(pluginsDir, e.Name()),
			})
		}
	}
	writeJSON(w, http.StatusOK, plugins)
}

// ServeFile serves a file from the GA root directory.
// GET /api/file?path=relative/path
func (h *MiscHandler) ServeFile(w http.ResponseWriter, r *http.Request) {
	relPath := r.URL.Query().Get("path")
	if relPath == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	fullPath := filepath.Join(h.cfg.GARoot, relPath)
	// Security: ensure path is within GA root
	absRoot, _ := filepath.Abs(h.cfg.GARoot)
	absPath, _ := filepath.Abs(fullPath)
	if !strings.HasPrefix(absPath, absRoot) {
		writeError(w, http.StatusForbidden, "access denied")
		return
	}
	http.ServeFile(w, r, fullPath)
}

// UpdateGA performs a git pull in the GA root directory.
// POST /api/ga/update
func (h *MiscHandler) UpdateGA(w http.ResponseWriter, r *http.Request) {
	cmd := exec.Command("git", "pull")
	cmd.Dir = h.cfg.GARoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": false,
			"output":  string(out),
			"error":   err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"output":  string(out),
	})
}

// Health returns a simple health check response.
// GET /api/health
func (h *MiscHandler) Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Shutdown stops all instances and exits the process.
// POST /api/shutdown
func (h *MiscHandler) Shutdown(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "shutting_down"})
	go func() {
		h.instanceMgr.StopAll()
		os.Exit(0)
	}()
}

// AppConfigHandler handles application-level configuration (ga_manager_config.json).
type AppConfigHandler struct {
	cfg *models.AppConfig
}

func NewAppConfigHandler(cfg *models.AppConfig) *AppConfigHandler {
	return &AppConfigHandler{cfg: cfg}
}

// GetAppConfig returns the current application configuration.
// GET /api/config/app
func (h *AppConfigHandler) GetAppConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.cfg)
}

// SaveAppConfig updates and persists the application configuration.
// PUT /api/config/app
func (h *AppConfigHandler) SaveAppConfig(w http.ResponseWriter, r *http.Request) {
	var updated models.AppConfig
	if err := json.NewDecoder(r.Body).Decode(&updated); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	// Update in-memory config
	h.cfg.GARoot = updated.GARoot
	h.cfg.PythonPath = updated.PythonPath
	if updated.Port > 0 {
		h.cfg.Port = updated.Port
	}
	if updated.MaxInstances > 0 {
		h.cfg.MaxInstances = updated.MaxInstances
	}

	// Persist to disk
	configPath := filepath.Join(GetConfigDir(), defaultConfigFile)
	data, _ := json.MarshalIndent(h.cfg, "", "  ")
	if err := os.WriteFile(configPath, data, 0644); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.cfg)
}

// ValidateConfig checks if the configured GA root and Python path are valid.
// GET /api/config/validate
func (h *AppConfigHandler) ValidateConfig(w http.ResponseWriter, r *http.Request) {
	result := map[string]interface{}{
		"ga_root_valid":  false,
		"python_valid":   false,
		"bridge_valid":   false,
	}

	// Check GA root
	if h.cfg.GARoot != "" {
		agentMain := filepath.Join(h.cfg.GARoot, "agentmain.py")
		if _, err := os.Stat(agentMain); err == nil {
			result["ga_root_valid"] = true
		}
	}

	// Check Python path
	if h.cfg.PythonPath != "" {
		cmd := exec.Command(h.cfg.PythonPath, "--version")
		if out, err := cmd.Output(); err == nil {
			result["python_valid"] = true
			result["python_version"] = strings.TrimSpace(string(out))
		}
	}

	// Check bridge
	bridgeFound := false
	bridgeCandidates := []string{
		filepath.Join(h.cfg.GARoot, "bridge_server.py"),
		filepath.Join(h.cfg.GARoot, "ga_bridge.py"),
	}
	for _, bp := range bridgeCandidates {
		if _, err := os.Stat(bp); err == nil {
			bridgeFound = true
			break
		}
	}
	result["bridge_valid"] = bridgeFound

	writeJSON(w, http.StatusOK, result)
}

// DetectGA searches for GA installations on the system.
// GET /api/config/detect-ga
func (h *AppConfigHandler) DetectGA(w http.ResponseWriter, r *http.Request) {
	paths := DetectGAPath()
	writeJSON(w, http.StatusOK, map[string]interface{}{"paths": paths})
}

// --- Exported utility functions (used by main.go loadConfig) ---

const defaultConfigFile = "ga_manager_config.json"

func GetConfigDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		dir := filepath.Join(home, ".ga-manager")
		os.MkdirAll(dir, 0755)
		return dir
	}
	return GetExeDir()
}

func GetExeDir() string {
	exe, _ := os.Executable()
	return filepath.Dir(exe)
}

func DetectPython() string {
	candidates := []string{
		"/opt/homebrew/bin/python3",
		"/usr/local/bin/python3",
		"/usr/bin/python3",
		"/opt/homebrew/bin/python",
		"/usr/local/bin/python",
		"/opt/local/bin/python3",
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append([]string{
			filepath.Join(home, ".pyenv", "shims", "python3"),
			filepath.Join(home, ".local", "bin", "python3"),
			filepath.Join(home, "miniconda3", "bin", "python3"),
			filepath.Join(home, "anaconda3", "bin", "python3"),
		}, candidates...)
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if path, err := exec.LookPath("python3"); err == nil {
		return path
	}
	return "python3"
}

func DetectGAPath() []string {
	var found []string
	home, _ := os.UserHomeDir()

	candidates := []string{
		filepath.Join(home, "GenericAgent"),
		filepath.Join(home, "Desktop", "GenericAgent"),
		filepath.Join(home, "Documents", "GenericAgent"),
		filepath.Join(home, "projects", "GenericAgent"),
		filepath.Join(home, "Developer", "GenericAgent"),
		filepath.Join(home, "code", "GenericAgent"),
		filepath.Join(home, "Code", "GenericAgent"),
		filepath.Join(home, "workspace", "GenericAgent"),
		filepath.Join(home, "dev", "GenericAgent"),
	}

	if runtime.GOOS == "windows" {
		drives := []string{"C:", "D:", "E:"}
		for _, d := range drives {
			candidates = append(candidates,
				filepath.Join(d, "GenericAgent"),
				filepath.Join(d, "projects", "GenericAgent"),
				filepath.Join(d, "dev", "GenericAgent"),
				filepath.Join(d, string(filepath.Separator), "python3_project", "GenericAgent"),
			)
		}
	} else {
		candidates = append(candidates,
			"/opt/GenericAgent",
			filepath.Join(home, ".local", "share", "GenericAgent"),
			filepath.Join(home, "src", "GenericAgent"),
			filepath.Join(home, "git", "GenericAgent"),
			filepath.Join(home, "Library", "GenericAgent"),
		)
	}

	exeDir := GetExeDir()
	candidates = append(candidates, filepath.Join(filepath.Dir(exeDir), "GenericAgent"))
	candidates = append(candidates, filepath.Join(exeDir, "..", "GenericAgent"))

	for _, p := range candidates {
		if p == "" {
			continue
		}
		agentMain := filepath.Join(p, "agentmain.py")
		if _, err := os.Stat(agentMain); err == nil {
			abs, _ := filepath.Abs(p)
			dup := false
			for _, f := range found {
				if strings.EqualFold(f, abs) {
					dup = true
					break
				}
			}
			if !dup {
				found = append(found, abs)
			}
		}
	}
	return found
}

// DefaultConfigFile returns the config file name constant
func DefaultConfigFile() string {
	return defaultConfigFile
}

// GetTodosFile returns the path to the todos persistence file
func GetTodosFile() string {
	return filepath.Join(GetConfigDir(), "todos.json")
}

// Todos handler
type TodosHandler struct{}

func NewTodosHandler() *TodosHandler {
	return &TodosHandler{}
}

// GetTodos returns the saved todos list.
// GET /api/todos
func (h *TodosHandler) GetTodos(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	data, err := os.ReadFile(GetTodosFile())
	if err != nil {
		w.Write([]byte("[]"))
		return
	}
	w.Write(data)
}

// SaveTodos persists the todos list.
// PUT /api/todos
func (h *TodosHandler) SaveTodos(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := os.WriteFile(GetTodosFile(), data, 0644); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}
