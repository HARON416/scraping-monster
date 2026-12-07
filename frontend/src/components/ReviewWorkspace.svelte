<script lang="ts">
  import { onMount } from 'svelte';
  import { Call } from '@wailsio/runtime';
  import Icon from './Icon.svelte';
  import CellValue from './CellValue.svelte';
  import ColumnPicker from './ColumnPicker.svelte';
  import ExportMenu from './ExportMenu.svelte';
  import Pagination from './Pagination.svelte';
  import { PAGE_SIZE, pageCount } from '../pagination';

  let { urls = $bindable(''), businessBusy = false, onexportstart, onexportsuccess, onexporterror }: {
    urls: string;
    businessBusy?: boolean;
    onexportstart: () => void;
    onexportsuccess: (format: 'csv' | 'json' | 'xlsx', path: string) => void;
    onexporterror: (message: string) => void;
  } = $props();
  const reviewColumns: [string, string][] = [
    ['business_name','Business name'], ['cid','CID'], ['Name','Author'], ['ProfilePicture','Profile picture'], ['Rating','Rating'], ['Description','Review'], ['Images','Images'], ['When','Posted'],
    ['review_id','Review ID'], ['source','Source'], ['author_url','Author URL'], ['reply_text','Owner reply']
  ];
  type ReviewStatus = {running: boolean; phase: string; message: string; results: Record<string,string>[]; places: number; limited: number; elapsed: string; waitingForLogin: boolean};
  type ReviewDelta = Omit<ReviewStatus, 'results'> & { generation: number; revision: number; reset: boolean; changes: {index: number; row: Record<string,string>}[] };
  let status = $state<ReviewStatus>({running:false, phase:'idle', message:'', results:[], places:0, limited:0, elapsed:'', waitingForLogin:false});
  let selected = $state(reviewColumns.map(([key]) => key));
  let visible = $derived(reviewColumns.filter(([key]) => selected.includes(key)));
  let query = $state(''), error = $state(''), busy = $state(false);
  let filtered = $derived(query.trim() ? status.results.filter(row => Object.values(row).some(value => value.toLowerCase().includes(query.trim().toLowerCase()))) : status.results);
  let page = $state(1);
  let reviewTable: HTMLDivElement;
  function changePage(next: number) { page = next; if (reviewTable) reviewTable.scrollTop = 0; }
  let totalPages = $derived(pageCount(filtered.length));
  let currentPage = $derived(Math.min(page, totalPages));
  let pageRows = $derived(filtered.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE));
  let validURLs = $derived(urls.split('\n').filter(url => url.trim()).length);
  let generation = 0, revision = 0, syncing = false;
  async function sync() {
    if (syncing) return;
    syncing = true;
    try {
      const next = await Call.ByName('main.ScrapeService.ReviewChanges', generation, revision) as ReviewDelta;
      if (next.reset) { status.results = []; page = 1; }
      for (const change of next.changes) status.results[change.index] = change.row;
      generation = next.generation; revision = next.revision;
      status.running = next.running; status.phase = next.phase; status.message = next.message;
      status.places = next.places; status.limited = next.limited; status.elapsed = next.elapsed; status.waitingForLogin = next.waitingForLogin;
    } catch { /* Desktop runtime unavailable in browser preview. */ } finally { syncing = false; }
  }
  onMount(() => { void sync(); const timer = setInterval(sync, 1000); return () => clearInterval(timer); });
  async function start() { busy = true; error = ''; try { await Call.ByName('main.ScrapeService.StartReviewScrape', urls); query=''; page=1; await sync(); } catch(e) { error = e instanceof Error ? e.message : String(e); } finally { busy=false; } }
  async function continueAfterLogin() { try { await Call.ByName('main.ScrapeService.ContinueReviewScrape'); await sync(); } catch(e) { error = e instanceof Error ? e.message : String(e); } }
  async function stop() { try { await Call.ByName('main.ScrapeService.StopReviewScrape'); await sync(); } catch(e) { error = e instanceof Error ? e.message : String(e); } }
  async function exportReviews(format: 'csv' | 'json' | 'xlsx') {
    onexportstart();
    const keys=visible.map(([key]) => key);
    const records=filtered.map(row => keys.reduce<Record<string,string>>((record, key) => { record[key] = row[key] || ''; return record; }, {}));
    try {
      let path: string;
      if (format === 'xlsx') path = await Call.ByName('main.ScrapeService.SaveExcel', keys, records) as string;
      else {
        const escape = (value: string) => '"' + value.replace(/"/g, '""') + '"';
        const content = format === 'json' ? JSON.stringify(records, null, 2) : [keys.map(escape).join(','), ...records.map(row => keys.map(key => escape(row[key])).join(','))].join('\r\n');
        path = await Call.ByName('main.ScrapeService.SaveTextExport', format, content) as string;
      }
      if(path) { error=''; onexportsuccess(format, path); }
    } catch(e) { onexporterror(e instanceof Error ? e.message : String(e)); }
  }
</script>

<div class="app-shell review-workspace">
  <aside class="sidebar review-sidebar">
    <label class="text-field-label" for="review-urls">Google Maps URLs</label>
    <p class="review-help" id="review-urls-help">Enter one place URL per line.</p>
    <textarea id="review-urls" bind:value={urls} aria-describedby="review-urls-help" disabled={status.running || busy} placeholder={'https://maps.google.com/…\nhttps://maps.google.com/…'} spellcheck="false"></textarea>
    <p class="review-url-count">{urls.split('\n').filter(url => url.trim()).length} URLs added</p>
    {#if status.waitingForLogin}<button type="button" class="start-button" onclick={continueAfterLogin}>Continue after sign in</button>{/if}
    {#if status.running}<button type="button" class="stop-button" onclick={stop}>Stop scraping</button>{:else}<button type="button" class="start-button" disabled={!validURLs || busy || businessBusy} onclick={start}>{busy ? 'Starting…' : 'Start scraping'}</button>{/if}
    {#if status.message}<p class="review-availability" role="status">{status.message}{#if status.limited > 0} {status.limited} {status.limited === 1 ? 'place has' : 'places have'} partial or limited results.{/if}</p>{/if}
    {#if error}<p class="review-error" role="alert">{error}</p>{/if}
  </aside>
  <main class="main-content">
    <section class="results-card review-results" aria-label="Review results">
      <div class="review-heading"><div><p class="review-eyebrow">YOUR RESULTS</p><h2>Reviews</h2><p>Customer feedback, all in one place.</p></div><span class="review-count">{filtered.length} {filtered.length === 1 ? 'review' : 'reviews'}</span></div>
      <div class="review-toolbar"><div class="filter-wrap"><Icon name="magnifying-glass" /><input type="search" aria-label="Search reviews" placeholder="Search reviews" bind:value={query} oninput={() => changePage(1)} /></div><div class="results-actions"><ColumnPicker bind:selected columns={reviewColumns} /><ExportMenu disabled={!filtered.length} onexport={exportReviews} /></div></div>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (The scrollable table is keyboard accessible.) -->
      <div class="table-scroll review-table" role="region" aria-label="Review results table" tabindex="0" bind:this={reviewTable}>
        <table style={`width: ${visible.length * 19}rem`}><caption class="visually-hidden">Review results</caption><thead><tr>{#each visible as [key, label]}<th scope="col">{label}</th>{/each}</tr></thead><tbody>{#each pageRows as row}<tr>{#each visible as [key]}<td><CellValue value={row[key] || ''} onerror={(message) => error=message} /></td>{/each}</tr>{/each}</tbody></table>
        {#if filtered.length === 0}
          <div class="review-empty">
            {#if status.waitingForLogin && !status.results.length}
              <h3>Sign in to continue</h3><p>Complete sign-in in the browser, then select Continue after sign in.</p>
            {:else if (status.running || busy) && !status.results.length}
              <progress class="results-loader" aria-label="Collecting reviews"></progress><h3>Collecting reviews</h3><p>Results appear as each place is processed.</p>
            {:else if status.results.length}
              <h3>No matching reviews</h3><p>Try a different search.</p>
            {:else}
              <div class="review-empty-icon"><Icon name="chat-circle" /></div><h3>Reviews will appear here</h3><p>Add Google Maps place URLs and start scraping.</p>
            {/if}
          </div>
        {/if}
      </div>
      <Pagination page={currentPage} count={filtered.length} singular="review" plural="reviews" label="Review results pages" onchange={changePage} />
      {#if status.phase !== 'idle' || busy}
        <div class="search-progress">
          <div class="search-progress-summary">
            <div><p class="search-progress-title">{status.waitingForLogin ? 'Waiting for sign in' : status.running || busy ? 'Collecting reviews' : status.phase === 'complete' ? 'Review collection complete' : status.phase === 'stopped' ? 'Review collection stopped' : 'Review collection failed'}</p><p class="search-progress-count">{status.results.length.toLocaleString()} {status.results.length === 1 ? 'review' : 'reviews'} loaded · {status.places} {status.places === 1 ? 'place' : 'places'} processed</p></div>
            <p class="search-progress-time"><span>Elapsed time</span><strong>{status.elapsed || '0s'}</strong></p>
          </div>
          {#if (status.running || busy) && !status.waitingForLogin}<progress aria-label="Review collection in progress"></progress>{:else if status.phase === 'complete'}<progress aria-label="Review collection complete" max="1" value="1"></progress>{/if}
        </div>
      {:else}
        <div class="review-footer"><span>Review results</span><span>0 reviews loaded</span></div>
      {/if}
    </section>
  </main>
</div>

<style>
  .review-empty-icon { display:grid; place-items:center; color:#3026ed; background:#f0efff; border:.1rem solid #e0dfff; }
  .review-eyebrow { margin:0 0 .4rem; color:#777f8c; font-size:1rem; font-weight:700; letter-spacing:.09em; }
  h2,h3,p { margin:0; }
  .review-sidebar .text-field-label { margin:0 0 .8rem; font-size:1.2rem; font-weight:600; letter-spacing:.04em; text-transform:uppercase; }
  .review-help { margin:0 0 1rem; color:#626b76; font-size:1.3rem; }
  textarea { box-sizing:border-box; flex:1 0 20rem; width:100%; min-height:20rem; resize:none; padding:1.3rem; border:.1rem solid #b9bec8; border-radius:.1rem; color:#171717; font:400 1.3rem/1.7 var(--font-ui); }
  textarea::placeholder { color:#88919d; } textarea:focus-visible { outline:.2rem solid #3026ed; outline-offset:.1rem; }
  .review-url-count { margin:1rem 0 2rem; color:#77808d; font-size:1.2rem; }
  .review-sidebar .start-button { flex-shrink:0; }
  .review-error { margin-top:1.3rem; color:#b42318; font-size:1.2rem; line-height:1.5; }
  .review-availability { margin-top:1.3rem; color:#626b76; font-size:1.2rem; line-height:1.5; }
  .review-heading { display:flex; justify-content:space-between; align-items:center; gap:2rem; padding:2.4rem 2.2rem 2rem; }
  .review-heading h2 { color:#171717; font-size:2rem; font-weight:600; }
  .review-heading h2 + p { margin-top:.5rem; color:#687281; font-size:1.3rem; }
  .review-count { padding:.6rem 1rem; border:.1rem solid #e0e3e8; border-radius:.3rem; color:#59616f; background:#f8f9fb; font-size:1.2rem; white-space:nowrap; }
  .review-toolbar { position:relative; z-index:4; display:flex; justify-content:space-between; align-items:center; gap:1.5rem; padding:0 2.2rem 1.8rem; }
  .review-toolbar .filter-wrap { width:min(32rem, 100%); }
  .review-toolbar input:disabled { background:transparent; }
  .review-table { min-height:25rem; }
  .review-table thead { position:sticky; top:0; z-index:1; }
  .review-empty { position:sticky; left:0; width:100%; min-height:30rem; box-sizing:border-box; display:flex; flex-direction:column; align-items:center; justify-content:center; text-align:center; padding:4rem 2rem; }
  .review-empty-icon { width:5.6rem; height:5.6rem; border-radius:50%; font-size:2.5rem; margin-bottom:1.8rem; }
  .review-empty h3 { color:#252a32; font-size:1.6rem; font-weight:600; }
  .review-empty p { max-width:30rem; margin:.8rem 0 1.7rem; color:#77808d; font-size:1.3rem; line-height:1.5; }
  .review-footer { display:flex; justify-content:space-between; gap:1rem; padding:1.5rem 2.2rem; border-top:.1rem solid #e2e5e9; color:#77808d; font-size:1.2rem; }
  @media (max-width: 75rem) { .review-toolbar { flex-wrap:wrap; } }
</style>
