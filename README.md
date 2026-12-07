# Mapscout

Mapscout is a Wails v3 desktop app for researching businesses and Google Maps
reviews, discovering and verifying business email addresses, and downloading
YouTube videos or audio. The business search uses
[gosom/google-maps-scraper](https://github.com/gosom/google-maps-scraper) as a
separate process and shows results as they are collected.

## Build and run

You need Go 1.26.2 or newer, Node.js with npm, and the platform prerequisites
for [Wails v3](https://v3.wails.io/getting-started/installation/). On Linux,
install the GTK 4 and WebKitGTK 6 development packages.

Build the desktop app and frontend, then launch it:

```sh
make build
./bin/mapscout
```

The app also needs the upstream Google Maps scraper and its Playwright browser
runtime. Follow the scraper's
[installation instructions](https://github.com/gosom/google-maps-scraper#download-a-binary),
including `PLAYWRIGHT_INSTALL_ONLY=1` to install the browser runtime. Name the
executable `google-maps-scraper` and put it beside the Mapscout executable, in
the project's `bin/` directory, or on `PATH`. Alternatively, set
`MAPSCOUT_SCRAPER` to its absolute path. The current integration was developed
against upstream v1.21.0. Verify upstream release assets against their
published checksums before use.

## Development workflow

Run `make dev` to start Vite and the desktop app together. Frontend changes reload automatically; Go changes rebuild and restart the desktop app. The command installs the project-local Wails CLI and frontend dependencies on the first run and stops Vite when the app exits. Set `VITE_PORT=9250 make dev` to use another port, or `WAILS3=/path/to/wails3 make dev` to use a specific CLI.

## Business search

For incremental detailed and grid discovery, build the patched scraper from a clean checkout of upstream v1.21.0 (revision `3176636ab1177d2532f2435a52d3455228d7f2a8`):

```sh
git clone --branch v1.21.0 --depth 1 https://github.com/gosom/google-maps-scraper.git /tmp/mapscout-upstream
bash scripts/build-patched-scraper.sh /tmp/mapscout-upstream
```

This requires the Go version specified by the upstream project. The app prefers `bin/mapscout-patched-scraper` when present; `MAPSCOUT_SCRAPER` still overrides it. For a packaged app, place the patched binary beside Mapscout and install the upstream Playwright browser runtime. The patched scraper starts detail jobs while discovery continues and uses available place identifiers to avoid scheduling the same business twice. Basic rows appear as soon as listing details are extracted, then update after email collection. Rows marked incomplete are provisional; only completed results are restored after a restart. It waits up to 15 seconds for new listings after scrolling; a timeout or the selected depth can stop discovery before all results are available. Google may also limit results, so neither detailed nor grid mode guarantees complete coverage.

Enter one or more comma-separated keywords, a country, and one or more comma-separated cities or states, then select **Start search**. Detailed searches request website emails; availability depends on the website and Google. Searches use up to eight concurrent jobs, with one browser for a single keyword–location combination or two browsers for multiple combinations. Results depend on Google's response and are not a complete directory.

Search files are retained in the operating system's user configuration directory under `mapscout/jobs`. The most recent results are restored when the app starts; interrupted detailed and grid searches show their saved query and mode and can be resumed with the same settings. Completed searches and fast mode do not offer resume. If saved results are damaged or contain an incomplete record, the app reports the problem and keeps readable results available to export. Proxy credentials are not saved; enter the same proxy again before resuming a search that used one. **Columns** controls which fields appear in the table and exports. Select Emails before starting or resuming a search to collect website emails; other business fields are obtained together from the listing. **Find emails** checks all currently filtered businesses, including those with emails, using up to four businesses concurrently and two requests per business. It follows same-site links found in headers and footers and checks external pages linked from those areas one level deep, including public social profiles. It combines newly found addresses with existing ones, saves discoveries with the search. Blocked websites are skipped and counted; the Email search status column identifies blocked, failed, and other outcomes for the current session. Some social profiles may block automated access; businesses without a website are reported separately. **Verify emails** checks syntax, DNS MX records, and disposable, role, and free-provider classifications for distinct addresses in the filtered results. It also attempts an SMTP check from the desktop computer using outbound port 25, without sending a message. The results distinguish SMTP acceptance, explicit mailbox-not-found responses, and inconclusive checks. A catch-all response, policy refusal or timeout is inconclusive; the basic results remain available. SMTP acceptance does not guarantee delivery. Results are saved in the Email verification column. **Filter** narrows results by minimum rating, review count, category, and whether a website or email is present. **Export** saves the currently filtered results and selected columns as CSV, JSON, or Excel. The total number of results is not known in advance.
The table and exports include business fields, including ratings and review counts; review text is omitted. Missing values are blank; structured values are stored as JSON text. Scroll the table horizontally to see additional columns.

## Google Maps reviews

**Review Scraper** loads Google Maps in headless Chrome or Chromium using a separate persistent profile under the application configuration directory. It captures review responses as the browser loads them and combines them with review cards, deduplicating by review ID. It skips downloading Google-hosted photo files while retaining available photo URLs. If network capture is unavailable, it continues to use the cards. Google controls pagination and may limit results; response formats can change and some fields may be unavailable. If sign-in is required, a visible browser opens; sign in and select **Continue after sign in**, and collection resumes in the background. The table shows 50 reviews per page; search and export cover all matching results across pages. Choose columns and export as CSV, JSON, or Excel. Results remain in memory for the current app session, so export them before closing the app or starting another review search.

The previous in-house extractor and its tests are preserved in `archive/legacy-extractor/` as reference; the original command-line prototype remains available separately. The upstream scraper is MIT licensed; see its [license](https://github.com/gosom/google-maps-scraper/blob/v1.21.0/LICENSE).

## YouTube Downloader

The **YouTube Downloader** workspace integrates the worker pool from the local
`Youtube-Video-Downloader` project. Install `yt-dlp`, `ffmpeg`, and `deno` on
`PATH`, then enter a video or playlist URL, choose MP4 or MP3, a quality limit,
and a download folder. Downloads default to three simultaneous videos and can
use between one and ten workers. **Download only this video** ignores playlist
parameters on a video link. Both batch controls live under **More options**;
video quality is shown only for MP4.

The queue reports per-video progress, attempts, saved files, skipped successes,
and failures. Downloads continue when switching workspaces. Stop downloads to
cancel active downloads and their conversion processes. Five attempts are
allowed per video, with increasing waits between failures.

If a download or playlist request reports a connection failure, the app checks
whether YouTube is reachable. A confirmed outage pauses new work and shows
**Waiting for connection**. It checks again every five seconds, resumes
automatically after recovery, and does not spend video retry attempts during
the outage. Partial files and their last displayed progress are kept. Stop
downloads also cancels the connection wait. Video availability errors and HTTP
refusals keep the normal bounded retry policy. Failed videos show a short
explanation; **Technical details** expands the downloader log. When the queue
finishes, **Retry failed** retries only failed videos in the existing playlist
folder, preserving saved results and the original format and quality.

Saved rows offer **Open video** / **Open audio** and **Show in folder**.
**Open folder** opens the resolved destination, including playlist subfolders.
If the file manager does not support selecting a file, Show in folder opens its
containing folder. Missing or moved files produce a readable error.

Playlists use a subfolder named after the playlist. The destination's
`.ytgo-archive.txt` tracks successful downloads separately for audio and each
requested video quality. Restart with the same link, folder, format, and quality
to skip archived successes and resume available partial files. Queue details
are retained for the current app session. Tool updates remain explicit through
the original downloader's commands or the tools' installers.

## Command-line prototype

```sh
go run .
```

The CLI prompts for the same search criteria and keeps Chrome open after extraction until Ctrl+C. Its profile is `browser_profile` under the current directory. Use `-profile ./another_profile` for an isolated session, `-chrome /path/to/chrome` to select a browser, or `-url http://localhost:8080` to open a specific page. Never run two browsers against the same profile simultaneously.

## Development checks

```sh
npm --prefix frontend run check
npm --prefix frontend run build
go test ./...
go test -buildvcs=false -tags desktop ./...
```

The browser integration test is opt-in with `MAPSCRAPER_BROWSER_TEST=1`. Inter and the country list are bundled; their notices are in `frontend/src/assets`.
