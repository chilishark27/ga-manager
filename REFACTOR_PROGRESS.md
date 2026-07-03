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

## Next Steps (TODO)
- Phase2E: Frontend UI polish
  - Feature toggles UI connected to new backend fields
  - Per-instance project folder picker in UI
  - Cost/budget display per instance
- Phase2F: Team worker / hive integration
  - team_worker toggle ON → trigger hive coordination
  - BBS board visualization in UI
- Phase2G: Performance
  - WebSocket efficiency
  - Lazy loading for logs/history
