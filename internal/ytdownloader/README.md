This package adapts the local `Youtube-Video-Downloader` project's ytgo engine
for Mapscout. The original worker pool, format selection, retries, dependency
checks, archive keys, and tests are retained. `desktop.go` adds a validated Go
API and progress events; process cancellation also stops descendant processes.

The desktop entry point disables automatic dependency updates. Install or
update yt-dlp, FFmpeg, and Deno using their existing installers or the original
project's update commands. No ytgo executable or checkout is needed at runtime.

Archives and partial files remain in the destination directory. Queue details
live in memory; to resume after restarting Mapscout, enter the same link and
choose the same destination, format, and quality.
