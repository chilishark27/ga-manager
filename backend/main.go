package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"ga_manager/handlers"
	"ga_manager/hive2"
	"ga_manager/models"
	"ga_manager/services"
)

func main() {
	// Strict single-instance enforcement via OS-level mutex
	releaseMutex := ensureSingleInstance()
	defer releaseMutex()

	cfg := loadConfig()

	log.Printf("[GA Manager] Starting on port %d", cfg.Port)
	log.Printf("[GA Manager] GA Root: %s", cfg.GARoot)
	log.Printf("[GA Manager] Python: %s", cfg.PythonPath)
	log.Printf("[GA Manager] Exe dir: %s", handlers.GetExeDir())
	if cwd, err := os.Getwd(); err == nil {
		log.Printf("[GA Manager] Working dir: %s", cwd)
	}

	// Initialize services
	instanceMgr := services.NewInstanceManager(cfg)
	instanceMgr.RestoreInstances()
	instanceMgr.StartHealthMonitor(30*time.Second, true)
	instanceMgr.StartMemoryWatcher(cfg.GARoot)
	configSvc := services.NewConfigService(cfg.GARoot, cfg.PythonPath)

	// Initialize handlers
	instHandler := handlers.NewInstanceHandler(instanceMgr)
	wsHandler := handlers.NewWSHandler(instanceMgr)
	cfgHandler := handlers.NewConfigHandler(configSvc)
	featHandler := handlers.NewFeaturesHandler(instanceMgr)
	skillTreeHandler := handlers.NewSkillTreeHandler(cfg.GARoot)
	visionHandler := handlers.NewVisionHandler(instanceMgr, cfg.GARoot)
	adbHandler := handlers.NewADBHandler()
	replayHandler := handlers.NewReplayHandler(cfg.GARoot)
	conductorHandler := handlers.NewConductorHandler(cfg.GARoot, cfg.PythonPath)
	chatHandler := handlers.NewChatHandler(instanceMgr)
	discoverHandler := handlers.NewDiscoverHandler()
	supervisorHandler := handlers.NewSupervisorHandler(instanceMgr)
	hiveHandler := handlers.NewHiveHandler(cfg)
	hiveHandler.SetConductor(conductorHandler)
	gitHandler := handlers.NewGitHandler()

	// New refactored handlers
	miscHandler := handlers.NewMiscHandler(cfg, instanceMgr)
	appCfgHandler := handlers.NewAppConfigHandler(cfg)
	sopHandler := handlers.NewSOPHandler(cfg.GARoot)
	projectHandler := handlers.NewProjectHandler(instanceMgr)
	todosHandler := handlers.NewTodosHandler()

	// Setup routes
	mux := http.NewServeMux()

	// ─── Instance management ───────────────────────────────────────
	mux.HandleFunc("GET /api/instances", instHandler.List)
	mux.HandleFunc("POST /api/instances", instHandler.Create)
	mux.HandleFunc("POST /api/instances/adopt", instHandler.Adopt)
	mux.HandleFunc("GET /api/instances/{id}", instHandler.Get)
	mux.HandleFunc("POST /api/instances/{id}/start", instHandler.Start)
	mux.HandleFunc("POST /api/instances/{id}/stop", instHandler.Stop)
	mux.HandleFunc("DELETE /api/instances/{id}", instHandler.Remove)
	mux.HandleFunc("PUT /api/instances/{id}/name", instHandler.Rename)
	mux.HandleFunc("PATCH /api/instances/{id}/project", instHandler.SetProject)

	// ─── Instance logs & config ────────────────────────────────────
	mux.HandleFunc("GET /api/instances/{id}/logs", instHandler.Logs)
	mux.HandleFunc("GET /api/instances/{id}/config", instHandler.GetConfig)
	mux.HandleFunc("PUT /api/instances/{id}/config", instHandler.SaveConfig)

	// ─── Chat & control ────────────────────────────────────────────
	mux.HandleFunc("POST /api/instances/{id}/chat", chatHandler.SendMessage)
	mux.HandleFunc("POST /api/instances/{id}/clear", chatHandler.ClearChat)
	mux.HandleFunc("POST /api/instances/{id}/interrupt", chatHandler.Interrupt)
	mux.HandleFunc("POST /api/instances/{id}/budget", chatHandler.SetBudget)
	mux.HandleFunc("PATCH /api/instances/{id}/config", chatHandler.UpdateConfig)
	mux.HandleFunc("GET /api/instances/{id}/sessions", chatHandler.ListSessions)
	mux.HandleFunc("GET /api/instances/{id}/sessions/{file}", chatHandler.GetSessionContent)
	mux.HandleFunc("POST /api/instances/{id}/sessions/rename", chatHandler.RenameSession)
	mux.HandleFunc("GET /api/instances/{id}/chat/search", chatHandler.SearchMessages)

	// ─── WebSocket ─────────────────────────────────────────────────
	mux.HandleFunc("GET /api/instances/{id}/ws", wsHandler.Handle)

	// ─── Extended features ─────────────────────────────────────────
	mux.HandleFunc("GET /api/instances/{id}/logs/stream", featHandler.GetLogs)
	mux.HandleFunc("GET /api/instances/{id}/chat/history", featHandler.GetChatHistory)
	mux.HandleFunc("GET /api/instances/{id}/chat/export", featHandler.ExportChat)
	mux.HandleFunc("GET /api/instances/{id}/health", featHandler.GetHealth)
	mux.HandleFunc("GET /api/instances/{id}/resources", featHandler.GetResources)
	mux.HandleFunc("GET /api/system/resources", featHandler.GetSystemResources)
	mux.HandleFunc("POST /api/instances/{id}/restart", featHandler.RestartInstance)
	mux.HandleFunc("POST /api/instances/{id}/forward", featHandler.ForwardMessage)
	mux.HandleFunc("GET /api/instances/{id}/tasks", featHandler.GetScheduledTasks)
	mux.HandleFunc("POST /api/instances/{id}/tasks", featHandler.AddScheduledTask)
	mux.HandleFunc("DELETE /api/instances/{id}/tasks/{taskId}", featHandler.RemoveScheduledTask)
	mux.HandleFunc("POST /api/instances/{id}/quick", featHandler.QuickCommand)
	mux.HandleFunc("POST /api/instances/batch/start", featHandler.StartAll)
	mux.HandleFunc("POST /api/instances/batch/stop", featHandler.StopAll)
	mux.HandleFunc("GET /api/instances/{id}/tokens", featHandler.GetTokenStats)
	mux.HandleFunc("GET /api/instances/{id}/costs", featHandler.GetCosts)

	// ─── Discover ──────────────────────────────────────────────────
	mux.HandleFunc("GET /api/discover", discoverHandler.Discover)

	// ─── Supervisor ────────────────────────────────────────────────
	mux.HandleFunc("GET /api/supervisor/status", supervisorHandler.Status)
	mux.HandleFunc("POST /api/supervisor/start", supervisorHandler.Start)
	mux.HandleFunc("POST /api/supervisor/stop", supervisorHandler.Stop)

	// ─── Hive v1 ──────────────────────────────────────────────────
	mux.HandleFunc("POST /api/hive/start", hiveHandler.Start)
	mux.HandleFunc("POST /api/hive/stop", hiveHandler.Stop)
	mux.HandleFunc("GET /api/hive/status", hiveHandler.Status)
	mux.HandleFunc("GET /api/hive/posts", hiveHandler.GetPosts)
	mux.HandleFunc("GET /api/hive/authors", hiveHandler.GetAuthors)
	mux.HandleFunc("GET /api/hive/poll", hiveHandler.Poll)
	mux.HandleFunc("POST /api/hive/post", hiveHandler.PostMessage)
	mux.HandleFunc("GET /api/hive/history", hiveHandler.ListRunHistory)
	mux.HandleFunc("GET /api/hive/history/record", hiveHandler.GetRunRecord)
	mux.HandleFunc("DELETE /api/hive/history/record", hiveHandler.DeleteRunRecord)
	mux.HandleFunc("POST /api/hive/resume", hiveHandler.Resume)
	mux.HandleFunc("GET /api/hive/files", hiveHandler.ListFiles)
	mux.HandleFunc("POST /api/hive/upload", hiveHandler.UploadFile)
	mux.HandleFunc("GET /api/hive/subagents", hiveHandler.SubagentStatus)
	mux.HandleFunc("GET /api/hive/presets", hiveHandler.ListPresets)
	mux.HandleFunc("GET /api/hive/dashboard", hiveHandler.Dashboard)

	// ─── Hive v2 (Task Graph engine) ──────────────────────────────
	hive2ProjectsDir := filepath.Join(cfg.GARoot, "hive_projects")
	hive2EventBus := hive2.NewEventBus()
	hive2Store := hive2.NewProjectStore(hive2ProjectsDir)
	hive2Engine := hive2.NewTaskEngine(hive2Store, hive2EventBus)
	hive2Engine.StartTimeoutChecker(60 * time.Second)
	hive2Context := hive2.NewContextStore(hive2Store)
	hive2Tracker := hive2.NewFileTracker(hive2Store, hive2EventBus)
	hive2Tracker.Start(30 * time.Second)
	hive2Templates := hive2.NewTemplateLibrary(filepath.Join(cfg.GARoot, "hive_templates"))
	hive2Templates.InstallBuiltinTemplates()
	hive2PoolCfg := hive2.HiveGlobalConfig{MaxConcurrentProjects: 3, MaxGAWorkersTotal: 5, MaxClaudeSessionsTotal: 2, WorkerPoolShared: true}
	hive2Pool := hive2.NewWorkerPool(hive2PoolCfg, hive2Engine, hive2Store, hive2EventBus)
	_ = hive2.NewWebhookDispatcher(hive2Store, hive2EventBus)
	hive2Runner := hive2.NewRunner(cfg.GARoot, cfg.PythonPath, cfg.Port)

	hive2Handler := handlers.NewHive2Handler(handlers.Hive2Config{
		GARoot: cfg.GARoot, Store: hive2Store, Engine: hive2Engine, Context: hive2Context,
		Tracker: hive2Tracker, Pool: hive2Pool, Templates: hive2Templates, EventBus: hive2EventBus,
		Runner: hive2Runner,
	})

	mux.HandleFunc("GET /api/hive2/projects", hive2Handler.ListProjects)
	mux.HandleFunc("POST /api/hive2/projects", hive2Handler.CreateProject)
	mux.HandleFunc("GET /api/hive2/projects/{id}", hive2Handler.GetProject)
	mux.HandleFunc("POST /api/hive2/projects/{id}/tasks", hive2Handler.AddTasks)
	mux.HandleFunc("GET /api/hive2/projects/{id}/tasks/next", hive2Handler.GetNextTask)
	mux.HandleFunc("POST /api/hive2/projects/{id}/tasks/{tid}/claim", hive2Handler.ClaimTask)
	mux.HandleFunc("POST /api/hive2/projects/{id}/tasks/{tid}/complete", hive2Handler.CompleteTask)
	mux.HandleFunc("POST /api/hive2/projects/{id}/tasks/{tid}/fail", hive2Handler.FailTask)
	mux.HandleFunc("GET /api/hive2/projects/{id}/context", hive2Handler.ListContext)
	mux.HandleFunc("POST /api/hive2/projects/{id}/context", hive2Handler.WriteContext)
	mux.HandleFunc("GET /api/hive2/projects/{id}/context/{key}", hive2Handler.ReadContext)
	mux.HandleFunc("GET /api/hive2/projects/{id}/artifacts", hive2Handler.ListArtifacts)
	mux.HandleFunc("GET /api/hive2/projects/{id}/artifacts/preview", hive2Handler.PreviewArtifact)
	mux.HandleFunc("GET /api/hive2/projects/{id}/logs/{taskId}", hive2Handler.GetTaskLog)
	mux.HandleFunc("GET /api/hive2/templates", hive2Handler.ListTemplates)
	mux.HandleFunc("GET /api/hive2/pool/stats", hive2Handler.PoolStats)
	mux.HandleFunc("DELETE /api/hive2/projects/{id}", hive2Handler.DeleteProject)
	mux.HandleFunc("POST /api/hive2/projects/{id}/start", hive2Handler.StartProject)
	mux.HandleFunc("POST /api/hive2/projects/{id}/stop", hive2Handler.StopProject)
	mux.HandleFunc("GET /api/hive2/projects/{id}/runner", hive2Handler.GetRunnerLogs)

	// ─── Git ───────────────────────────────────────────────────────
	mux.HandleFunc("GET /api/git/worktrees", gitHandler.ListWorktrees)
	mux.HandleFunc("POST /api/git/worktrees", gitHandler.CreateWorktree)
	mux.HandleFunc("DELETE /api/git/worktrees", gitHandler.RemoveWorktree)
	mux.HandleFunc("GET /api/git/branches", gitHandler.ListBranches)
	mux.HandleFunc("GET /api/git/status", gitHandler.Status)

	// ─── Conductor ─────────────────────────────────────────────────
	mux.HandleFunc("POST /api/conductor/start", conductorHandler.Start)
	mux.HandleFunc("POST /api/conductor/stop", conductorHandler.Stop)
	mux.HandleFunc("GET /api/conductor/status", conductorHandler.Status)
	mux.HandleFunc("GET /api/conductor/subagents", conductorHandler.GetSubagents)
	mux.HandleFunc("POST /api/conductor/subagents", conductorHandler.CreateSubagent)
	mux.HandleFunc("POST /api/conductor/subagents/{sid}", conductorHandler.SubagentAction)
	mux.HandleFunc("DELETE /api/conductor/subagents/{sid}", conductorHandler.DeleteSubagent)
	mux.HandleFunc("GET /api/conductor/chat", conductorHandler.GetChat)
	mux.HandleFunc("POST /api/conductor/chat", conductorHandler.PostChat)
	mux.HandleFunc("GET /api/conductor/ws", conductorHandler.WebSocketProxy)
	mux.HandleFunc("GET /api/conductor/reflects", conductorHandler.ListReflects)
	mux.HandleFunc("POST /api/conductor/auto-create", conductorHandler.AutoCreate)

	// ─── Configuration (mykey) ─────────────────────────────────────
	mux.HandleFunc("GET /api/config/mykey", cfgHandler.GetMasked)
	mux.HandleFunc("GET /api/config/mykey/raw", cfgHandler.GetRaw)
	mux.HandleFunc("PUT /api/config/mykey/raw", cfgHandler.SaveRaw)
	mux.HandleFunc("GET /api/config/templates", cfgHandler.GetTemplates)
	mux.HandleFunc("GET /api/config/status", cfgHandler.Status)
	mux.HandleFunc("GET /api/config/llms", cfgHandler.GetLLMs)
	mux.HandleFunc("GET /api/config/reflects", cfgHandler.ListReflects)

	// ─── Skill tree ────────────────────────────────────────────────
	mux.HandleFunc("GET /api/skilltree", skillTreeHandler.GetSkillTree)

	// ─── Vision / Screenshots ──────────────────────────────────────
	mux.HandleFunc("GET /api/instances/{id}/screenshots", visionHandler.ListScreenshots)
	mux.HandleFunc("GET /api/instances/{id}/screenshots/{filename}", visionHandler.GetScreenshot)
	mux.HandleFunc("POST /api/instances/{id}/screenshot", visionHandler.TakeScreenshot)

	// ─── ADB ───────────────────────────────────────────────────────
	mux.HandleFunc("GET /api/adb/devices", adbHandler.ListDevices)
	mux.HandleFunc("GET /api/adb/screenshot/{serial}", adbHandler.Screenshot)
	mux.HandleFunc("POST /api/adb/tap/{serial}", adbHandler.Tap)
	mux.HandleFunc("POST /api/adb/swipe/{serial}", adbHandler.Swipe)

	// ─── Task replay ───────────────────────────────────────────────
	mux.HandleFunc("GET /api/instances/{id}/replay/sessions", replayHandler.ListSessions)
	mux.HandleFunc("GET /api/instances/{id}/replay/{filename}", replayHandler.GetSession)

	// ─── Plugins ───────────────────────────────────────────────────
	mux.HandleFunc("GET /api/plugins", miscHandler.ListPlugins)

	// ─── Project (per-instance) ────────────────────────────────────
	mux.HandleFunc("GET /api/project/scan", projectHandler.Scan)
	mux.HandleFunc("POST /api/project/browse", projectHandler.Browse)

	// ─── App config ────────────────────────────────────────────────
	mux.HandleFunc("GET /api/app-config", appCfgHandler.GetAppConfig)
	mux.HandleFunc("PUT /api/app-config", appCfgHandler.SaveAppConfig)
	mux.HandleFunc("POST /api/app-config/validate", appCfgHandler.ValidateConfig)
	mux.HandleFunc("GET /api/app-config/detect-ga", appCfgHandler.DetectGA)

	// ─── SOPs ──────────────────────────────────────────────────────
	mux.HandleFunc("GET /api/sops/local", sopHandler.List)
	mux.HandleFunc("GET /api/sops/local/{name}", sopHandler.Get)
	mux.HandleFunc("PUT /api/sops/local/{name}", sopHandler.Update)
	mux.HandleFunc("POST /api/sops/local", sopHandler.Create)
	mux.HandleFunc("DELETE /api/sops/local/{name}", sopHandler.Delete)
	mux.HandleFunc("GET /api/sophub/search", sopHandler.SophubSearch)
	mux.HandleFunc("GET /api/sophub/download/{id}", sopHandler.SophubDownload)

	// ─── Todos ─────────────────────────────────────────────────────
	mux.HandleFunc("GET /api/todos", todosHandler.GetTodos)
	mux.HandleFunc("PUT /api/todos", todosHandler.SaveTodos)

	// ─── Misc ──────────────────────────────────────────────────────
	mux.HandleFunc("GET /api/health", miscHandler.Health)
	mux.HandleFunc("POST /api/shutdown", miscHandler.Shutdown)
	mux.HandleFunc("POST /api/ga-update", miscHandler.UpdateGA)
	mux.HandleFunc("GET /api/file", miscHandler.ServeFile)

	// ─── Static files (SPA) ────────────────────────────────────────
	serveStaticFiles(mux)

	// CORS + panic recovery middleware
	handler := panicRecovery(corsMiddleware(mux))

	// Graceful shutdown
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("[GA Manager] Shutting down, stopping all instances...")
		instanceMgr.StopAll()
		os.Exit(0)
	}()

	addr := fmt.Sprintf(":%d", cfg.Port)
	log.Printf("[GA Manager] Listening on http://localhost%s", addr)

	// Check if running in GUI mode (default) or headless mode (--no-gui)
	headless := false
	for _, arg := range os.Args[1:] {
		if arg == "--no-gui" || arg == "-headless" {
			headless = true
			break
		}
	}

	if headless {
		if err := http.ListenAndServe(addr, handler); err != nil {
			log.Fatalf("Server failed: %v", err)
		}
	} else {
		hideConsoleWindowIfNeeded()
		go func() {
			if err := http.ListenAndServe(addr, handler); err != nil {
				log.Fatalf("Server failed: %v", err)
			}
		}()
		runDesktop(cfg.Port)
	}
}

