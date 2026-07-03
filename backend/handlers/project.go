package handlers

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"ga_manager/services"
)

// ProjectHandler handles project-level operations (scan, browse).
// Each instance can have its own project directory.
type ProjectHandler struct {
	manager *services.InstanceManager
}

func NewProjectHandler(mgr *services.InstanceManager) *ProjectHandler {
	return &ProjectHandler{manager: mgr}
}

// FileEntry represents a file or directory in a project tree scan.
type FileEntry struct {
	Name     string      `json:"name"`
	Type     string      `json:"type"`
	Children []FileEntry `json:"children,omitempty"`
}

// Scan scans a directory tree structure.
// POST /api/project/scan
// Body: {"path": "..."} or {"instance_id": "..."} (uses instance's projectDir)
func (h *ProjectHandler) Scan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path       string `json:"path"`
		InstanceID string `json:"instance_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// Resolve path: explicit path takes priority, then instance's projectDir
	scanPath := req.Path
	if scanPath == "" && req.InstanceID != "" {
		inst, err := h.manager.Get(req.InstanceID)
		if err == nil && inst.ProjectDir != "" {
			scanPath = inst.ProjectDir
		}
	}

	if scanPath == "" {
		writeError(w, http.StatusBadRequest, "path is required (or provide instance_id with a configured project)")
		return
	}

	info, err := os.Stat(scanPath)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, "directory not found")
		return
	}

	tree := scanDir(scanPath, 0)

	// Read key files for project context summary
	keyFiles := []string{
		"README.md", "readme.md", "package.json", "Cargo.toml",
		"go.mod", "pyproject.toml", "requirements.txt", "Makefile",
	}
	summaries := map[string]string{}
	for _, kf := range keyFiles {
		fp := filepath.Join(scanPath, kf)
		if data, err := os.ReadFile(fp); err == nil {
			content := string(data)
			if len(content) > 500 {
				content = content[:500] + "..."
			}
			summaries[kf] = content
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"path":      scanPath,
		"name":      filepath.Base(scanPath),
		"tree":      tree,
		"summaries": summaries,
	})
}

// Browse opens a native folder picker dialog.
// POST /api/project/browse
func (h *ProjectHandler) Browse(w http.ResponseWriter, r *http.Request) {
	var selectedPath string
	var err error

	switch runtime.GOOS {
	case "windows":
		cmd := exec.Command("powershell", "-NoProfile", "-STA", "-Command",
			`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; `+
				`Add-Type -AssemblyName System.Windows.Forms; `+
				`$f = New-Object System.Windows.Forms.FolderBrowserDialog; `+
				`$f.Description = 'Select Project Folder'; `+
				`$f.ShowNewFolderButton = $true; `+
				`$f.RootFolder = 'MyComputer'; `+
				`if ($f.ShowDialog() -eq 'OK') { Write-Output $f.SelectedPath } else { Write-Output '' }`)
		out, e := cmd.Output()
		err = e
		selectedPath = strings.TrimSpace(string(out))
	case "darwin":
		cmd := exec.Command("osascript", "-e",
			`set theFolder to choose folder with prompt "Select Project Folder"
return POSIX path of theFolder`)
		out, e := cmd.Output()
		err = e
		selectedPath = strings.TrimSpace(string(out))
		selectedPath = strings.TrimSuffix(selectedPath, "/")
	default:
		// Linux: try zenity, then kdialog
		cmd := exec.Command("zenity", "--file-selection", "--directory", "--title=Select Project Folder")
		out, e := cmd.Output()
		if e != nil {
			cmd = exec.Command("kdialog", "--getexistingdirectory", ".")
			out, e = cmd.Output()
		}
		err = e
		selectedPath = strings.TrimSpace(string(out))
	}

	if err != nil || selectedPath == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{"path": "", "cancelled": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"path": selectedPath, "name": filepath.Base(selectedPath)})
}

// scanDir recursively scans a directory tree up to maxDepth levels.
func scanDir(dir string, depth int) []FileEntry {
	if depth > 3 {
		return nil
	}
	entries, _ := os.ReadDir(dir)
	skip := map[string]bool{
		"node_modules": true, ".git": true, "__pycache__": true,
		"venv": true, ".venv": true, "dist": true,
		"build": true, ".next": true,
	}
	var result []FileEntry
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") && name != ".env.example" {
			continue
		}
		if skip[name] {
			continue
		}
		entry := FileEntry{Name: name}
		if e.IsDir() {
			entry.Type = "dir"
			entry.Children = scanDir(filepath.Join(dir, name), depth+1)
		} else {
			entry.Type = "file"
		}
		result = append(result, entry)
	}
	return result
}
