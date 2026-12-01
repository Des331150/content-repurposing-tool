package web

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Des331150/content-repurposing-tool/internal/pipeline"
)

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	s.templates.ExecuteTemplate(w, "layout.html", map[string]interface{}{
		"Title": "Content Repurposing Tool",
		"Page":  "upload",
	})
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(500 << 20); err != nil {
		http.Error(w, "Failed to parse form", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("video")
	if err != nil {
		http.Error(w, "Failed to read uploaded file", http.StatusBadRequest)
		return
	}
	defer file.Close()

	ext := filepath.Ext(header.Filename)
	if ext == "" {
		ext = ".mp4"
	}
	runID := fmt.Sprintf("run-%d", s.nextRunID.Add(1))
	runDir := filepath.Join(s.workDir, runID)
	if err := os.MkdirAll(runDir, 0755); err != nil {
		http.Error(w, "Failed to prepare run", http.StatusInternalServerError)
		return
	}
	videoPath := filepath.Join(runDir, "source"+ext)
	dst, err := os.Create(videoPath)
	if err != nil {
		os.RemoveAll(runDir)
		http.Error(w, "Failed to save file", http.StatusInternalServerError)
		return
	}
	if _, err := io.Copy(dst, file); err != nil {
		dst.Close()
		os.RemoveAll(runDir)
		http.Error(w, "Failed to save file", http.StatusInternalServerError)
		return
	}
	if err := dst.Close(); err != nil {
		os.RemoveAll(runDir)
		http.Error(w, "Failed to save file", http.StatusInternalServerError)
		return
	}
	duration, err := probeVideoDuration(r.Context(), videoPath)
	if err != nil {
		os.RemoveAll(runDir)
		http.Error(w, fmt.Sprintf("Could not read video duration: %v", err), http.StatusUnprocessableEntity)
		return
	}

	video := pipeline.SourceVideo{
		Path:     videoPath,
		Duration: duration,
	}

	run := &pipeline.GenerationRun{ID: runID, SourceVideo: video, Status: "running"}
	s.mu.Lock()
	s.runs[runID] = run
	s.mu.Unlock()

	progress := make(chan pipeline.ProgressUpdate, 100)
	progressDone := make(chan struct{})
	go func() {
		defer close(progressDone)
		for update := range progress {
			s.mu.Lock()
			if current, ok := s.runs[runID]; ok {
				current.Progress = update
			}
			s.mu.Unlock()
			log.Printf("[%s] %s: %d%% - %s", runID, update.Stage, update.Percent, update.Message)
		}
	}()

	go func() {
		result, err := s.pipeline.Run(context.Background(), video, progress)
		<-progressDone
		s.mu.Lock()
		if current, ok := s.runs[runID]; ok {
			if result != nil {
				current.AudioTrack = result.AudioTrack
				current.Transcript = result.Transcript
				current.NarrativeMoments = result.NarrativeMoments
				current.SceneBoundaries = result.SceneBoundaries
				current.ClipCandidates = result.ClipCandidates
				current.Status = result.Status
				current.Error = result.Error
			}
			if err != nil {
				current.Status = "failed"
				if current.Error == "" {
					current.Error = err.Error()
				}
			}
		}
		s.mu.Unlock()
		if err != nil {
			log.Printf("Pipeline run %s failed: %v", runID, err)
		}
	}()

	http.Redirect(w, r, fmt.Sprintf("/run/%s", runID), http.StatusSeeOther)
}

func (s *Server) handleSourceVideo(w http.ResponseWriter, r *http.Request) {
	run, ok := s.runSnapshot(r.PathValue("id"))
	if !ok || run.SourceVideo.Path == "" {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, run.SourceVideo.Path)
}

func (s *Server) handleViewRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	run, ok := s.runSnapshot(runID)
	if !ok {
		http.Error(w, "Run not found", http.StatusNotFound)
		return
	}

	page := "review"
	if run.Status == "running" || run.Status == "rendering" {
		page = "progress"
	} else if run.Status == "failed" {
		page = "failed"
	} else if run.Status == "complete" {
		page = "complete"
	}
	s.templates.ExecuteTemplate(w, "layout.html", map[string]interface{}{
		"Title":      "Run " + runID,
		"Page":       page,
		"Run":        run,
		"RunID":      runID,
		"EditClipID": "",
		"DraftStart": "",
		"DraftEnd":   "",
	})
}

func (s *Server) handleAcceptClip(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	clipID := r.PathValue("clipID")

	s.mu.Lock()
	run, ok := s.runs[runID]
	if ok && run.Status == "ready_for_review" {
		for i := range run.ClipCandidates {
			if run.ClipCandidates[i].ID == clipID {
				run.ClipCandidates[i].Accepted = true
				break
			}
		}
	}
	s.mu.Unlock()

	http.Redirect(w, r, fmt.Sprintf("/run/%s", runID), http.StatusSeeOther)
}