// ─── Config loading ────────────────────────────────────────────────────────

func loadConfig() *models.AppConfig {
	// Platform-aware default GA root: prefer bundled ga_core/ if it exists
	defaultGARoot := ""
	exeDir := handlers.GetExeDir()
	bundledGA := filepath.Join(exeDir, "ga_core")
	if _, err := os.Stat(filepath.Join(bundledGA, "agentmain.py")); err == nil {
		defaultGARoot = bundledGA
	} else {
		if cwd, err := os.Getwd(); err == nil {
			cwdGA := filepath.Join(cwd, "ga_core")
			if _, err := os.Stat(filepath.Join(cwdGA, "agentmain.py")); err == nil {
				defaultGARoot = cwdGA
			}
		}
	}
	if defaultGARoot == "" {
		if home, err := os.UserHomeDir(); err == nil {
			defaultGARoot = filepath.Join(home, "GenericAgent")
		}
	}

	defaultPython := "python"
	if filepath.Separator != '\\' {
		defaultPython = handlers.DetectPython()
	}

	cfg := &models.AppConfig{
		GARoot:       defaultGARoot,
		Port:         18600,
		MaxInstances: 10,
		PythonPath:   defaultPython,
	}

	// Try to load config from multiple locations
	configPaths := []string{
		filepath.Join(handlers.GetConfigDir(), handlers.DefaultConfigFile()),
		filepath.Join(handlers.GetExeDir(), handlers.DefaultConfigFile()),
		filepath.Join(".", handlers.DefaultConfigFile()),
	}
	for _, cp := range configPaths {
		if data, err := os.ReadFile(cp); err == nil {
			json.Unmarshal(data, cfg)
			break
		}
	}

	// Override from environment
	if v := os.Getenv("GA_ROOT"); v != "" {
		cfg.GARoot = v
	}
	if v := os.Getenv("GA_MANAGER_PORT"); v != "" {
		fmt.Sscanf(v, "%d", &cfg.Port)
	}

	return cfg
}

