<script lang="ts">
  import { onMount } from 'svelte';
  import { Call } from '@wailsio/runtime';
  import Icon from './Icon.svelte';
  import CustomSelect from './CustomSelect.svelte';
  import Pagination from './Pagination.svelte';
  import { PAGE_SIZE, pageCount } from '../pagination';

  type Options = { url: string; format: string; quality: string; workers: number; single: boolean; directory: string };
  type Item = { id: string; title: string; state: string; percent: number; attempt: number; path: string; message: string; details?: string };
  type History = { id: string; started: string; status: Status };
  type Status = { historyError?: string; running: boolean; phase: string; message: string; directory: string; elapsed: string; items: Item[]; options: Options; waitingForConnection?: boolean };
  let { options = $bindable() }: { options: Options } = $props();
  let status = $state<Status>({ running: false, phase: 'idle', message: '', directory: '', elapsed: '', items: [], options });
  let history = $state<History[]>([]), historyError = $state(''), view = $state<'queue' | 'history'>('queue');
  let historyQuery = $state(''), historyPage = $state(1);
  let historyRows = $derived(history.reduce<{run: History; item: Item}[]>((all, run) => all.concat((run.status.items.length ? run.status.items : [{id: run.id, title: run.status.options.url, state: run.status.phase === 'error' ? 'failed' : 'stopped', percent: 0, attempt: 0, path: '', message: run.status.message}]).map(item => ({run, item}))), []).filter(({item}) => `${item.title} ${item.id}`.toLowerCase().includes(historyQuery.trim().toLowerCase())));
  let currentHistoryPage = $derived(Math.min(historyPage, pageCount(historyRows.length)));
  let visibleHistory = $derived(historyRows.slice((currentHistoryPage - 1) * PAGE_SIZE, currentHistoryPage * PAGE_SIZE));
  let error = $state(''), busy = $state(false), choosing = $state(false), stopping = $state(false);
  let query = $state(''), stateFilter = $state('all'), page = $state(1);
  let completed = $derived(status.items.filter(item => item.state === 'complete').length);
  let skipped = $derived(status.items.filter(item => item.state === 'skipped').length);
  let failed = $derived(status.items.filter(item => item.state === 'failed').length);
  let finished = $derived(completed + skipped + failed);
  let active = $derived(status.items.filter(item => item.state === 'downloading' || item.state === 'retrying').length);
  let waiting = $derived(status.items.filter(item => item.state === 'waiting').length);
  let currentItems = $derived(status.items.filter(item => item.state !== 'complete' && item.state !== 'skipped'));
  let filtered = $derived(currentItems.filter(item =>
    (stateFilter === 'all' || item.state === stateFilter) &&
    `${item.title} ${item.id}`.toLowerCase().includes(query.trim().toLowerCase())));
  let currentPage = $derived(Math.min(page, pageCount(filtered.length)));
  let rows = $derived(filtered.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE));
  const stateLabels: Record<string, string> = {queued:'Queued', downloading:'Downloading', retrying:'Retrying', waiting:'Waiting for connection', complete:'Saved', skipped:'Already downloaded', failed:'Failed', stopped:'Stopped'};
  let editing = $state(false), actionBusy = $state(false);
  let settled = $derived(!status.running && status.items.length > 0);
  let success = $derived(settled && failed === 0 && completed + skipped === status.items.length);
  let compact = $derived(currentItems.length <= 1);
  let urlInput: HTMLInputElement;
  const qualityLimits = [4320, 2160, 1440, 1080, 720, 480, 360, 240, 144];
  let qualityState = $state<'idle' | 'loading' | 'video' | 'playlist' | 'error'>('idle');
  let heights = $state<number[]>([]);
  let qualityRetry = $state(0);
  let linkInfo = $derived.by(() => {
    try {
      const url = new URL(options.url.trim()), host = url.hostname.toLowerCase();
      if (!['http:', 'https:'].includes(url.protocol) || !(host === 'youtube.com' || host.endsWith('.youtube.com') || host === 'youtu.be')) return {playlist: false, video: false};
      return {playlist: !!url.searchParams.get('list'), video: !!url.searchParams.get('v') || (host === 'youtu.be' && url.pathname.length > 1)};
    } catch { return {playlist: false, video: false}; }
  });
  let singleVideo = $derived(linkInfo.playlist && linkInfo.video && options.single);
  let qualityOptions = $derived([
    {value:'best', label:'Best available'},
    ...(qualityState === 'video' ? heights : qualityState === 'playlist' ? qualityLimits : qualityState === 'error' || options.quality === 'best' ? [] : [Number(options.quality)]).map(height => ({value:String(height), label:`Up to ${height}p${height === 4320 ? ' (8K)' : height === 2160 ? ' (4K)' : ''}`}))
  ]);
  $effect(() => {
    const url = options.url.trim(), single = singleVideo, format = options.format, retry = qualityRetry;
    void retry;
    let current = true;
    heights = []; qualityState = 'idle';
    if (!url || format !== 'mp4') return () => { current = false; };
    let parsed: URL;
    try { parsed = new URL(url); } catch { return () => { current = false; }; }
    const host = parsed.hostname.toLowerCase();
    if (!['http:', 'https:'].includes(parsed.protocol) || !(host === 'youtube.com' || host.endsWith('.youtube.com') || host === 'youtu.be')) return () => { current = false; };
    qualityState = 'loading';
    const timer = setTimeout(async () => {
      try {
        const result = await Call.ByName('main.YouTubeService.DetectQualities', url, single) as {playlist:boolean; heights:number[]};
        if (!current) return;
        if (result.playlist) qualityState = 'playlist';
        else {
          heights = result.heights;
          qualityState = 'video';
          if (options.quality !== 'best' && !heights.includes(Number(options.quality))) options.quality = 'best';
        }
      } catch { if (current) { qualityState = 'error'; options.quality = 'best'; } }
    }, 600);
    return () => { current = false; clearTimeout(timer); };
  });
  async function outputAction(method: string, ...args: unknown[]) {
    actionBusy = true; error = '';
    try { await Call.ByName(`main.YouTubeService.${method}`, ...args); if (method === 'RetryFailed') { stateFilter = 'all'; page = 1; await sync(); } }
    catch (e) { error = e instanceof Error ? e.message : String(e); }
    finally { actionBusy = false; }
  }
  function another() { editing = true; options.url = ''; urlInput?.focus(); }
  let historyRequest = 0;
  async function loadHistory() {
    const request = ++historyRequest;
    try { const result = await Call.ByName('main.YouTubeService.History') as History[]; if (request === historyRequest) { history = result; historyError = ''; } }
    catch (e) { if (request === historyRequest) historyError = e instanceof Error ? e.message : String(e); }
  }
  let syncing = false, initialized = false;
  async function sync() {
    if (syncing) return;
    syncing = true;
    try {
      const wasRunning = status.running;
      const previousItems = status.items.map(item => `${item.id}:${item.state}`).join('|');
      status = await Call.ByName('main.YouTubeService.Status') as Status;
      if ((wasRunning && !status.running) || previousItems !== status.items.map(item => `${item.id}:${item.state}`).join('|')) void loadHistory();
      if (!initialized) {
        if (status.phase !== 'idle') options = {...status.options};
        else if (!options.directory) options.directory = status.directory;
        initialized = true;
      }
    } catch { /* Browser preview has no desktop runtime. */ }
    finally { syncing = false; }
  }
  onMount(() => { void sync(); void loadHistory(); const timer = setInterval(sync, 1000); return () => clearInterval(timer); });
  async function chooseFolder() {
    choosing = true; error = '';
    try { const path = await Call.ByName('main.YouTubeService.ChooseDirectory') as string; if (path) options.directory = path; }
    catch (e) { error = String(e); }
    finally { choosing = false; }
  }
  async function start() {
    busy = true; error = '';
    try {
      await Call.ByName('main.YouTubeService.Start', {...options, single: singleVideo});
      editing = false; query = ''; stateFilter = 'all'; page = 1; view = 'queue'; void loadHistory();
      await sync();
    } catch (e) { error = e instanceof Error ? e.message : String(e); }
    finally { busy = false; }
  }
  async function stop() {
    stopping = true; error = '';
    try { await Call.ByName('main.YouTubeService.Stop'); await sync(); }
    catch (e) { error = String(e); }
    finally { stopping = false; }
  }
