package stages

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Des331150/content-repurposing-tool/internal/pipeline"
)

func TestExportReturnsOnlyExistingRenderedFiles(t *testing.T) {
	outputDir := t.TempDir()
	existing := filepath.Join(outputDir, "clip-1.mp4")
	if err := os.WriteFile(existing, []byte("rendered"), 0600); err != nil {
		t.Fatal(err)
	}
	stage := &Export{OutputDir: outputDir}
	clips := []pipeline.FormattedClip{
		{Clip: pipeline.ClipCandidate{ID: "clip-1"}, OutputPath: existing},
		{Clip: pipeline.ClipCandidate{ID: "clip-2"}, OutputPath: filepath.Join(outputDir, "clip-2.mp4")},
	}
	paths, err := stage.Execute(context.Background(), clips, nil)
	if err == nil {
		t.Fatal("Execute() error = nil, want missing-file error")
	}
	if len(paths) != 0 {
		t.Fatalf("paths = %v, want no published paths on failure", paths)
	}
}

func TestExportReturnsRenderedPaths(t *testing.T) {
	outputDir := t.TempDir()
	path := filepath.Join(outputDir, "clip-1.mp4")
	if err := os.WriteFile(path, []byte("rendered"), 0600); err != nil {
		t.Fatal(err)
	}
	paths, err := (&Export{OutputDir: outputDir}).Execute(context.Background(), []pipeline.FormattedClip{{Clip: pipeline.ClipCandidate{ID: "clip-1"}, OutputPath: path}}, nil)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !reflect.DeepEqual(paths, []string{path}) {
		t.Fatalf("paths = %v, want [%s]", paths, path)
	}
}
