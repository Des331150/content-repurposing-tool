# Review editing and preview Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let users preview candidate time ranges and safely edit their boundaries using the actual source-video duration.

**Architecture:** Probe video duration at upload with `ffprobe` and keep it in `SourceVideo.Duration`. Serve the stored source file through a run-ID route, then use one HTML video player with per-candidate range controls. Validate both submitted boundaries before changing run state and render validation errors with the submitted values intact.

**Tech Stack:** Go `os/exec`, `net/http`, `html/template`, browser video element and small inline JavaScript.

**Spec:** `docs/superpowers/specs/2026-12-01-review-edit-preview-design.md`

## Global Constraints

- Require finite decimal seconds with `start >= 0`, `end > start`, `end - start <= 60`, and `end <= SourceVideo.Duration`.
- Probe source duration at upload and reject it if duration cannot be read or is not finite and positive.
- Serve source video by run ID, never by a client-supplied file path.
- Keep one video element on the review page; Preview plays from the candidate's current start and pauses at its current end.
- Keep edits and preview available only while the run is `ready_for_review`.
- Keep thumbnails, persistent runs, caption editing, and multi-platform preview out of scope.

## Review Focus

- Invalid numeric strings, NaN, or infinity must not mutate the candidate. Cover in edit-handler tests.
- Negative, inverted, over-60-second, or past-source bounds must return validation feedback and preserve submitted field values. Cover in table-driven handler tests.
- Missing `ffprobe`, malformed duration, zero duration, or infinity must fail upload clearly. Cover in duration-probe tests.
- A source request for an unknown run must return 404, and a valid request must support byte ranges. Cover in source-handler tests.
- Edits and preview requests after rendering starts must not mutate or preview the run. Cover in handler-state tests.

---

## Files and responsibilities

- `internal/web/video.go`: implement `probeVideoDuration(ctx context.Context, path string) (float64, error)` with `ffprobe`.
- `internal/web/handlers.go`: probe duration during upload, serve source files by run ID, validate edits, and render invalid-edit feedback.
- `internal/web/server.go`: register `GET /run/{id}/source`.
- `internal/web/templates/layout.html`: add the shared source player, range Preview buttons, preserved edit drafts, errors, and duration display.
- `internal/web/handlers_test.go`: test probing, source delivery, invalid and valid edits, and run-state gating.

### Task 1: Probe real duration and serve the run's source video

**Files:**
- Create: `internal/web/video.go`
- Modify: `internal/web/handlers.go`
- Modify: `internal/web/server.go`
- Test: `internal/web/handlers_test.go`

**Interfaces:**
- Add `probeVideoDuration(ctx context.Context, videoPath string) (float64, error)`.
- Use command `ffprobe -v error -show_entries format=duration -of default=noprint_wrappers=1:nokey=1 <videoPath>`.
- Register `GET /run/{id}/source` to `handleSourceVideo`.

- [x] Write duration-probe tests for a valid duration and invalid outputs using a fake `ffprobe` binary.
- [x] Run `go test ./internal/web -run TestProbeVideoDuration -count=1`; expect new tests to fail before implementation.
- [x] Implement `probeVideoDuration`, parsing one finite positive float and returning stderr/context errors clearly.
- [x] Probe the uploaded file before registering its run; set `SourceVideo.Duration` to the returned value and remove the run directory if probing fails.
- [x] Implement `handleSourceVideo` to look up the run by ID, return 404 for missing runs, and `http.ServeFile` the stored source.
- [x] Add tests for unknown runs and an HTTP Range request returning 206 with the requested bytes.
- [x] Run `go test ./internal/web -run 'Test(ProbeVideoDuration|HandleSourceVideo)' -count=1`; expect all tests to pass.

### Task 2: Validate boundary edits before mutating candidates

**Files:**
- Modify: `internal/web/handlers.go`
- Modify: `internal/web/handlers_test.go`

**Interfaces:**
- Add `parseClipBounds(startText, endText string, sourceDuration float64) (start, end float64, err error)`.
- On invalid input, render `layout.html` with `Page: "review"`, `EditError`, `EditClipID`, `DraftStart`, and `DraftEnd`.
- On success, update both bounds and `Duration` atomically under `s.mu`.

- [x] Write table-driven tests for valid edits and malformed, NaN, infinite, negative, reversed, over-60-second, and beyond-source bounds.
- [x] Run `go test ./internal/web -run TestParseClipBounds -count=1`; expect new cases to fail before implementation.
- [x] Implement parsing and range validation; never mutate the run when parsing or validation fails.
- [x] Update `handleEditClip` to return 404 for unknown runs/clips, 409 outside `ready_for_review`, and render validation feedback without losing the submitted strings.
- [x] Run `go test ./internal/web -run 'Test(ParseClipBounds|HandleEditClip)' -count=1`; expect all tests to pass.

### Task 3: Add the shared range preview and edit feedback

**Files:**
- Modify: `internal/web/templates/layout.html`
- Modify: `internal/web/handlers.go`
- Test: `internal/web/handlers_test.go`

**Interfaces:**
- Add one `<video id="source-preview">` using `/run/{id}/source`.
- Each candidate Preview button carries its current range and reads the adjacent edit inputs before playback.
- Preview begins at the selected start and pauses when playback reaches the selected end.

- [x] Add the shared player and display the source duration on the review page.
- [x] Add per-card Preview buttons and accessible JavaScript to seek, play, and pause at the selected end, including when metadata has not loaded yet.
- [x] Show a validation error on the edited card and preserve draft inputs from the handler response.
- [x] Add template tests for the source route, Preview control, displayed duration, and validation draft values.
- [x] Run `go test ./internal/web -count=1`; expect all web tests to pass.

### Task 4: Verify the review flow

**Files:**
- No additional source changes expected.

- [x] Run `go test ./...`; expect all packages to pass.
- [x] Run `go vet ./...`; expect no diagnostics.
- [x] Run `git diff --check`; expect no whitespace errors.

