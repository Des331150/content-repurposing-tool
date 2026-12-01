package web

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"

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

	video := pipeline.SourceVideo{
		Path:     videoPath,
		Duration: 60,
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

func (s *Server) handleViewRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	run, ok := s.runSnapshot(runID)
	if !ok {
		http.Error(w, "Run not found", http.StatusNotFound)
		return
	}

	page := "review"
	if run.Status == "running" {
		page = "progress"
	} else if run.Status == "failed" {
		page = "failed"
	}
	s.templates.ExecuteTemplate(w, "layout.html", map[string]interface{}{
		"Title": "Run " + runID,
		"Page":  page,
		"Run":   run,
		"RunID": runID,
	})
}

func (s *Server) handleAcceptClip(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	clipID := r.PathValue("clipID")

	s.mu.Lock()
	run, ok := s.runs[runID]
	if ok {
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
	if ok {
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

	startStr := r.FormValue("start")
	endStr := r.FormValue("end")

	s.mu.Lock()
	run, ok := s.runs[runID]
	if ok {
		for i := range run.ClipCandidates {
			if run.ClipCandidates[i].ID == clipID {
				if startStr != "" {
					var start float64
					fmt.Sscanf(startStr, "%f", &start)
					run.ClipCandidates[i].Start = start
				}
				if endStr != "" {
					var end float64
					fmt.Sscanf(endStr, "%f", &end)
					run.ClipCandidates[i].End = end
				}
				run.ClipCandidates[i].Duration = run.ClipCandidates[i].End - run.ClipCandidates[i].Start
				break
			}
		}
	}
	s.mu.Unlock()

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

	for _, clip := range run.ClipCandidates {
		if clip.ID == clipID {
			outputPath := filepath.Join(s.outputDir, clipID+".mp4")
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s.mp4", clipID))
			http.ServeFile(w, r, outputPath)
			return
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

	if run.Status != "running" {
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

	zipPath := filepath.Join(s.workDir, runID+".zip")
	if err := createZip(zipPath, run.ClipCandidates, s.outputDir); err != nil {
		http.Error(w, "Failed to create archive", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=clips.zip")
	http.ServeFile(w, r, zipPath)
}

func createZip(zipPath string, clips []pipeline.ClipCandidate, outputDir string) error {
	zipFile, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer zipFile.Close()

	zipWriter := zip.NewWriter(zipFile)
	defer zipWriter.Close()

	for _, clip := range clips {
		if !clip.Accepted {
			continue
		}
		clipPath := filepath.Join(outputDir, clip.ID+".mp4")
		if _, err := os.Stat(clipPath); os.IsNotExist(err) {
			continue
		}
		f, err := os.Open(clipPath)
		if err != nil {
			return err
		}

		w, err := zipWriter.Create(clip.ID + ".mp4")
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
