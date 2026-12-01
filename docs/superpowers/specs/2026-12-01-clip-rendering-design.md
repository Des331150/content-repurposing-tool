# Clip rendering design

## Intent

Let users render the clips they accepted during review and download the resulting video files.

## Goals

- Add an explicit `Render accepted clips` action after review.
- Trim each accepted clip from the uploaded source video.
- Produce vertical 9:16 MP4 output, capped at 60 seconds per clip.
- Save rendered clips under that Generation Run's directory.
- Show render progress and errors, and expose individual and ZIP downloads after completion.
- Do not render rejected clips or clips that have not been accepted.

## Non-goals

- Burn-in captions, thumbnails, URL ingestion, persistent run state, or support for multiple target platforms.
- Automatically render on accept or edit.
- Add a database or background job service.

## Approaches

1. **Explicit batch render after review (chosen).** The user accepts/rejects and edits suggested clips, then submits one render action. The app renders all accepted clips for that run and exposes downloads when finished. This avoids re-rendering clips after edits and rejection changes.
2. **Render each clip on acceptance.** This makes one clip available sooner, but edits and later rejection require rerendering or cleanup and complicate progress and download state.

The user chose the explicit batch render flow on 2026-12-01.

## User flow and run states

Analysis ends at `ready_for_review`. The review page provides a `Render accepted clips` button. Submitting it starts rendering for that run and moves the state to `rendering`. On success, the run moves to `complete`; on failure, it moves to `failed` and retains a useful error. The UI shows render progress while processing and individual plus ZIP downloads after completion. A run with no accepted clips must not start rendering and must show a clear message.

## Rendering behavior

- Use ffmpeg to seek to each candidate's start time, trim to its end time, and crop/scale to 9:16.
- Enforce the existing 60-second maximum at render time as well as during candidate selection.
- Write each output to a deterministic path under the run directory, such as `<runDir>/clips/<clipID>.mp4`.
- Pass the configured default target platform into formatting for output metadata; do not add a platform selector in this milestone.
- Repeated render submissions for a run already in `rendering` or `complete` must not start a second concurrent render.
- Disable accept, reject, and edit actions once rendering starts so the submitted candidate snapshot cannot change mid-render.
- The ZIP must contain only successfully rendered, accepted clips.
- If any clip render fails, delete outputs from that batch and leave downloads unavailable until a later successful render.

## Constraints and implementation calls

- Keep run state in memory and reuse the per-run directory from the lifecycle milestone.
- Reuse the existing `PlatformFormatting` and `Export` stage interfaces where they fit; refactor only as needed to pass the source path, run-specific output directory, and platform into rendering.
- Preserve the current review decisions and edited clip boundaries when rendering begins.
- Do not expose download actions until output files exist and the run is `complete`.
- Caption rendering remains a later milestone.

## Success criteria

- A user can accept and edit candidates, submit one render action, and see progress.
- Only accepted clips are rendered, each as a playable vertical MP4 no longer than 60 seconds.
- A user can download one rendered clip or a ZIP containing the rendered accepted clips after completion.
- Empty acceptance, ffmpeg failure, and duplicate render requests produce clear, safe outcomes.

## Open to the implementer

- Choose ffmpeg's crop anchor and scaling filter to preserve the most useful picture area while filling a 9:16 frame.
- Choose whether output audio is copied or re-encoded, provided the MP4 plays in common social apps.
- Choose the exact visible progress wording, while preserving stage, percentage, and error information.
