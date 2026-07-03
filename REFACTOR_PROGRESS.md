# ga_manager Refactor Progress

Branch: refactor/cleanup

## Completed Phases

### Phase1: Cleanup (commit earlier)
- Removed pets/, ga_core/ dead code
- Cleaned unused dependencies

### Phase2A: Architecture Split
- Monolithic main.go → handlers/ + services/ + models/
- Per-instance context isolation (no more shared state leaking)
- Per-instance project folder support

### Phase2B: Cost & Performance (commit 0570141)
- Budget system (token/cost limits per instance)
- Turn tracking and optimization hooks
- 6 files, +227 lines

### Phase2C: Earlier commit (5f53c68)
- Code cleanup and handler organization

### Phase2D: Feature Toggles Complete (commit a90b5f8)
- Added team_worker/scheduler/verbose/peer_hint to:
  - managedInstance struct fields
  - UpdateFeature switch cases
  - chat.go UpdateConfig featureKeys
  - GetConfig serialization map
  - SaveConfig restore logic
  - models.Instance DTO + toDTO() mapping
- All features now properly: toggle → set_config → bridge → persist → API response
- 3 files changed, +53 lines

### Phase2E: Frontend Feature Pills (commit 9413f74)
- NavBar featurePills expanded: +team_worker, +verbose, +peer_hint (total 7 toggles)
- Full feature toggle chain verified: types → store → UI → backend
- TSC build clean

### Phase2F: Performance Optimization (commit 9069352)
- WebSocket buffer: 4KB → 16KB (better for LLM streaming)
- wsLog: conditional (WS_DEBUG=1 env), eliminates disk I/O in production
- Chat history: paginated API (offset/limit/total metadata)
  - services: GetPage() + ExportChatPage()
  - handler: ?offset=0&limit=50 (max 200)
- 3 files changed, +71 lines

## Next Steps (TODO)
- Frontend store: adapt fetchChatHistory to new paginated response format
- Team worker / hive deep integration
- BBS board visualization in UI
