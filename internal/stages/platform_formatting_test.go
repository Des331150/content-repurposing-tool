package stages

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Des331150/content-repurposing-tool/internal/pipeline"
)

func TestPlatformFormattingRendersAcceptedClips(t *testing.T) {
	root := t.TempDir()
	videoPath := filepath.Join(root, "source.mp4")
	if err := os.WriteFile(videoPath, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	argsPath := filepath.Join(root, "ffmpeg-args.txt")
	ffmpegPath := filepath.Join(root, "ffmpeg")
	writeFakeFFmpeg(t, ffmpegPath)
	t.Setenv("CRP_FFMPEG_ARGS", argsPath)

	stage := &PlatformFormatting{FFmpegPath: ffmpegPath, Platform: "tiktok"}
	clips := []pipeline.ClipCandidate{
		{ID: "clip-1", Start: 1.5, End: 61.5, Accepted: true, SourceVideoPath: videoPath},
		{ID: "clip-2", Start: 2, End: 8, Accepted: false, SourceVideoPath: videoPath},
	}

	formatted, err := stage.Execute(context.Background(), clips, nil)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(formatted) != 1 {
		t.Fatalf("got %d formatted clips, want 1", len(formatted))
	}
	wantOutput := filepath.Join(root, "clips", "clip-1.mp4")
	if formatted[0].OutputPath != wantOutput {
		t.Fatalf("output path = %q, want %q", formatted[0].OutputPath, wantOutput)
	}
	if formatted[0].Platform != "tiktok" {
		t.Fatalf("platform = %q, want tiktok", formatted[0].Platform)
	}
	if _, err := os.Stat(wantOutput); err != nil {
		t.Fatalf("rendered output missing: %v", err)
	}

	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	argText := string(args)
	for _, want := range []string{"-ss\n1.500000\n", "-t\n60.000000\n", "scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920", "libx264", "yuv420p", "aac", "+faststart"} {
		if !strings.Contains(argText, want) {
			t.Errorf("ffmpeg args missing %q:\n%s", want, argText)
		}
	}
}

func TestPlatformFormattingRejectsInvalidDurationAndClipID(t *testing.T) {
	stage := &PlatformFormatting{FFmpegPath: "/does/not/run"}
	tests := []struct {
		name string
		clip pipeline.ClipCandidate
	}{
		{name: "over 60 seconds", clip: pipeline.ClipCandidate{ID: "clip-1", Start: 0, End: 60.1, Accepted: true, SourceVideoPath: "source.mp4"}},
		{name: "inverted bounds", clip: pipeline.ClipCandidate{ID: "clip-1", Start: 4, End: 3, Accepted: true, SourceVideoPath: "source.mp4"}},
		{name: "unsafe ID", clip: pipeline.ClipCandidate{ID: "../escape", Start: 0, End: 3, Accepted: true, SourceVideoPath: "source.mp4"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := stage.Execute(context.Background(), []pipeline.ClipCandidate{tt.clip}, nil); err == nil {
				t.Fatal("Execute() error = nil, want validation error")
			}
		})
	}
}

func writeFakeFFmpeg(t *testing.T, path string) {
	t.Helper()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$CRP_FFMPEG_ARGS\"\nfor last do :; done\nprintf fake > \"$last\"\n"
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
}
