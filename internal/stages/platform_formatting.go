package stages

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"os/exec"

	"github.com/Des331150/content-repurposing-tool/internal/pipeline"
)

type PlatformFormatting struct {
	Platform   string
	FFmpegPath string
}

func (s *PlatformFormatting) Execute(ctx context.Context, clips []pipeline.ClipCandidate, progress chan<- pipeline.ProgressUpdate) ([]pipeline.FormattedClip, error) {
	ffmpegPath := s.FFmpegPath
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	type renderItem struct {
		clip       pipeline.ClipCandidate
		outputPath string
		duration   float64
	}
	items := make([]renderItem, 0, len(clips))
	for _, clip := range clips {
		if !clip.Accepted {
			continue
		}
		duration := clip.End - clip.Start
		if clip.ID == "" || filepath.Base(clip.ID) != clip.ID {
			return nil, fmt.Errorf("invalid clip ID %q", clip.ID)
		}
		if clip.SourceVideoPath == "" {
			return nil, fmt.Errorf("clip %s has no source video path", clip.ID)
		}
		if math.IsNaN(clip.Start) || math.IsInf(clip.Start, 0) || clip.Start < 0 || math.IsNaN(clip.End) || math.IsInf(clip.End, 0) || duration <= 0 || duration > 60 {
			return nil, fmt.Errorf("clip %s has invalid duration %.3f seconds", clip.ID, duration)
		}
		outputDir := filepath.Join(filepath.Dir(clip.SourceVideoPath), "clips")
		items = append(items, renderItem{
			clip:       clip,
			outputPath: filepath.Join(outputDir, clip.ID+".mp4"),
			duration:   duration,
		})
	}

	var formatted []pipeline.FormattedClip
	for i, item := range items {
		if err := os.MkdirAll(filepath.Dir(item.outputPath), 0755); err != nil {
			return nil, fmt.Errorf("create output directory for clip %s: %w", item.clip.ID, err)
		}
		if progress != nil {
			progress <- pipeline.ProgressUpdate{Stage: "platform_formatting", Percent: i * 100 / len(items), Message: fmt.Sprintf("Rendering clip %s...", item.clip.ID)}
		}
		args := []string{
			"-i", item.clip.SourceVideoPath,
			"-ss", fmt.Sprintf("%.6f", item.clip.Start),
			"-t", fmt.Sprintf("%.6f", item.duration),
			"-vf", "scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920",
			"-c:v", "libx264",
			"-pix_fmt", "yuv420p",
			"-c:a", "aac",
			"-movflags", "+faststart",
			"-y", item.outputPath,
		}
		cmd := exec.CommandContext(ctx, ffmpegPath, args...)
		if output, err := cmd.CombinedOutput(); err != nil {
			os.Remove(item.outputPath)
			return nil, fmt.Errorf("ffmpeg failed for clip %s: %w: %s", item.clip.ID, err, string(output))
		}
		formatted = append(formatted, pipeline.FormattedClip{
			Clip:       item.clip,
			OutputPath: item.outputPath,
			Platform:   s.Platform,
		})
	}

	return formatted, nil
}
