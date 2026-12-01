# Run lifecycle Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make each Generation Run visible from upload through review readiness or failure, with isolated files and live progress.

**Architecture:** Keep run state in the web server's in-memory map. Register a run before background work, give each run a unique ID and directory under the server's temporary root, and update run status and latest progress under a clear synchronization boundary. Stop the pipeline after clip selection so review happens before formatting and export.

**Tech Stack:** Go `net/http`, `html/template`, existing pipeline interfaces, `os` filesystem APIs.

**Spec:** `docs/superpowers/specs/2026-12-01-run-lifecycle-design.md`

## Global Constraints

- Run states are `running`, `ready_for_review`, and `failed`.
- Run state stays in memory and is lost when the process exits.
- Run files live in per-run directories under the existing temporary work root.
- Accepted clips are reviewed before any formatting or export.
- No database, general job queue, rendering, captions, thumbnails, URL ingestion, or export cleanup in this milestone.

## Review Focus

- Concurrent uploads must receive distinct IDs and isolated directories. Verify by starting two runs and checking IDs and file roots.
- A progress refresh during processing must show the latest state. Verify by refreshing the run page mid-run.
- A pipeline error must remain visible as a failed run with its error. Verify with a failing stage.
- Process exit removes all run files through the existing temporary-root cleanup. Verify the temp root is absent after shutdown.
- Completed analysis must stop before formatting/export. Verify no formatting/export stage is invoked before review.

---

## Files and responsibilities

- `internal/pipeline/types.go`: add latest progress to `GenerationRun` if the pipeline record owns the value.
- `internal/pipeline/pipeline.go`: end analysis at review readiness and report failures with state retained.
- `internal/stages/audio_extraction.go`: write audio beside the source video so output follows the per-run directory.
- `internal/web/server.go`: hold an atomic ID source and copyable run state.
- `internal/web/handlers.go`: create/register runs, capture progress, return snapshots, and render run states.
- `internal/web/templates/layout.html` plus a focused progress partial: present running, ready, and failed states without nesting the full page during polling.
- `internal/pipeline/pipeline_test.go`, `internal/web/handlers_test.go`, and `internal/stages/audio_extraction_test.go`: add focused automated coverage if the user authorizes tests.
- `docs/adr/0002-pipeline-architecture.md`: update the pipeline sequence to place Review before Platform Formatting and Export.

### Task 1: Make the pipeline stop at review readiness

**Files:**
- Modify: `internal/pipeline/pipeline.go`
- Modify: `internal/pipeline/types.go`
- Modify: `docs/adr/0002-pipeline-architecture.md`
- Test: `internal/pipeline/pipeline_test.go` (only with user authorization to add/run tests)

**Interfaces:**
- `Runner.Run(ctx, video, progress)` continues to return `(*GenerationRun, error)`.
- Successful `Run` returns `Status == "ready_for_review"` after clip selection.
- Formatting and export are not invoked by `Run`.

- [ ] Update pipeline success state to `ready_for_review` and remove formatting/export execution from the analysis run.
- [ ] Update ADR-0002 to document analysis through clip selection, followed by user review, then formatting and export after approval.
- [ ] If tests are authorized, assert formatting/export mocks are not called and successful runs end as `ready_for_review`; retain the existing failure-stage coverage.

### Task 2: Isolate run files and allocate unique IDs

**Files:**
- Modify: `internal/web/server.go`
- Modify: `internal/web/handlers.go`
- Modify: `internal/stages/audio_extraction.go`
- Test: `internal/web/handlers_test.go`, `internal/stages/audio_extraction_test.go` (only with user authorization to add/run tests)

**Interfaces:**
- Add a private run ID allocator on `Server`, backed by `atomic.Uint64`; format IDs as `run-N`.
- Allocate `runDir := filepath.Join(s.workDir, runID)` and create it before saving the source video.
- Store the source at `filepath.Join(runDir, "source"+ext)`.
- Audio extraction writes `audio.wav` in `filepath.Dir(video.Path)`.

- [ ] Allocate an ID independently of `len(s.runs)` and create the run directory before writing the upload.
- [ ] Construct and register a `running` GenerationRun before starting the pipeline goroutine.
- [ ] Ensure audio extraction writes to the source video's run directory.
- [ ] If tests are authorized, cover distinct IDs/directories across uploads and audio output path isolation.

### Task 3: Synchronize run updates and preserve progress/failure state

**Files:**
- Modify: `internal/pipeline/types.go`
- Modify: `internal/web/handlers.go`
- Modify: `internal/web/server.go`
- Test: `internal/web/handlers_test.go` (only with user authorization to add/run tests)

**Interfaces:**
- Store the latest `pipeline.ProgressUpdate` on `GenerationRun`.
- Add a private snapshot helper that copies a run and its slices while holding `s.mu.RLock`.
- Pipeline progress events update the registered run under `s.mu`; completion copies the returned analysis fields and terminal state into that registered record.

- [ ] Update current progress as each event arrives, and retain the terminal error and state on failure.
- [ ] Render handlers from copied snapshots rather than pointers that may be mutated concurrently.
- [ ] If tests are authorized, cover refresh visibility and failed-run error visibility.

### Task 4: Show run progress and terminal state in the UI

**Files:**
- Modify: `internal/web/handlers.go`
- Modify: `internal/web/server.go`
- Modify: `internal/web/templates/layout.html`
- Create: `internal/web/templates/progress.html`
- Test: `internal/web/handlers_test.go` (only with user authorization to add/run tests)

**Interfaces:**
- Upload redirects to `/run/{id}`.
- `GET /run/{id}` renders progress while status is `running`, review when `ready_for_review`, and failure details when `failed`.
- `GET /run/{id}/progress` renders only the progress fragment for HTMX polling.

- [ ] Update page selection so the run route stays available during processing and transitions to review or failure when complete.
- [ ] Add a progress fragment that displays latest stage, percentage, message, and terminal error when present.
- [ ] Keep the polling response as a fragment rather than a complete layout document.
- [ ] If tests are authorized, verify running, ready, and failed response contents.

## Verification constraints

The project owner has not requested test execution. Before implementation, confirm whether automated tests may be added and run. Until then, use code review and non-test inspection only.

