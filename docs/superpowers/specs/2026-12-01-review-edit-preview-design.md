# Review editing and preview design

## Intent

Help users decide whether each suggested clip uses the right time range before they render accepted clips.

## Goals

- Show one inline preview player for the source video and let users preview a candidate's current start/end range.
- Allow users to edit both clip boundaries and save them before rendering.
- Reject malformed, negative, inverted, longer-than-60-second, or out-of-source boundaries with a clear message while preserving the review page.
- Determine and retain the real source duration instead of assuming every uploaded video lasts 60 seconds.
- Serve the original source video with HTTP range support so browser playback can seek without downloading the full file first.

## Non-goals

- Generate thumbnails, persist runs across server restarts, or redesign clip ranking.
- Add multi-platform preview, caption editing, or frame-accurate editing below a tenth of a second.

## Approaches

1. **One shared source preview with per-candidate range controls (chosen).** Each candidate has a Preview action that seeks the shared player to its current start and pauses at its end. This gives users clip-specific feedback while loading the source only once.
2. **A separate video player in every candidate card.** This is simple to reason about but creates several players for the same large source video and makes the review page heavier.

The user chose editing and preview as the next review improvement on 2026-12-01; the shared player is the implementation approach.

## Interaction

- The review page has one source-video player and candidate cards with editable start/end fields and a Preview action.
- Preview seeks to the candidate's current start time and plays until its current end time, then pauses.
- Saving an edit submits both values. On success, the page shows the saved values and preview uses them.
- Invalid edits return to the review page with the entered values and a visible validation message; the stored candidate remains unchanged.
- Editing and preview actions are available only while the run is `ready_for_review`.

## Boundary rules

- Parse both values as finite decimal seconds.
- Require `start >= 0`, `end > start`, `end - start <= 60`, and `end <= SourceVideo.Duration`.
- Keep the existing one-decimal input precision.
- Probe source duration at upload using `ffprobe`; reject uploads with a clear error if duration cannot be read or is not finite and positive.
- Use the source duration for display, validation, and preview bounds.

## Constraints and implementation calls

- Store duration in the existing `SourceVideo.Duration` field.
- Add a source-video route that looks up the run in memory and serves its stored source path with `http.ServeFile`, which supports HTTP range requests.
- Keep one video element on the page. Candidate Preview controls pass the currently displayed form values to JavaScript; the player seeks on metadata readiness and pauses at the selected end time.
- Do not store untrusted client paths or use user-supplied paths in the source route.
- Keep the existing review look and controls; change only the preview and edit portions.

## Success criteria

- Upload records an actual positive source duration.
- Preview starts at the selected clip start and pauses at its selected end.
- Valid edits survive a page refresh and are used by subsequent preview and rendering.
- Invalid or malicious numeric inputs do not change the stored candidate and show a clear message.
- Source video requests support seeking, and unknown runs return 404.

## Open to the implementer

- Choose the exact ffprobe command and parsing method.
- Choose accessible labels and keyboard behavior for the Preview action, while keeping the range easy to identify.