func (s *Server) handleRejectClip(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	clipID := r.PathValue("clipID")

	s.mu.Lock()
	run, ok := s.runs[runID]
	if ok && run.Status == "ready_for_review" {
		for i := range run.ClipCandidates {
			if run.ClipCandidates[i].ID == clipID {
				run.ClipCandidates[i].Accepted = false
				break
			}
		}
	}
	s.mu.Unlock()

	http.Redirect(w, r, fmt.Sprintf("/run/%s", runID), http.StatusSeeOther)
}

func (s *Server) handleEditClip(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	clipID := r.PathValue("clipID")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid edit form", http.StatusBadRequest)
		return
	}
	startText, endText := r.FormValue("start"), r.FormValue("end")
	run, ok := s.runSnapshot(runID)
	if !ok {
		http.Error(w, "Run not found", http.StatusNotFound)
		return
	}
	if run.Status != "ready_for_review" {
		http.Error(w, "Run is not open for edits", http.StatusConflict)
		return
	}
	found := false
	for _, clip := range run.ClipCandidates {
		if clip.ID == clipID {
			found = true
			break
		}
	}
	if !found {
		http.Error(w, "Clip not found", http.StatusNotFound)
		return
	}
	start, end, err := parseClipBounds(startText, endText, run.SourceVideo.Duration)
	if err != nil {
		s.templates.ExecuteTemplate(w, "layout.html", map[string]interface{}{
			"Title":      "Run " + runID,
			"Page":       "review",
			"Run":        run,
			"RunID":      runID,
			"EditError":  err.Error(),
			"EditClipID": clipID,
			"DraftStart": startText,
			"DraftEnd":   endText,
		})
		return
	}

	s.mu.Lock()
	run, ok = s.runs[runID]
	if !ok || run.Status != "ready_for_review" {
		s.mu.Unlock()
		http.Error(w, "Run is not open for edits", http.StatusConflict)
		return
	}
	for i := range run.ClipCandidates {
		if run.ClipCandidates[i].ID == clipID {
			run.ClipCandidates[i].Start = start
			run.ClipCandidates[i].End = end
			run.ClipCandidates[i].Duration = end - start
			break
		}
	}
	s.mu.Unlock()

	http.Redirect(w, r, fmt.Sprintf("/run/%s", runID), http.StatusSeeOther)
}

func parseClipBounds(startText, endText string, sourceDuration float64) (float64, float64, error) {
	start, err := strconv.ParseFloat(startText, 64)
	if err != nil || math.IsNaN(start) || math.IsInf(start, 0) {
		return 0, 0, fmt.Errorf("Start time must be a finite number.")
	}
	end, err := strconv.ParseFloat(endText, 64)
	if err != nil || math.IsNaN(end) || math.IsInf(end, 0) {
		return 0, 0, fmt.Errorf("End time must be a finite number.")
	}
	if math.IsNaN(sourceDuration) || math.IsInf(sourceDuration, 0) || sourceDuration <= 0 {
		return 0, 0, fmt.Errorf("Source video duration is unavailable.")
	}
	if start < 0 {
		return 0, 0, fmt.Errorf("Start time cannot be negative.")
	}
	if end <= start {
		return 0, 0, fmt.Errorf("End time must be after start time.")
	}
	if end-start > 60 {
		return 0, 0, fmt.Errorf("Clip duration cannot exceed 60 seconds.")
	}
	if end > sourceDuration {
		return 0, 0, fmt.Errorf("End time exceeds the source video duration of %.1f seconds.", sourceDuration)
	}
	return start, end, nil
}

