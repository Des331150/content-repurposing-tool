package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Des331150/content-repurposing-tool/internal/pipeline"
)

type renderFormatter struct {
	started chan struct{}
	release chan struct{}
	clips   []pipeline.ClipCandidate
	err     error
}

func TestProbeVideoDurationParsesPositiveFiniteDuration(t *testing.T) {
	binDir := t.TempDir()
	writeFakeFFprobe(t, binDir, "1.25", 0)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	duration, err := probeVideoDuration(context.Background(), "source.mp4")
	if err != nil {
		t.Fatalf("probeVideoDuration() error = %v", err)
	}
	if duration != 1.25 {
		t.Fatalf("duration = %v, want 1.25", duration)
	}
}

func TestProbeVideoDurationRejectsInvalidOutput(t *testing.T) {
	for _, output := range []string{"not-a-number", "0", "NaN", "Inf", "-2"} {
		t.Run(output, func(t *testing.T) {
			binDir := t.TempDir()
			writeFakeFFprobe(t, binDir, output, 0)
			t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
			if _, err := probeVideoDuration(context.Background(), "source.mp4"); err == nil {
				t.Fatal("probeVideoDuration() error = nil, want invalid duration error")
			}
		})
	}
}

func TestHandleSourceVideoSupportsRangesAndRejectsUnknownRuns(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source.mp4")
	if err := os.WriteFile(sourcePath, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	server := NewServer(0, t.TempDir(), t.TempDir(), pipeline.NewRunner(pipeline.PipelineStages{}))
	server.runs["run-1"] = &pipeline.GenerationRun{ID: "run-1", SourceVideo: pipeline.SourceVideo{Path: sourcePath}}

	rangeRequest := httptest.NewRequest(http.MethodGet, "/run/run-1/source", nil)
	rangeRequest.Header.Set("Range", "bytes=2-5")
	rangeRequest.SetPathValue("id", "run-1")
	rangeResponse := httptest.NewRecorder()
	server.handleSourceVideo(rangeResponse, rangeRequest)
	if rangeResponse.Code != http.StatusPartialContent || rangeResponse.Body.String() != "2345" {
		t.Fatalf("range response = %d %q, want 206 %q", rangeResponse.Code, rangeResponse.Body.String(), "2345")
	}

	missingRequest := httptest.NewRequest(http.MethodGet, "/run/missing/source", nil)
	missingRequest.SetPathValue("id", "missing")
	missingResponse := httptest.NewRecorder()
	server.handleSourceVideo(missingResponse, missingRequest)
	if missingResponse.Code != http.StatusNotFound {
		t.Fatalf("missing response = %d, want 404", missingResponse.Code)
	}
}

func TestParseClipBounds(t *testing.T) {
	tests := []struct {
		name      string
		start     string
		end       string
		duration  float64
		wantStart float64
		wantEnd   float64
		wantError bool
	}{
		{name: "valid bounds", start: "4.5", end: "10", duration: 60, wantStart: 4.5, wantEnd: 10},
		{name: "malformed start", start: "x", end: "10", duration: 60, wantError: true},
		{name: "nan", start: "NaN", end: "10", duration: 60, wantError: true},
		{name: "infinite", start: "0", end: "Inf", duration: 60, wantError: true},
		{name: "negative start", start: "-1", end: "10", duration: 60, wantError: true},
		{name: "reversed", start: "10", end: "9", duration: 60, wantError: true},
		{name: "over 60 seconds", start: "0", end: "60.1", duration: 120, wantError: true},
		{name: "beyond source", start: "59", end: "61", duration: 60, wantError: true},
		{name: "source duration invalid", start: "0", end: "1", duration: 0, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end, err := parseClipBounds(tt.start, tt.end, tt.duration)
			if (err != nil) != tt.wantError {
				t.Fatalf("parseClipBounds() error = %v, wantError %v", err, tt.wantError)
			}
			if err == nil && (start != tt.wantStart || end != tt.wantEnd) {
				t.Fatalf("parseClipBounds() = (%v, %v), want (%v, %v)", start, end, tt.wantStart, tt.wantEnd)
			}
		})
	}
}

