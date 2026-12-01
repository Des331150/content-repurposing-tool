package stages

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Des331150/content-repurposing-tool/internal/pipeline"
)

type Export struct {
	OutputDir string
}

func (s *Export) Execute(ctx context.Context, clips []pipeline.FormattedClip, progress chan<- pipeline.ProgressUpdate) ([]string, error) {
	var paths []string
	for _, clip := range clips {
		outputPath := filepath.Join(s.OutputDir, clip.Clip.ID+".mp4")
		if clip.OutputPath != "" {
			outputPath = clip.OutputPath
		}
		info, err := os.Stat(outputPath)
		if err != nil {
			return nil, fmt.Errorf("rendered clip %s is unavailable: %w", clip.Clip.ID, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("rendered clip %s is not a regular file", clip.Clip.ID)
		}
		paths = append(paths, outputPath)
	}
	return paths, nil
}
