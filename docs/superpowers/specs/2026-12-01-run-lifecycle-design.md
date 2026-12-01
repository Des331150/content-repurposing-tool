# Run lifecycle design

## Intent

Make a Generation Run visible and isolated from upload through review readiness or failure. This is the first milestone toward the agreed flow: users review suggested clips before accepted clips are rendered.

## Goals

- Register each run before background processing starts and assign a collision-safe ID.
- Store source and intermediate files under a run-specific directory so concurrent uploads do not overwrite each other.
- Show the run's current stage, progress, and failure reason while processing.
- Preserve the latest progress update in the run record so refreshes show current progress.
- Keep the in-memory run state consistent when handlers read it and the pipeline updates it.
- End processing at review readiness. Rendering accepted clips is a later milestone.

## Non-goals

- Survive server restarts or persist runs in SQLite.
- Implement real clip rendering, captions, thumbnails, URL ingestion, or export cleanup.
- Redesign clip editing or review controls beyond making the review page available when analysis completes.

## Approaches

1. **In-memory lifecycle and per-run directories (recommended).** Keep the current single-process architecture. Create the run record before starting work, use a monotonic or random unique ID, and put all run files in a dedicated directory. This fixes visibility and cross-run file collisions with limited new infrastructure. Restart recovery remains out of scope.
2. **Persistent run store.** Store run state and metadata in SQLite while keeping files in per-run directories. This supports restart recovery but adds schema, recovery, and retention work before the primary flow is proven.

The chosen direction is the in-memory approach. The user approved this scope on 2026-12-01.

## Run lifecycle

Use explicit states: `running`, `ready_for_review`, and `failed`. Create and register a `running` record before launching pipeline work. Update its progress as stages report updates. On analysis completion, retain the generated candidates and set `ready_for_review`; on error, retain the error and set `failed`. The progress route must work throughout the run and display the terminal state and error when present.

This design changes the pipeline boundary described in ADR-0002: platform rendering and export must not run before review. Update the ADR when implementing that boundary change. This milestone only needs to expose candidate review after analysis; actual rendering after approval remains later work.

## Constraints and implementation calls

- Keep run state in process memory; a restart loses it.
- Allocate unique IDs independently of map length.
- Use one directory per run for uploaded source and intermediate files.
- Keep run directories under the existing temporary work root, which is removed when the server process exits.
- Ensure stages that create files use the run's directory. The current audio extraction stage has a fixed shared `WorkDir`, so adapt that boundary or construct run-scoped stage dependencies.
- Copy run state under the server mutex before rendering templates; do not expose mutable pointers to handlers.
- Return a progress-specific template fragment for polling rather than nesting a full page in an HTMX target.
- Do not add a database or a general job queue.

## Success criteria

- An upload immediately redirects to a page that can find its registered run.
- The page can show progress while processing and a useful failure state if a stage errors.
- Two concurrent uploads have distinct IDs and do not write into each other's directories.
- A successful analysis ends at review readiness without running formatting or export.
- Refreshing a page during a run still shows the current in-memory state.

## Open to the implementer

- Choose an atomic counter or random ID scheme, provided collisions are handled.
- Choose whether the upload redirects directly to the progress page or to a run page that includes progress; both must remain reachable throughout processing.
