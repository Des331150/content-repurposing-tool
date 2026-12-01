# Clip rendering Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let users render accepted clips after review and download vertical MP4s individually or as a ZIP.

**Architecture:** Add an explicit batch render operation to the existing pipeline runner. The formatting stage uses ffmpeg to trim and produce 9:16 clips in the run directory; the export stage verifies and returns those paths. The web handler snapshots accepted clips before starting work, marks the run as rendering, streams progress into its in-memory state, and publishes downloads only after the whole batch succeeds.

**Tech Stack:** Go `os/exec`, `net/http`, `html/template`, existing pipeline stage interfaces, ffmpeg.

**Spec:** `docs/superpowers/specs/2026-12-01-clip-rendering-design.md`

## Global Constraints

- Render only accepted clips, after the user explicitly submits the render action.
- Produce 9:16 MP4 clips no longer than 60 seconds.
- Store outputs under `<runDir>/clips/<clipID>.mp4`.
- Keep run state in memory and do not add a platform selector.
- Disable review mutations during rendering.
- On batch failure, delete outputs produced by that batch and retain the error.
- Do not add captions, thumbnails, URL ingestion, persistence, or a job service.

## Review Focus

- Empty accepted set must return a clear response and leave state `ready_for_review`. Cover in the render handler test.
- Duplicate render requests must not start concurrent renders. Cover with state transition tests.
- Edited boundaries at exactly 60 seconds must render; values over 60 seconds must be rejected or capped according to existing selection behavior. Cover in formatter tests.
- FFmpeg failure must preserve a useful error and remove partial batch outputs. Cover in stage and handler tests.
- Failed or incomplete outputs must never be served by clip or ZIP download routes. Cover in handler tests.

---

## Files and responsibilities

- `internal/stages/platform_formatting.go`: run ffmpeg for accepted candidates using source video path, clip bounds, configured platform, and run-scoped output paths.
- `internal/stages/export.go`: verify output files and return their paths for the completed run.
- `internal/pipeline/types.go`: track rendered output paths on the Generation Run.
- `internal/pipeline/pipeline.go`: add a render operation that invokes formatting and export after review.
- `cmd/crp/main.go`: pass configured default platform into the formatter.
- `internal/web/server.go`: register render route and retain render operation dependencies.
- `internal/web/handlers.go`: validate and snapshot render requests, update state/progress, and gate downloads.
- `internal/web/templates/layout.html`: add render action, disable review edits during rendering, and show download links after success.
- `internal/stages/platform_formatting_test.go`, `internal/stages/export_test.go`, `internal/web/handlers_test.go`: focused coverage for rendering, failures, and download visibility.

### Task 1: Render accepted clips with ffmpeg

**Files:**
- Modify: `internal/stages/platform_formatting.go`
- Modify: `internal/pipeline/types.go`
- Modify: `internal/pipeline/pipeline.go`
- Modify: `cmd/crp/main.go`
- Test: `internal/stages/platform_formatting_test.go`

**Interfaces:**
- Add `PlatformFormatting.Platform string`.
- Add `Runner.Render(ctx context.Context, run GenerationRun, progress chan<- ProgressUpdate) ([]FormattedClip, []string, error)`.
- `ClipCandidate.SourceVideoPath` is set from `GenerationRun.SourceVideo.Path` before review is rendered.
- Rendered output path is `filepath.Join(filepath.Dir(run.SourceVideo.Path), "clips", clip.ID+".mp4")`.

- [x] Write formatter tests for accepted-only processing, source time bounds, output location, vertical crop/scale filter, and 60-second maximum.
- [x] Run `go test ./internal/stages -run TestPlatformFormatting -count=1`; expect the formatter tests to fail before implementation.
- [x] Implement ffmpeg invocation with `exec.CommandContext`, accurate `-ss` after `-i`, clip duration via `-t`, `scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920`, `libx264`, `yuv420p`, AAC audio, and `+faststart`.
- [x] Pass `cfg.Export.DefaultPlatform` to `PlatformFormatting` from `cmd/crp/main.go`.
- [x] In analysis `Runner.Run`, copy `run.SourceVideo.Path` onto every candidate's `SourceVideoPath` before returning.
- [x] Implement `Runner.Render` to invoke formatting and export, returning all completed file paths or an error.
- [x] Run `go test ./internal/stages -run TestPlatformFormatting -count=1` and `go test ./internal/pipeline -count=1`; expect both to pass.

### Task 2: Add batch render lifecycle to the web server

**Files:**
- Modify: `internal/web/server.go`
- Modify: `internal/web/handlers.go`
- Test: `internal/web/handlers_test.go`

**Interfaces:**
- Register `POST /run/{id}/render` to `handleRenderRun`.
- Add GenerationRun fields `RenderedPaths []string` and `Progress` updates for the `rendering` state.
- Permit rendering only when status is `ready_for_review`, or `failed` with previously generated candidates, and at least one candidate is accepted.

- [x] Write handler tests for empty selection, successful render state, and duplicate requests.
- [x] Run `go test ./internal/web -run 'Test.*Render' -count=1`; expect the new handler tests to fail before implementation.
- [x] Snapshot the accepted candidates while holding the run mutex and transition the run to `rendering` before launching background work.
- [x] Pass the immutable run snapshot to `Runner.Render`, consume progress updates once, and store paths plus `complete` or `failed` under the mutex.
- [x] Allow retry from `failed` only when the run retains generated candidates; clear the old error when transitioning back to `rendering`.
- [x] On render failure, remove outputs from that batch and preserve the error; do not expose any paths.
- [x] Disable accept, reject, and edit handlers unless run status is `ready_for_review`.
- [x] Run `go test ./internal/web -run 'Test.*Render' -count=1`; expect the handler tests to pass.

### Task 3: Expose render controls and downloads at the right states

**Files:**
- Modify: `internal/web/handlers.go`
- Modify: `internal/web/templates/layout.html`
- Modify: `internal/web/templates/progress.html`
- Test: `internal/web/handlers_test.go`

**Interfaces:**
- `ready_for_review`: show the `Render accepted clips` form.
- `rendering`: show progress and no review mutations or downloads.
- `complete`: show clip downloads and `Download all accepted`.
- `failed`: show the render error and keep downloads unavailable.
- Individual and ZIP download handlers verify the run is complete and paths belong to the run's rendered path list.

- [x] Add page-state handling for `rendering`, `complete`, and render `failed`.
- [x] Add the render form and display the current progress partial while rendering.
- [x] Restore individual and ZIP download links only for completed renders.
- [x] Gate download endpoints by completed state and the recorded rendered-path list.
- [x] Write handler/template tests for state-specific controls and rejection of unrendered downloads.
- [x] Run `go test ./internal/web -count=1`; expect all web tests to pass.

### Task 4: Verify whole flow

**Files:**
- No additional source changes expected.

- [x] Run `go test ./...`; expect all packages to pass.
- [x] Run `go vet ./...`; expect no diagnostics.
- [x] Inspect `git diff` for scope drift and verify caption rendering and persistence remain deferred.