// ─── Static file serving ───────────────────────────────────────────────────

func serveStaticFiles(mux *http.ServeMux) {
	exeDir := handlers.GetExeDir()
	staticCandidates := []string{
		filepath.Join(exeDir, "static"),
		filepath.Join(".", "static"),
		filepath.Join(exeDir, "..", "static"),
		filepath.Join(filepath.Dir(exeDir), "frontend", "dist"),
	}
	if cwd, err := os.Getwd(); err == nil {
		staticCandidates = append(staticCandidates,
			filepath.Join(cwd, "static"),
			filepath.Join(cwd, "..", "backend", "static"),
		)
	}

	var staticDir string
	for _, candidate := range staticCandidates {
		indexPath := filepath.Join(candidate, "index.html")
		if _, err := os.Stat(indexPath); err == nil {
			staticDir = candidate
			break
		}
	}

	if staticDir != "" {
		log.Printf("[GA Manager] Serving static files from: %s", staticDir)
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			if path == "/" {
				path = "/index.html"
			}
			fullPath := filepath.Join(staticDir, filepath.Clean(path))

			if path == "/index.html" || path == "/" {
				w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
				w.Header().Set("Pragma", "no-cache")
				w.Header().Set("Expires", "0")
			}

			if _, err := os.Stat(fullPath); err == nil {
				http.ServeFile(w, r, fullPath)
				return
			}
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			http.ServeFile(w, r, filepath.Join(staticDir, "index.html"))
		})
	} else {
		log.Printf("[GA Manager] WARNING: No static directory found, frontend will not be served")
	}
}

// ─── Middleware ────────────────────────────────────────────────────────────

func panicRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				log.Printf("[PANIC] %s %s: %v", r.Method, r.URL.Path, err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, PATCH, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}