func (s *Server) handleRenderRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	s.mu.Lock()
	run, ok := s.runs[runID]
	if !ok {
		s.mu.Unlock()
		http.Error(w, "Run not found", http.StatusNotFound)
		return
	}
	if run.Status != "ready_for_review" && !(run.Status == "failed" && len(run.ClipCandidates) > 0) {
		s.mu.Unlock()
		http.Error(w, "Run is not ready to render", http.StatusConflict)
		return
	}
	var accepted []pipeline.ClipCandidate
	for _, clip := range run.ClipCandidates {
		if clip.Accepted {
			accepted = append(accepted, clip)
		}
	}
	if len(accepted) == 0 {
		s.mu.Unlock()
		http.Error(w, "Please accept at least one clip before rendering", http.StatusBadRequest)
		return
	}
	snapshot := *run
	snapshot.ClipCandidates = accepted
	run.Status = "rendering"
	run.Error = ""
	run.RenderedPaths = nil
	run.Progress = pipeline.ProgressUpdate{Stage: "platform_formatting", Message: "Starting clip rendering..."}
	s.mu.Unlock()

	progress := make(chan pipeline.ProgressUpdate, 100)
	progressDone := make(chan struct{})
	go func() {
		defer close(progressDone)
		for update := range progress {
			s.mu.Lock()
			if current, ok := s.runs[runID]; ok {
				current.Progress = update
			}
			s.mu.Unlock()
			log.Printf("[%s] %s: %d%% - %s", runID, update.Stage, update.Percent, update.Message)
		}
	}()

	go func() {
		formatted, paths, err := s.pipeline.Render(context.Background(), snapshot, progress)
		<-progressDone
		if err != nil {
			for _, clip := range accepted {
				os.Remove(filepath.Join(filepath.Dir(snapshot.SourceVideo.Path), "clips", clip.ID+".mp4"))
			}
		}
		s.mu.Lock()
		if current, ok := s.runs[runID]; ok {
			if err != nil {
				current.Status = "failed"
				current.Error = err.Error()
				current.RenderedPaths = nil
			} else {
				current.FormattedClips = formatted
				current.RenderedPaths = paths
				current.Status = "complete"
			}
		}
		s.mu.Unlock()
		if err != nil {
			log.Printf("Render for run %s failed: %v", runID, err)
		}
	}()

	http.Redirect(w, r, fmt.Sprintf("/run/%s", runID), http.StatusSeeOther)
}

func (s *Server) handleDownloadClip(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	clipID := r.PathValue("clipID")

	run, ok := s.runSnapshot(runID)

	if !ok {
		http.Error(w, "Run not found", http.StatusNotFound)
		return
	}
	if run.Status != "complete" {
		http.Error(w, "Run has no completed renders", http.StatusConflict)
		return
	}

	for _, clip := range run.ClipCandidates {
		if clip.ID == clipID && clip.Accepted {
			for _, outputPath := range run.RenderedPaths {
				if filepath.Base(outputPath) != clipID+".mp4" {
					continue
				}
				w.Header().Set("Content-Type", "video/mp4")
				w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s.mp4", clipID))
				http.ServeFile(w, r, outputPath)
				return
			}
		}
	}
	http.Error(w, "Clip not found", http.StatusNotFound)
}

func (s *Server) handleProgress(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	run, ok := s.runSnapshot(runID)
	if !ok {
		http.Error(w, "Run not found", http.StatusNotFound)
		return
	}

	if run.Status != "running" && run.Status != "rendering" {
		w.Header().Set("HX-Redirect", fmt.Sprintf("/run/%s", runID))
		return
	}
	if err := s.templates.ExecuteTemplate(w, "progress", map[string]interface{}{"Run": run, "RunID": runID}); err != nil {
		http.Error(w, "Failed to render progress", http.StatusInternalServerError)
	}
}

func (s *Server) runSnapshot(runID string) (*pipeline.GenerationRun, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	run, ok := s.runs[runID]
	if !ok {
		return nil, false
	}
	copy := *run
	copy.NarrativeMoments = append([]pipeline.NarrativeMoment(nil), run.NarrativeMoments...)
	copy.SceneBoundaries = append([]pipeline.SceneBoundary(nil), run.SceneBoundaries...)
	copy.ClipCandidates = append([]pipeline.ClipCandidate(nil), run.ClipCandidates...)
	copy.FormattedClips = append([]pipeline.FormattedClip(nil), run.FormattedClips...)
	if run.AudioTrack != nil {
		audio := *run.AudioTrack
		copy.AudioTrack = &audio
	}
	if run.Transcript != nil {
		transcript := *run.Transcript
		transcript.Segments = append([]pipeline.TranscriptSegment(nil), run.Transcript.Segments...)
		copy.Transcript = &transcript
	}
	return &copy, true
}

func (s *Server) handleDownloadAll(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	run, ok := s.runSnapshot(runID)

	if !ok {
		http.Error(w, "Run not found", http.StatusNotFound)
		return
	}
	if run.Status != "complete" {
		http.Error(w, "Run has no completed renders", http.StatusConflict)
		return
	}

	zipPath := filepath.Join(s.workDir, runID, "clips.zip")
	if err := createZip(zipPath, run.RenderedPaths); err != nil {
		http.Error(w, "Failed to create archive", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=clips.zip")
	http.ServeFile(w, r, zipPath)
}

func createZip(zipPath string, renderedPaths []string) error {
	zipFile, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer zipFile.Close()

	zipWriter := zip.NewWriter(zipFile)
	defer zipWriter.Close()

	for _, clipPath := range renderedPaths {
		f, err := os.Open(clipPath)
		if err != nil {
			return err
		}

		w, err := zipWriter.Create(filepath.Base(clipPath))
		if err != nil {
			f.Close()
			return err
		}
		if _, err := io.Copy(w, f); err != nil {
			f.Close()
			return err
		}
		f.Close()
	}

	return nil
}