func TestHandleEditClipKeepsStoredBoundsOnInvalidInput(t *testing.T) {
	runner := pipeline.NewRunner(pipeline.PipelineStages{})
	server := NewServer(0, t.TempDir(), t.TempDir(), runner)
	server.runs["run-1"] = &pipeline.GenerationRun{
		ID: "run-1", Status: "ready_for_review", SourceVideo: pipeline.SourceVideo{Duration: 30},
		ClipCandidates: []pipeline.ClipCandidate{{ID: "clip-1", Start: 2, End: 6, Duration: 4}},
	}
	request := httptest.NewRequest(http.MethodPost, "/run/run-1/clip/clip-1/edit", strings.NewReader("start=-1&end=6"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.SetPathValue("id", "run-1")
	request.SetPathValue("clipID", "clip-1")
	recorder := httptest.NewRecorder()
	server.handleEditClip(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("response = %d, want 200 so HTMX swaps validation feedback", recorder.Code)
	}
	clip := server.runs["run-1"].ClipCandidates[0]
	if clip.Start != 2 || clip.End != 6 || clip.Duration != 4 {
		t.Fatalf("invalid edit mutated candidate: %+v", clip)
	}
	if !strings.Contains(recorder.Body.String(), "Start time cannot be negative") || !strings.Contains(recorder.Body.String(), `value="-1"`) {
		t.Fatalf("invalid edit response should show an error and preserve the draft: %s", recorder.Body.String())
	}
}

func TestHandleEditClipRejectsMutationAfterReview(t *testing.T) {
	server := NewServer(0, t.TempDir(), t.TempDir(), pipeline.NewRunner(pipeline.PipelineStages{}))
	server.runs["run-1"] = &pipeline.GenerationRun{
		ID: "run-1", Status: "rendering", SourceVideo: pipeline.SourceVideo{Duration: 30},
		ClipCandidates: []pipeline.ClipCandidate{{ID: "clip-1", Start: 2, End: 6, Duration: 4}},
	}
	request := httptest.NewRequest(http.MethodPost, "/run/run-1/clip/clip-1/edit", strings.NewReader("start=3&end=7"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.SetPathValue("id", "run-1")
	request.SetPathValue("clipID", "clip-1")
	recorder := httptest.NewRecorder()
	server.handleEditClip(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("response = %d, want 409", recorder.Code)
	}
	if clip := server.runs["run-1"].ClipCandidates[0]; clip.Start != 2 || clip.End != 6 {
		t.Fatalf("edit after review changed candidate: %+v", clip)
	}
}

func writeFakeFFprobe(t *testing.T, dir, output string, exitCode int) {
	t.Helper()
	script := "#!/bin/sh\nprintf '%s\\n' '" + output + "'\nexit " + strconv.Itoa(exitCode) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "ffprobe"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
}

func (f *renderFormatter) Execute(ctx context.Context, clips []pipeline.ClipCandidate, progress chan<- pipeline.ProgressUpdate) ([]pipeline.FormattedClip, error) {
	f.clips = append([]pipeline.ClipCandidate(nil), clips...)
	if f.started != nil {
		close(f.started)
	}
	if f.release != nil {
		<-f.release
	}
	if f.err != nil {
		return nil, f.err
	}
	var out []pipeline.FormattedClip
	for _, clip := range clips {
		out = append(out, pipeline.FormattedClip{Clip: clip, OutputPath: filepath.Join("run", "clips", clip.ID+".mp4")})
	}
	return out, nil
}

type renderExporter struct{}

func (renderExporter) Execute(ctx context.Context, clips []pipeline.FormattedClip, progress chan<- pipeline.ProgressUpdate) ([]string, error) {
	var paths []string
	for _, clip := range clips {
		paths = append(paths, clip.OutputPath)
	}
	return paths, nil
}

func TestHandleRenderRunRejectsEmptySelection(t *testing.T) {
	runner := pipeline.NewRunner(pipeline.PipelineStages{PlatformFormatting: &renderFormatter{}, Export: renderExporter{}})
	server := NewServer(0, t.TempDir(), t.TempDir(), runner)
	server.runs["run-1"] = &pipeline.GenerationRun{ID: "run-1", Status: "ready_for_review", ClipCandidates: []pipeline.ClipCandidate{{ID: "clip-1"}}}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/run/run-1/render", nil)
	request.SetPathValue("id", "run-1")
	server.handleRenderRun(recorder, request)

	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "accept at least one clip") {
		t.Fatalf("response = %d %q, want 400 with selection guidance", recorder.Code, recorder.Body.String())
	}
	if server.runs["run-1"].Status != "ready_for_review" {
		t.Fatalf("run status = %q, want ready_for_review", server.runs["run-1"].Status)
	}
}

func TestHandleRenderRunRendersAcceptedSnapshotOnlyAndRejectsDuplicate(t *testing.T) {
	formatter := &renderFormatter{started: make(chan struct{}), release: make(chan struct{})}
	runner := pipeline.NewRunner(pipeline.PipelineStages{PlatformFormatting: formatter, Export: renderExporter{}})
	server := NewServer(0, t.TempDir(), t.TempDir(), runner)
	server.runs["run-1"] = &pipeline.GenerationRun{
		ID: "run-1", Status: "ready_for_review", SourceVideo: pipeline.SourceVideo{Path: filepath.Join(t.TempDir(), "source.mp4")},
		ClipCandidates: []pipeline.ClipCandidate{{ID: "clip-1", Accepted: true}, {ID: "clip-2", Accepted: false}},
	}

	first := httptest.NewRecorder()
	firstRequest := httptest.NewRequest(http.MethodPost, "/run/run-1/render", nil)
	firstRequest.SetPathValue("id", "run-1")
	server.handleRenderRun(first, firstRequest)
	if first.Code != http.StatusSeeOther {
		t.Fatalf("first response = %d, want 303", first.Code)
	}
	select {
	case <-formatter.started:
	case <-time.After(time.Second):
		t.Fatal("render formatter did not start")
	}

	second := httptest.NewRecorder()
	secondRequest := httptest.NewRequest(http.MethodPost, "/run/run-1/render", nil)
	secondRequest.SetPathValue("id", "run-1")
	server.handleRenderRun(second, secondRequest)
	if second.Code != http.StatusConflict {
		t.Fatalf("duplicate response = %d, want 409", second.Code)
	}
	close(formatter.release)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		server.mu.RLock()
		status := server.runs["run-1"].Status
		server.mu.RUnlock()
		if status == "complete" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	server.mu.RLock()
	run := server.runs["run-1"]
	defer server.mu.RUnlock()
	if run.Status != "complete" || len(run.RenderedPaths) != 1 {
		t.Fatalf("run = status %q, paths %v; want complete with one rendered path", run.Status, run.RenderedPaths)
	}
	if len(formatter.clips) != 1 || formatter.clips[0].ID != "clip-1" {
		t.Fatalf("formatter received clips %v, want only accepted clip-1", formatter.clips)
	}
}

func TestHandleDownloadClipRequiresCompletedRender(t *testing.T) {
	server := NewServer(0, t.TempDir(), t.TempDir(), pipeline.NewRunner(pipeline.PipelineStages{}))
	server.runs["run-1"] = &pipeline.GenerationRun{
		ID: "run-1", Status: "rendering", ClipCandidates: []pipeline.ClipCandidate{{ID: "clip-1", Accepted: true}},
		RenderedPaths: []string{filepath.Join(t.TempDir(), "clip-1.mp4")},
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/run/run-1/clip/clip-1/download", nil)
	request.SetPathValue("id", "run-1")
	request.SetPathValue("clipID", "clip-1")
	server.handleDownloadClip(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("response = %d, want 409 before render completion", recorder.Code)
	}
}

func TestHandleRenderRunCleansPartialFilesOnFailure(t *testing.T) {
	runDir := t.TempDir()
	videoPath := filepath.Join(runDir, "source.mp4")
	clipPath := filepath.Join(runDir, "clips", "clip-1.mp4")
	if err := os.MkdirAll(filepath.Dir(clipPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(clipPath, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	formatter := &renderFormatter{err: errors.New("ffmpeg failed")}
	runner := pipeline.NewRunner(pipeline.PipelineStages{PlatformFormatting: formatter, Export: renderExporter{}})
	server := NewServer(0, t.TempDir(), t.TempDir(), runner)
	server.runs["run-1"] = &pipeline.GenerationRun{
		ID: "run-1", Status: "ready_for_review", SourceVideo: pipeline.SourceVideo{Path: videoPath},
		ClipCandidates: []pipeline.ClipCandidate{{ID: "clip-1", Accepted: true}},
	}
	request := httptest.NewRequest(http.MethodPost, "/run/run-1/render", nil)
	request.SetPathValue("id", "run-1")
	recorder := httptest.NewRecorder()
	server.handleRenderRun(recorder, request)
	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("response = %d, want 303", recorder.Code)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		server.mu.RLock()
		status := server.runs["run-1"].Status
		server.mu.RUnlock()
		if status == "failed" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := os.Stat(clipPath); !os.IsNotExist(err) {
		t.Fatalf("partial render still exists or stat failed unexpectedly: %v", err)
	}
	server.mu.RLock()
	defer server.mu.RUnlock()
	if run := server.runs["run-1"]; run.Status != "failed" || run.Error == "" || len(run.RenderedPaths) != 0 {
		t.Fatalf("failed run state = status %q, error %q, paths %v", run.Status, run.Error, run.RenderedPaths)
	}
}

func TestHandleViewRunShowsRenderActionsByState(t *testing.T) {
	server := NewServer(0, t.TempDir(), t.TempDir(), pipeline.NewRunner(pipeline.PipelineStages{}))
	run := &pipeline.GenerationRun{ID: "run-1", Status: "ready_for_review", SourceVideo: pipeline.SourceVideo{Duration: 30}, ClipCandidates: []pipeline.ClipCandidate{{ID: "clip-1", Accepted: true, Start: 1, End: 5, Duration: 4}}}
	server.runs["run-1"] = run
	request := httptest.NewRequest(http.MethodGet, "/run/run-1", nil)
	request.SetPathValue("id", "run-1")
	recorder := httptest.NewRecorder()
	server.handleViewRun(recorder, request)
	if !strings.Contains(recorder.Body.String(), "Render accepted clips") || strings.Contains(recorder.Body.String(), "Download clip-1") {
		t.Fatalf("review page missing render action or exposes premature download: %s", recorder.Body.String())
	}
	for _, want := range []string{`id="source-preview"`, `data-preview-clip="clip-1"`, "Source duration: 30.0 seconds"} {
		if !strings.Contains(recorder.Body.String(), want) {
			t.Errorf("review page missing %q", want)
		}
	}

	server.mu.Lock()
	run.Status = "complete"
	run.RenderedPaths = []string{filepath.Join(t.TempDir(), "clip-1.mp4")}
	server.mu.Unlock()
	recorder = httptest.NewRecorder()
	server.handleViewRun(recorder, request)
	if !strings.Contains(recorder.Body.String(), "Download clip-1") || !strings.Contains(recorder.Body.String(), "Download all accepted") {
		t.Fatalf("completed page missing download actions: %s", recorder.Body.String())
	}
}