</script>

<div class="app-shell youtube-workspace">
  <aside class="sidebar download-sidebar">
    <form onsubmit={(event) => { event.preventDefault(); void start(); }}>
      <h2 class="settings-heading">Download settings</h2>
      <label class="text-field-label" for="youtube-url">YouTube URL</label>
      <p class="help" id="youtube-url-help">Add a video or playlist link.</p>
      <input id="youtube-url" bind:this={urlInput} type="url" required placeholder="https://www.youtube.com/…" bind:value={options.url} aria-describedby="youtube-url-help" disabled={status.running || busy} />
      <label class="text-field-label" for="youtube-format">Format</label>
      <div class="download-choice"><CustomSelect id="youtube-format" label="Format" bind:value={options.format} disabled={status.running || busy} options={[{value:'mp4',label:'MP4 video'},{value:'mp3',label:'MP3 audio'}]} /></div>
      {#if options.format === 'mp4'}
      <label class="text-field-label" for="youtube-quality">Video quality</label>
      <div class="download-choice"><CustomSelect id="youtube-quality" label="Video quality" bind:value={options.quality} disabled={status.running || busy || qualityState === 'loading' || qualityState === 'idle'} describedby="youtube-quality-help" options={qualityOptions} /></div>
      <p class="help after-field" id="youtube-quality-help" aria-live="polite">{qualityState === 'loading' ? 'Detecting available video qualities…' : qualityState === 'playlist' ? `Qualities vary by video; this limit applies to each one.${linkInfo.video ? ' Enable “Download only this video” to detect its qualities.' : ''}` : qualityState === 'error' ? 'Could not detect qualities. Best available will download the highest available resolution.' : qualityState === 'idle' ? 'Paste a video link to detect its available qualities.' : options.quality === 'best' ? 'Highest available resolution, with no quality limit.' : 'Uses the best available source within this limit.'}</p>
      {#if qualityState === 'error'}<button type="button" class="text-button quality-retry" disabled={status.running || busy} onclick={() => qualityRetry++}>Retry quality detection</button>{/if}
      {:else}<p class="help audio-help">Audio uses the best available source.</p>{/if}
      <label class="text-field-label" for="youtube-directory">Save to</label>
      <div class="folder-field"><input id="youtube-directory" required bind:value={options.directory} placeholder="Choose a download folder" disabled={status.running || busy} /><button type="button" onclick={chooseFolder} disabled={status.running || busy || choosing} aria-label="Choose download folder"><Icon name="folder" /></button></div>
      <p class="help after-field">Playlists get their own folder inside this location.</p>
      {#if linkInfo.playlist}<section class="playlist-options" aria-labelledby="playlist-options-heading"><h2 id="playlist-options-heading" class="settings-heading">Playlist options</h2>
      <label class="text-field-label" for="youtube-workers">Concurrent downloads</label>
      <input id="youtube-workers" type="number" min="1" max="10" step="1" required bind:value={options.workers} disabled={status.running || busy || singleVideo} aria-describedby="youtube-workers-help" />
      <p class="help after-field" id="youtube-workers-help">{singleVideo ? 'One video at a time when downloading only this video.' : '1–10 videos at a time, sharing your connection.'}</p>
      {#if linkInfo.video}
      <div class="checkbox-wrapper-42">
        <input id="youtube-single" type="checkbox" bind:checked={options.single} disabled={status.running || busy} aria-describedby="youtube-single-help" />
        <label class="cbx" for="youtube-single" aria-hidden="true"></label>
        <label class="lbl" for="youtube-single">Download only this video</label>
      </div>
      <p class="help after-check" id="youtube-single-help">Ignore the playlist when the link includes both.</p>
      {/if}</section>{/if}
      {#if status.running}<button type="button" class="stop-button" onclick={stop} disabled={stopping}>{stopping ? 'Stopping…' : 'Stop downloads'}</button>
      {:else if !success || editing}<button type="submit" class="start-button" disabled={busy || !options.url.trim() || !options.directory.trim()}><Icon name="download-simple" />{busy ? 'Starting…' : status.phase === 'stopped' || status.phase === 'error' ? 'Resume downloads' : 'Start download'}</button>{:else}<button type="button" class="secondary-button another-button" onclick={another}>Download another</button>{/if}
      {#if error}<p class="download-error" role="alert">{error}</p>{/if}
    </form>
    <p class="download-note">Completed downloads are remembered. Use the same folder, format, and quality to skip saved videos and resume partial files.</p>
  </aside>
  <main class="main-content">
    <section class="results-card download-results" aria-label="YouTube downloads">
      <div class="download-heading"><div><h1>Downloads</h1><p role="status">{success ? `${completed + skipped} ${status.items.length === 1 ? 'video ready' : 'videos ready'} in your download folder.` : settled && failed ? `${completed + skipped} saved · ${failed} failed. Retry failed downloads below.` : 'Videos and playlists, saved to your computer.'}</p></div><span class="queue-count">{currentItems.length.toLocaleString()} {currentItems.length === 1 ? 'video' : 'videos'}</span></div>
      <div class="download-tabs" aria-label="Download views"><button type="button" class:tab-active={view === 'queue'} aria-pressed={view === 'queue'} onclick={() => view = 'queue'}><Icon name="download-simple" />Current downloads</button><button type="button" class:tab-active={view === 'history'} aria-pressed={view === 'history'} onclick={() => { view = 'history'; void loadHistory(); }}><Icon name="folder" />History <span>{historyRows.length}</span></button></div>
      {#if status.historyError || historyError}<p class="history-error" role="alert">{status.historyError || `Could not read download history: ${historyError}`}</p>{/if}
      {#if view === 'queue'}
      {#if settled && currentItems.length}<div class="result-actions">
        <button type="button" class:primary-action={success} class="secondary-button" disabled={actionBusy} onclick={() => outputAction('OpenFolder')}><Icon name="folder" />Open folder</button>
        {#if failed}<button type="button" class="secondary-button primary-action" disabled={actionBusy} onclick={() => outputAction('RetryFailed')}>{actionBusy ? 'Please wait…' : `Retry failed (${failed})`}</button>{/if}
        <button type="button" class="text-button" onclick={another}>Download another</button>
      </div>{/if}
      {#if !compact}<div class="download-toolbar"><div class="filter-wrap"><Icon name="magnifying-glass" /><input type="search" aria-label="Search downloads" placeholder="Search downloads" bind:value={query} oninput={() => page = 1} /></div><div class="status-choice"><CustomSelect id="youtube-status" label="Filter download status" bind:value={stateFilter} onchange={() => page = 1} options={[{value:'all',label:'All statuses'},...Object.entries(stateLabels).filter(([value]) => value !== 'complete' && value !== 'skipped').map(([value,label]) => ({value,label}))]} /></div></div>{/if}
      {#if status.waitingForConnection}
        <div class="connection-notice"><Icon name="warning-circle" /><div><strong>Waiting for connection</strong><p>The queue is paused while YouTube is unreachable. Downloads resume automatically when the connection returns; partial files are kept.</p></div></div>
      {/if}
      <div class="download-queue">
        {#if rows.length}
          <ul class="download-list" aria-label="Video download queue">
            {#each rows as item (item.id)}
              <li class="download-card">
                <div class="file-icon"><Icon name={item.state === 'complete' || item.state === 'skipped' ? 'check-circle' : item.state === 'failed' ? 'warning-circle' : 'download-simple'} /></div>
                <div class="card-body"><div class="card-top"><div><span class="video-title">{item.title || item.id}</span><span class="video-detail">{status.options.format === 'mp3' ? 'MP3 audio' : 'MP4 video'}{item.attempt > 0 ? ` · Attempt ${item.attempt} of 5` : ''}</span></div>{#if item.state === 'complete'}<span class="visually-hidden">Saved</span>{:else}<span class="download-state" class:saved={item.state === 'skipped'} class:failed={item.state === 'failed'} class:working={item.state === 'downloading' || item.state === 'retrying'} class:waiting={item.state === 'waiting'}>{stateLabels[item.state] || item.state}</span>{/if}</div>
                {#if !settled && item.state !== 'complete' && item.state !== 'skipped'}<div class="video-progress"><progress aria-label={`Download progress for ${item.title || item.id}`} max="100" value={item.percent}></progress><span>{Math.round(item.percent)}%</span></div>{/if}
                {#if item.state === 'failed' && item.message}<p class="failure-summary">{item.message}</p>{#if item.details}<details><summary>Technical details</summary><p>{item.details}</p></details>{/if}{/if}
                <div class="card-bottom"><details class="item-details"><summary>File details</summary><span class="video-detail">Video ID: {item.id}</span>{#if item.path}<span class="video-detail file-path">{item.path}</span>{/if}</details>
                {#if item.state === 'complete' && item.path}<div class="file-actions"><button type="button" class="card-action" disabled={actionBusy} onclick={() => outputAction('OpenOutput', item.id, false)}><Icon name="download-simple" />Open {status.options.format === 'mp3' ? 'audio' : 'video'}</button><button type="button" class="card-action" disabled={actionBusy} onclick={() => outputAction('OpenOutput', item.id, true)}><Icon name="folder" />Show in folder</button></div>{:else if item.state === 'skipped'}<button type="button" class="card-action" disabled={actionBusy} onclick={() => outputAction('OpenFolder')}><Icon name="folder" />Open folder</button>{/if}</div>
                </div>
              </li>
            {/each}
          </ul>
        {:else}
          <div class="download-empty">
            {#if currentItems.length}<h2>No matching downloads</h2><p>Try a different search or status.</p>
            {:else if status.items.length}<h2>No current downloads</h2><p>Find completed downloads in History.</p>
            {:else if status.waitingForConnection}<h2>Waiting for connection</h2><p>We’ll read your link automatically when YouTube is reachable.</p>
            {:else if status.running || busy}<h2>Reading your link</h2><p>Videos will appear once the playlist is ready.</p>
            {:else if status.phase === 'error'}<Icon name="warning-circle" /><h2>Download could not start</h2><p role="alert">{status.message || 'Please try again.'}</p>
            {:else if status.phase === 'complete'}<h2>No videos to download</h2><p>The playlist did not return any available videos.</p>
            {:else}<Icon name="download-simple" /><h2>Your downloads will appear here</h2><p>Add a YouTube link, choose a format, and start downloading.</p><p class="empty-requirements">Requires yt-dlp, FFmpeg, and Deno on this computer.</p>{/if}
          </div>
        {/if}
      </div>
      <Pagination page={currentPage} count={filtered.length} singular="video" plural="videos" label="Download queue pages" onchange={(next) => page = next} />
      {#if status.items.length > 1}
        <div class="download-footer">
          <div class="download-summary"><p>{finished} of {status.items.length} videos processed</p>{#if status.elapsed}<span>{status.elapsed} elapsed</span>{/if}</div>
          <p class="download-totals">{completed} saved · {skipped} already downloaded · {failed} failed{status.running ? status.waitingForConnection ? ` · ${waiting} waiting` : ` · ${active} active` : ''}</p>
          {#if status.running}<progress aria-label="Videos processed" max={status.items.length} value={finished}></progress>{/if}
        </div>
      {:else if status.phase === 'error' && status.items.length}
        <p class="history-error" role="alert">{status.message}</p>
      {/if}
      {:else}
      <div class="history-toolbar"><div><h2>Download history</h2><p>Your previous downloads, kept on this computer.</p></div><div class="filter-wrap"><Icon name="magnifying-glass" /><input type="search" aria-label="Search download history" placeholder="Search history" bind:value={historyQuery} oninput={() => historyPage = 1} /></div></div>
      <div class="download-queue history-queue">
        {#if visibleHistory.length}<ul class="download-list" aria-label="Download history">
          {#each visibleHistory as {run, item} (`${run.id}-${item.id}`)}
          <li class="download-card"><div class="file-icon"><Icon name={item.state === 'complete' || item.state === 'skipped' ? 'check-circle' : item.state === 'failed' ? 'warning-circle' : 'download-simple'} /></div><div class="card-body"><div class="card-top"><div><span class="video-title">{item.title || item.id}</span><span class="video-detail">{new Date(run.started).toLocaleString()} · {run.status.options.format === 'mp3' ? 'MP3 audio' : 'MP4 video'}</span></div>{#if item.state === 'complete'}<span class="visually-hidden">Saved</span>{:else}<span class="download-state" class:saved={item.state === 'skipped'} class:failed={item.state === 'failed'}>{stateLabels[item.state] || item.state}</span>{/if}</div><div class="card-bottom"><details class="item-details"><summary>File details</summary><span class="video-detail">Video ID: {item.id}</span><span class="video-detail file-path">{item.path || run.status.directory}</span>{#if item.message}<span class="video-detail">{item.message}</span>{/if}</details>{#if item.state === 'complete' && item.path}<div class="file-actions"><button type="button" class="card-action" disabled={actionBusy} onclick={() => outputAction('OpenHistoryOutput', run.id, item.id, false)}><Icon name="download-simple" />Open {run.status.options.format === 'mp3' ? 'audio' : 'video'}</button><button type="button" class="card-action" disabled={actionBusy} onclick={() => outputAction('OpenHistoryOutput', run.id, item.id, true)}><Icon name="folder" />Show in folder</button></div>{/if}</div></div></li>
          {/each}
        </ul>{:else}<div class="download-empty"><Icon name="folder" /><h2>{historyQuery ? 'No matching downloads' : 'No download history yet'}</h2><p>{historyQuery ? 'Try a different search.' : 'Your downloads will be saved here for later.'}</p></div>{/if}
      </div>
      <Pagination page={currentHistoryPage} count={historyRows.length} singular="video" plural="videos" label="Download history pages" onchange={(next) => historyPage = next} />
      {/if}
    </section>
  </main>
</div>

<style>
  .download-tabs { display:flex; gap:.4rem; padding:0 2.2rem; border-bottom:.1rem solid #e7e9ef; }
  .download-tabs button { display:flex; align-items:center; gap:.8rem; min-height:5rem; padding:0 1.4rem; border:0; border-bottom:.2rem solid transparent; background:none; color:#687181; font:500 1.3rem var(--font-ui); }
  .download-tabs button :global(.icon) { font-size:1.7rem; }
  .download-tabs button.tab-active { color:#3026bd; border-bottom-color:#3026ed; }
  .download-tabs button span { padding:.2rem .7rem; border-radius:2rem; background:#f0efff; font-size:1.1rem; }
  .download-list { display:grid; gap:1.2rem; margin:0; padding:2rem 2.2rem; list-style:none; }
  .download-card { display:flex; gap:1.5rem; padding:1.8rem; border:.1rem solid #e5e7ef; border-radius:.8rem; background:#fff; box-shadow:0 .2rem .8rem rgb(27 32 75 / 3%); }
  .file-icon { display:grid; place-items:center; flex:none; width:4.4rem; height:4.4rem; border-radius:.8rem; background:#f0efff; color:#4034d8; font-size:2.1rem; }
  .card-body { flex:1; min-width:0; }
  .card-top, .card-bottom { display:flex; justify-content:space-between; align-items:flex-start; gap:1.2rem; }
  .card-top > div { min-width:0; }
  .card-top .download-state { flex:none; padding:.4rem .9rem; border-radius:2rem; background:#f3f4f7; font-weight:500; }
  .card-top .download-state.saved { background:#eaf7f0; }
  .card-top .download-state.failed { background:#fceeee; }
  .card-top .download-state.working { background:#eeedff; }
  .card-bottom { align-items:center; flex-wrap:wrap; margin-top:1.4rem; }
  .card-bottom summary { color:#606a7b; font-size:1.2rem; }
  .card-bottom .file-actions { flex-direction:row; flex-wrap:wrap; gap:.8rem; }
  .card-action { display:inline-flex; align-items:center; gap:.6rem; min-height:3.4rem; padding:.6rem 1rem; border:.1rem solid #dedfeb; border-radius:.5rem; background:#fff; color:#3026bd; font:500 1.2rem var(--font-ui); }
  .card-action:hover:not(:disabled) { background:#f5f4ff; border-color:#c4c0f1; }
  .card-action :global(.icon) { font-size:1.5rem; }
  .download-card .video-progress { margin-top:1.5rem; }
  .history-toolbar { display:flex; align-items:center; justify-content:space-between; gap:1.5rem; padding:2rem 2.2rem 0; }
  .history-toolbar h2 { font-size:1.5rem; font-weight:600; }
  .history-toolbar p { margin-top:.5rem; color:var(--download-muted); font-size:1.2rem; }
  .history-toolbar .filter-wrap { width:25rem; max-width:50%; }
  .history-error { padding:1rem 2.2rem; color:#a32925; font-size:1.2rem; }
  @media (max-width:700px) { .card-top, .history-toolbar { flex-wrap:wrap; } .history-toolbar .filter-wrap { max-width:100%; } .download-list { padding:1.4rem; } }
  .youtube-workspace { --download-accent:#3026ed; --download-muted:#59616f; color:#171717; }
  .download-sidebar { padding-top:2.4rem; }
  .download-sidebar form { gap:0; }
  .download-sidebar input:not([type='checkbox']) { width:100%; min-width:0; min-height:4.4rem; margin:0 0 2rem; padding:.9rem 1.1rem; border:.1rem solid #c9cfd8; background:#fff; color:#171717; font:400 1.3rem var(--font-ui); letter-spacing:normal; }
  .download-choice { margin-bottom:2rem; }
  .download-sidebar input::placeholder { color:#626a76; }
  .download-sidebar :is(input:not([type='checkbox']), button):focus-visible, summary:focus-visible { outline:.2rem solid var(--download-accent); outline-offset:.2rem; }
  .download-sidebar input:disabled { background:#f4f5f7; color:#59616f; cursor:not-allowed; }
  .help { margin:-.3rem 0 .8rem; color:#555e69; font-size:1.2rem; line-height:1.5; }
  .after-field { margin:-1.2rem 0 2rem; }
  .checkbox-wrapper-42 { position:relative; display:flex; align-items:center; gap:.8rem; min-height:2.8rem; margin:0 0 .8rem; }
  .checkbox-wrapper-42 input[type='checkbox'] { position:absolute; z-index:1; inset-inline-start:0; top:50%; transform:translateY(-50%); width:1.9rem; height:1.9rem; margin:0; opacity:0; cursor:pointer; }
  .checkbox-wrapper-42 .cbx { position:relative; display:block; flex:0 0 1.9rem; width:1.9rem; height:1.9rem; border:.1rem solid #c8ccd4; border-radius:.3rem; background:#fff; transition:background .1s ease, border-color .1s ease; cursor:pointer; }
  .checkbox-wrapper-42 .cbx::after { content:''; position:absolute; box-sizing:border-box; top:50%; left:50%; width:.7rem; height:1.3rem; border-right:.2rem solid #fff; border-bottom:.2rem solid #fff; opacity:0; transform:translate(-50%, -58%) rotate(45deg) scale(0); transition:opacity .3s ease .15s, transform .3s ease .15s; }
  .checkbox-wrapper-42 .lbl { color:#171717; font:400 1.3rem/1.5 var(--font-ui); letter-spacing:normal; cursor:pointer; }
  .checkbox-wrapper-42 input:checked ~ .cbx { border-color:transparent; background:#6871f1; animation:jelly-42 .6s ease; }
  .checkbox-wrapper-42 input:checked ~ .cbx::after { opacity:1; transform:translate(-50%, -58%) rotate(45deg) scale(1); }
  .checkbox-wrapper-42 input:focus-visible ~ .cbx { outline:.2rem solid var(--download-accent); outline-offset:.3rem; }
  .checkbox-wrapper-42 input:not(:disabled):hover ~ .cbx { border-color:#6871f1; }
  .checkbox-wrapper-42 input:disabled, .checkbox-wrapper-42 input:disabled ~ label { cursor:not-allowed; }
  .checkbox-wrapper-42 input:disabled ~ .cbx { opacity:.5; }
  .checkbox-wrapper-42 input:disabled ~ .lbl { color:#737d8c; }
  @keyframes jelly-42 { from, to { transform:scale(1, 1); } 30% { transform:scale(1.25, .75); } 40% { transform:scale(.75, 1.25); } 50% { transform:scale(1.15, .85); } 65% { transform:scale(.95, 1.05); } 75% { transform:scale(1.05, .95); } }
  @media (prefers-reduced-motion:reduce) { .checkbox-wrapper-42 input:checked ~ .cbx { animation:none; } .checkbox-wrapper-42 .cbx, .checkbox-wrapper-42 .cbx::after { transition:none; } }
  .after-check { margin:0 0 2rem; }
  .folder-field { display:flex; gap:.6rem; margin-bottom:2rem; }
  .folder-field input { margin:0 !important; }
  .folder-field button { flex:none; width:4.4rem; border:.1rem solid #c9cfd8; background:#fff; color:#343a43; font-size:1.9rem; }
  .folder-field button:hover:not(:disabled) { background:#f4f5f7; }
  .start-button { display:flex; align-items:center; justify-content:center; gap:.8rem; }
  .download-note { margin:2.4rem 0 0; padding-top:1.6rem; border-top:.1rem solid #e2e5e9; color:#555e69; line-height:1.65; font-size:1.2rem; }
  .download-error { margin:1.4rem 0 0; color:#a32925; font-size:1.3rem; line-height:1.5; overflow-wrap:anywhere; }
  .download-heading { display:flex; align-items:center; justify-content:space-between; gap:1.6rem; padding:2.4rem 2.2rem; border-bottom:.1rem solid #e2e5e9; }
  h1 { color:#171717; font-size:2rem; font-weight:600; line-height:1.3; }
  .download-heading p { margin:.6rem 0 0; color:var(--download-muted); font-size:1.3rem; line-height:1.5; }
  .queue-count { flex:none; color:var(--download-muted); font-size:1.2rem; font-variant-numeric:tabular-nums; }
  .download-toolbar { display:flex; align-items:center; justify-content:space-between; gap:1.2rem; padding:1.6rem 2.2rem; }
  .download-toolbar .filter-wrap { width:28rem; max-width:100%; }
  .status-choice { width:19rem; max-width:100%; }
  .connection-notice { display:flex; align-items:flex-start; gap:1rem; padding:1.4rem 2.2rem; border-block:.1rem solid #e4d2a4; background:#fff8e8; color:#714b12; font-size:1.3rem; line-height:1.55; }
  .connection-notice > :global(.icon) { flex:none; margin-top:.2rem; font-size:1.8rem; }
  .connection-notice strong { font-weight:600; }
  .connection-notice p { margin-top:.3rem; }
  .download-queue { flex:1; min-height:0; overflow:auto; }
  .video-title { display:block; color:#171717; font-size:1.3rem; font-weight:600; line-height:1.5; white-space:normal; overflow-wrap:anywhere; }
  .video-detail { display:block; margin-top:.4rem; color:var(--download-muted); font-size:1.2rem; line-height:1.5; }
  .file-path { overflow-wrap:anywhere; }
  .failure-summary { margin-top:.6rem; color:#a32925; font-size:1.2rem; line-height:1.5; }
  summary { cursor:pointer; }
  .video-progress { display:flex; align-items:center; gap:1rem; font-size:1.2rem; font-variant-numeric:tabular-nums; }
  .video-progress span { width:3.8rem; flex:none; text-align:right; }
  progress { appearance:none; display:block; width:100%; height:.6rem; border:0 solid; border-radius:.1rem; overflow:clip; background:#e4e7ef; accent-color:var(--download-accent); }
  progress::-webkit-progress-bar { background:transparent; }
  progress::-webkit-progress-value { background:var(--download-accent); }
  progress::-moz-progress-bar { background:var(--download-accent); }
  progress:indeterminate { appearance:auto; height:1rem; }
  .download-state { display:inline-flex; align-items:center; gap:.5rem; color:#555e69; font-size:1.2rem; line-height:1.5; }
  .download-state.saved { color:#235a48; }
  .download-state.failed { color:#a32925; }
  .download-state.working { color:#2920b3; }
  .download-state.waiting { color:#714b12; }
  .download-empty { min-height:32rem; display:flex; flex-direction:column; justify-content:center; align-items:center; padding:4rem 2.4rem; text-align:center; }
  .download-empty > :global(.icon) { margin-bottom:1.6rem; color:var(--download-accent); font-size:3.2rem; }
  .download-empty h2 { font-size:1.6rem; font-weight:600; }
  .download-empty p { margin-top:.8rem; max-width:45rem; color:var(--download-muted); font-size:1.3rem; line-height:1.65; }
  .download-empty .empty-requirements { margin-top:2.4rem; font-size:1.2rem; }
  .download-footer { padding:1.6rem 2.2rem; border-top:.1rem solid #e2e5e9; }
  .download-summary { display:flex; justify-content:space-between; align-items:baseline; gap:1.6rem; font-size:1.3rem; line-height:1.6; }
  .download-summary p { overflow-wrap:anywhere; }
  .download-summary span { flex:none; color:var(--download-muted); font-size:1.2rem; font-variant-numeric:tabular-nums; }
  .download-totals { margin:.6rem 0 1.2rem; color:var(--download-muted); font-size:1.2rem; }
  .download-results { min-height:0; }
  .download-results > :not(.download-queue) { flex-shrink:0; }
  .settings-heading { margin:0 0 1.6rem; color:#171717; font:600 1.4rem var(--font-ui); }
  .playlist-options { margin:0 0 2rem; padding-top:1.6rem; border-top:.1rem solid #e2e5e9; }
  .playlist-options .after-check { margin-bottom:0; }
  .audio-help { margin-bottom:2rem; }
  .quality-retry { margin:-1.6rem 0 1.2rem; }
  .result-actions { display:flex; flex-wrap:wrap; align-items:center; gap:1rem; padding:1.4rem 2.2rem; border-bottom:.1rem solid #e2e5e9; }
  .secondary-button { min-height:3.8rem; padding:.8rem 1.2rem; display:inline-flex; align-items:center; justify-content:center; gap:.6rem; border:.1rem solid #c9cfd8; background:#fff; color:#343a43; font:600 1.3rem var(--font-ui); }
  .secondary-button:hover:not(:disabled) { background:#f4f5f7; }
  .primary-action { background:var(--download-accent); border-color:var(--download-accent); color:#fff; }
  .primary-action:hover:not(:disabled) { background:#251bc9; }
  .text-button { padding:.5rem 0; min-height:3.2rem; border:0; background:transparent; color:#2920b3; text-align:left; font:500 1.2rem var(--font-ui); }
  .text-button:hover:not(:disabled) { text-decoration:underline; text-underline-offset:.3rem; }
  button:disabled { opacity:.55; cursor:not-allowed; }
  button:focus-visible { outline:.2rem solid var(--download-accent); outline-offset:.2rem; }
  .another-button { width:100%; }
  .file-actions { display:flex; align-items:flex-start; flex-direction:column; }
  .item-details { color:var(--download-muted); }
  .download-queue { scrollbar-width:thin; scrollbar-color:#c9cfd8 #f4f5f7; }
  .youtube-workspace ::selection { background:#dfdcff; color:#201985; }
  .download-sidebar input { caret-color:var(--download-accent); }
  @media (max-width:1100px) { .download-heading { padding:1.6rem; } .result-actions { padding:1rem 1.6rem; } .download-footer { padding:1.2rem 1.6rem; } .download-toolbar { flex-wrap:wrap; padding:1rem 1.6rem; } .download-summary { flex-wrap:wrap; gap:.4rem; } }
  @media (max-height:720px) {
    .download-sidebar { padding-top:1.6rem; }
    .download-sidebar input:not([type='checkbox']), .download-choice { margin-bottom:1.2rem; }
    .help { font-size:1.2rem; }
    .after-field { margin:-.4rem 0 1.2rem; }
    .folder-field { margin-bottom:1.2rem; }
    .playlist-options { margin-bottom:1.2rem; }
    .download-note { margin-top:1.6rem; }
  }
  @media (forced-colors:active) { progress { appearance:auto; } .download-state { color:CanvasText !important; } .checkbox-wrapper-42 input:checked ~ .cbx { background:Highlight; border-color:Highlight; } .checkbox-wrapper-42 .cbx::after { border-color:HighlightText; } }
</style>
