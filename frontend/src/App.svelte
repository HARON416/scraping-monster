<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { Call } from '@wailsio/runtime';
  import WindowControls from './components/WindowControls.svelte';
  import Icon from './components/Icon.svelte';
  import ReviewWorkspace from './components/ReviewWorkspace.svelte';
  import YouTubeWorkspace from './components/YouTubeWorkspace.svelte';
  import Alert from './components/Alert.svelte';
  import englishFlag from './assets/flags/rectangular/us.svg';
  import CountrySelect from './components/CountrySelect.svelte';
  import CellValue from './components/CellValue.svelte';
  import ColumnPicker from './components/ColumnPicker.svelte';
  import ExportMenu from './components/ExportMenu.svelte';
  import Pagination from './components/Pagination.svelte';
  import ResultFilterPanel from './components/ResultFilter.svelte';
  import { defaultResultFilter, matchesResult } from './resultFilters';
  import { columns, columnWidth } from './columns';
  import { buildLocationQueries, splitSearchTerms } from './searchQueries';
  import { PAGE_SIZE, pageCount } from './pagination';
  type Business = {fields?: Record<string, string>; name: string; category: string; address: string; phone: string; website: string; rating: string; reviews: string; hours: string; listing_url: string; error?: string; pending?: boolean};
  type EmailProgress = { running: boolean; total: number; done: number; found: number; noWebsite: number; blocked: number; noNew: number; failed: number; message: string };
  type VerificationProgress = { running: boolean; total: number; done: number; invalid: number; noMX: number; domainFound: number; unknown: number; smtpAccepted: number; smtpRejected: number; smtpUnknown: number; message: string };
  type Status = { reviewRunning?: boolean; phase: 'idle' | 'running' | 'complete' | 'error' | 'stopped'; running: boolean; message: string; total: number; elapsed: string; results: Business[]; savedQuery?: string; savedMode?: string; canResume?: boolean; emailDiscovery?: EmailProgress; emailVerification?: VerificationProgress };
  let activeTool = $state<'business' | 'reviews' | 'youtube'>('business');
  let youtubeOptions = $state({url:'', format:'mp4', quality:'1080', workers:3, single:false, directory:''});
  let reviewUrls = $state('');
  let keyword = $state(''), country = $state('United States'), location = $state(''), filter = $state(''), error = $state('');
  let status = $state<Status>({phase:'idle', running:false, message:'Ready when you are', total:0, elapsed:'', results:[]});
  let resultFilter = $state(defaultResultFilter());
  let categories = $derived([...new Set(status.results.map(row => row.fields?.category || row.category).filter(Boolean))].sort((a, b) => a.localeCompare(b)));
  let maxReviews = $derived(status.results.reduce((max, row) => Math.max(max, Number((row.fields?.review_count || row.reviews || '0').replace(/,/g, '')) || 0), 0));
  let filtered = $derived(status.results.filter(row => matchesResult(row, filter, resultFilter)));
  let page = $state(1);
  let currentPage = $derived(Math.min(page, pageCount(filtered.length)));
  let pageRows = $derived(filtered.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE));
  let selectedColumns = $state<string[]>(columns.map(([key]) => key));
  let visibleColumns = $derived(columns.filter(([key]) => selectedColumns.includes(key)));
  let visibleWidth = $derived(visibleColumns.reduce((sum, [key]) => sum + columnWidth(key), 0));
  let searchForm = $state<HTMLFormElement>(undefined!);
  let options = $state({mode:'detailed', geo:'', radius:10000, zoom:15, gridBBox:'', gridCell:1, gridStrict:false, depth:10, concurrency:8, browserPoolSize:1, pagesPerBrowser:8, lang:'en', proxies:'', inactivity:'3m'});
  let starting = $state(false), emailStarting = $state(false), verifyingStarting = $state(false), resuming = $state(false);
  let processing = $derived(starting || resuming || emailStarting || verifyingStarting || status.running || Boolean(status.emailDiscovery?.running) || Boolean(status.emailVerification?.running) || Boolean(status.reviewRunning));
  let notificationRegion: HTMLDivElement;
  let previousFocus: HTMLElement | null = null;
  function rememberFocus(event: FocusEvent) { if (!notificationRegion?.contains(event.target as Node)) previousFocus = event.target as HTMLElement; }
  async function dismissNotification(close: () => void) {
    const hadFocus = notificationRegion?.contains(document.activeElement);
    close();
    if (hadFocus) { await tick(); const next = notificationRegion?.querySelector<HTMLButtonElement>('button'); (next || previousFocus)?.focus(); }
  }
  let dismissedStatusError = $state('');
  let success = $state('');
  let successTitle = $state('Export successful');
  let confirmReplace = $state(false);
  let validationAttempted = $state(false);
  let keywordInput = $state<HTMLInputElement>();
  let locationInput = $state<HTMLInputElement>();
  let syncSequence = 0;
  let failedCount = $derived(status.results.filter(row => row.error).length);
  let windowControls = $state<WindowControls>();
  let filterInput = $state<HTMLInputElement>(undefined!);
  let tableScroller = $state<HTMLDivElement>(undefined!);
  function resetResultsScroll() { page = 1; tableScroller?.scrollTo({ top: 0 }); }
  function changePage(next: number) { page = next; tableScroller?.scrollTo({ top: 0 }); }
  let shortcut = $state("Ctrl /");
  let preview = $derived(buildLocationQueries(keyword, location, country).join('\n'));
  let searchReady = $derived(Boolean(preview));
  function capitalizeKeyword(input: HTMLInputElement) {
    const match = /^(\s*)(\p{L})/u.exec(input.value);
    if (!match) return;
    const first = match[2], upper = first.toLocaleUpperCase();
    if (first === upper) return;
    const start = input.selectionStart, end = input.selectionEnd;
    const position = match[1].length;
    const adjust = (offset: number) => offset > position ? offset + upper.length - first.length : offset;
    input.value = match[1] + upper + input.value.slice(position + first.length);
    keyword = input.value;
    if (start !== null && end !== null) input.setSelectionRange(adjust(start), adjust(end));
  }
  function capitalizeLocation(input: HTMLInputElement) {
    const capitalize = (value: string) => value.replace(/(^|[\s-])(\p{L})/gu, (_, prefix: string, letter: string) => prefix + letter.toLocaleUpperCase());
    const original = input.value, updated = capitalize(original);
    if (original === updated) return;
    const start = input.selectionStart, end = input.selectionEnd;
    input.value = updated;
    location = updated;
    if (start !== null && end !== null) input.setSelectionRange(capitalize(original.slice(0, start)).length, capitalize(original.slice(0, end)).length);
  }
  async function sync() { const sequence = ++syncSequence; try { const next = await Call.ByName('main.ScrapeService.Status') as Status; if (sequence === syncSequence) status = next; } catch { /* Browser preview has no desktop runtime. */ } }
  async function start() {
    if (processing || !searchReady) return;
    validationAttempted = true;
    if ((!splitSearchTerms(keyword).length || !country || !splitSearchTerms(location).length)) {
      if (!splitSearchTerms(keyword).length) keywordInput?.focus();
      else if (!country) document.getElementById('country')?.focus();
      else locationInput?.focus();
      return;
    }
    validationAttempted = false;
    error = '';
    if (status.results.length) { confirmReplace = true; return; }
    await runSearch();
  }
  async function runSearch() {
    if (processing || !searchReady || !searchForm?.reportValidity()) return;
    starting = true;
    confirmReplace = false;
    error = '';
    dismissedStatusError = '';
    ++syncSequence;
    const isFast = options.mode === 'fast', isGrid = options.mode === 'grid';
    const multipleSearches = buildLocationQueries(keyword, location, country).length > 1;
    const selectedOptions = {
      ...options,
      query: preview,
      geo: isFast ? options.geo : '', radius: isFast ? options.radius : 0,
      gridBBox: isGrid ? options.gridBBox : '', gridCell: isGrid ? options.gridCell : 0,
      gridStrict: isGrid && options.gridStrict,
      email: !isFast && selectedColumns.includes('emails'),
      browserPoolSize: isFast ? 0 : multipleSearches ? 2 : 1,
      pagesPerBrowser: isFast ? 0 : multipleSearches ? 4 : 8,
    };
    try { await Call.ByName('main.ScrapeService.StartWithOptions', selectedOptions); filter = ''; resetResultsScroll(); await sync(); }
    catch (e) { if (status.phase === 'error') dismissedStatusError = status.message; error = e instanceof Error ? e.message : String(e); }
    finally { starting = false; }
  }
  async function findEmails() {
    if (processing) return;
    emailStarting = true;
    try { error = ''; const indices = status.results.reduce<number[]>((indices, row, index) => { if (matchesResult(row, filter, resultFilter)) indices.push(index); return indices; }, []); await Call.ByName('main.ScrapeService.StartEmailDiscovery', indices); await sync(); }
    catch (e) { error = e instanceof Error ? e.message : String(e); }
    finally { emailStarting = false; }
  }
  async function verifyEmails() {
    if (processing) return;
    verifyingStarting = true;
    try { error = ''; const indices = status.results.reduce<number[]>((indices, row, index) => { if (matchesResult(row, filter, resultFilter)) indices.push(index); return indices; }, []); await Call.ByName('main.ScrapeService.StartEmailVerification', indices); await sync(); }
    catch (e) { error = e instanceof Error ? e.message : String(e); }
    finally { verifyingStarting = false; }
  }
  async function stopVerification() { try { await Call.ByName('main.ScrapeService.StopEmailVerification'); await sync(); } catch (e) { error = e instanceof Error ? e.message : String(e); } }
  async function stopEmails() { try { await Call.ByName('main.ScrapeService.StopEmailDiscovery'); await sync(); } catch (e) { error = e instanceof Error ? e.message : String(e); } }
  async function resume() { if (processing) return; resuming = true; try { error = ''; dismissedStatusError = ''; await Call.ByName('main.ScrapeService.ResumeWithEmail', options.proxies, selectedColumns.includes('emails')); await sync(); } catch (e) { error = e instanceof Error ? e.message : String(e); } finally { resuming = false; } }
  async function stop() { try { await Call.ByName('main.ScrapeService.Stop'); await sync(); } catch (e) { error = String(e); } }
  async function exportResults(format: 'csv' | 'json' | 'xlsx', rows: Business[] = filtered) {
    success = '';
    try {
      const keys = visibleColumns.map(([key]) => key);
      const records = rows.map(row => visibleColumns.reduce<Record<string, string>>((record, [key]) => { record[key] = row.fields?.[key] ?? ''; return record; }, {}));
      let path: string;
      if (format === 'xlsx') {
        path = await Call.ByName('main.ScrapeService.SaveExcel', keys, records) as string;
      } else {
        const escape = (value: string) => '"' + value.replace(/"/g, '""') + '"';
        const content = format === 'csv'
          ? [keys.map(escape).join(','), ...records.map(record => keys.map(key => escape(record[key])).join(','))].join('\r\n')
          : JSON.stringify(records, null, 2);
        path = await Call.ByName('main.ScrapeService.SaveTextExport', format, content) as string;
      }
      if (path) { error = ''; successTitle = 'Export successful'; success = `${format === 'xlsx' ? 'Excel' : format.toUpperCase()} file saved to ${path}`; }
    } catch (e) { error = e instanceof Error ? e.message : String(e); }
  }
  onMount(() => { if (typeof notificationRegion?.showPopover === 'function') notificationRegion.showPopover(); shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘ /' : 'Ctrl /'; void Call.ByName('main.ScrapeService.RestoreLast').then(sync).catch((e) => { error = e instanceof Error ? e.message : String(e); void sync(); }); const timer = setInterval(sync, 1000); return () => clearInterval(timer); });
</script>

<svelte:window onfocusin={rememberFocus} oncontextmenu={(event) => event.preventDefault()} onkeydown={(event) => { if ((event.ctrlKey || event.metaKey) && event.key === '/') { event.preventDefault(); filterInput?.focus(); } }} />
<div class="workspace">
  <header class="top-bar">
    <div class="language-selector">
      <img src={englishFlag} alt="" />
      <select aria-label="Language"><option value="en">English</option></select>
      <span class="language-caret"><Icon name="caret-down" /></span>
    </div>
    <div class="drag-area" aria-hidden="true" ondblclick={() => windowControls?.toggleMaximise()}></div>
    <WindowControls bind:this={windowControls} onerror={(message) => { error = message; }} />
  </header>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (The scrollable navigation must be reachable for keyboard scrolling.) -->
  <nav class="scraper-nav" aria-label="Scraper tools" tabindex="0">
    <div class="scraper-nav-items">
      <button type="button" class="scraper-nav-item" class:active={activeTool === 'business'} aria-current={activeTool === 'business' ? 'page' : undefined} onclick={() => activeTool = 'business'}><Icon name="buildings" /> Business Scraper (Google)</button>
      <button type="button" class="scraper-nav-item" disabled><Icon name="buildings" /> Business (Bing)</button>
      <button type="button" class="scraper-nav-item" disabled><Icon name="buildings" /> Business (Yandex)</button>
      <button type="button" class="scraper-nav-item" class:active={activeTool === 'reviews'} aria-current={activeTool === 'reviews' ? 'page' : undefined} onclick={() => activeTool = 'reviews'}><Icon name="chat-circle" /> Review Scraper</button>
      <button type="button" class="scraper-nav-item" class:active={activeTool === 'youtube'} aria-current={activeTool === 'youtube' ? 'page' : undefined} onclick={() => activeTool = 'youtube'}><Icon name="download-simple" /> YouTube Downloader</button>
      <button type="button" class="scraper-nav-item" disabled><Icon name="envelope" /> Domain Email Scraper</button>
      <button type="button" class="scraper-nav-item" disabled><Icon name="facebook-logo" /> Facebook Page Scraper</button>
    </div>
  </nav>
  {#if activeTool === 'youtube'}
    <YouTubeWorkspace bind:options={youtubeOptions} />
  {:else if activeTool === 'reviews'}
    <ReviewWorkspace bind:urls={reviewUrls} businessBusy={status.running || Boolean(status.emailDiscovery?.running) || Boolean(status.emailVerification?.running)}
      onexportstart={() => { success = ''; error = ''; }}
      onexportsuccess={(format, path) => { successTitle = 'Export successful'; success = `${format === 'xlsx' ? 'Excel' : format.toUpperCase()} file saved to ${path}`; }}
      onexporterror={(message) => { error = message; }} />
  {:else}
  <div class="app-shell">
    <aside class="sidebar business-search-sidebar">
      <form bind:this={searchForm} onsubmit={(event) => { event.preventDefault(); void start(); }}>
        <label class="text-field-label" for="keyword">Keyword</label><p class="field-help" id="keyword-help">Separate multiple keywords with commas.</p><div class="input-wrap text-field"><input id="keyword" bind:this={keywordInput} bind:value={keyword} oninput={(event) => { if (!(event as unknown as InputEvent).isComposing) capitalizeKeyword(event.currentTarget); }} oncompositionend={(event) => capitalizeKeyword(event.currentTarget)} placeholder="Eg salons, bars" aria-required="true" aria-invalid={validationAttempted && !splitSearchTerms(keyword).length ? 'true' : undefined} aria-describedby={validationAttempted && !splitSearchTerms(keyword).length ? 'keyword-help validation-error' : 'keyword-help'} disabled={starting || status.running}/></div>
        <label class="text-field-label" for="country">Country</label><CountrySelect bind:value={country} disabled={starting || status.running} />
        <label class="text-field-label" for="location">State or city</label><p class="field-help" id="location-help">Separate multiple cities or states with commas. Each is searched separately with every keyword.</p><div class="input-wrap text-field"><input id="location" bind:this={locationInput} bind:value={location} autocapitalize="words" oninput={(event) => { if (!(event as unknown as InputEvent).isComposing) capitalizeLocation(event.currentTarget); }} oncompositionend={(event) => capitalizeLocation(event.currentTarget)} placeholder="Eg Toronto, Vancouver" aria-required="true" aria-invalid={validationAttempted && !splitSearchTerms(location).length ? 'true' : undefined} aria-describedby={validationAttempted && !splitSearchTerms(location).length ? 'location-help validation-error' : 'location-help'} disabled={starting || status.running}/></div>
        {#if validationAttempted && (!splitSearchTerms(keyword).length || !country || !splitSearchTerms(location).length)}<p id="validation-error" class="error" role="alert">Enter a keyword, country, and state or city to start.</p>{/if}
        {#if confirmReplace}
          <div class="replace-notice" role="group" aria-label="Replace current results">
            <p>Starting a new search will replace your current results.</p>
            <button type="button" class="replace-export" onclick={() => exportResults('csv', status.results)}>Export current results</button>
            <div class="replace-actions"><button type="button" class="replace-cancel" onclick={() => confirmReplace = false}>Cancel</button><button type="button" class="replace-continue" disabled={!searchReady || processing} onclick={runSearch}>Start new search</button></div>
          </div>
        {:else}
          <button class="start-button" type="submit" disabled={!searchReady || processing}>{starting ? 'Starting search…' : 'Start search'}</button>
        {/if}
        {#if status.running}<button type="button" class="stop-button" onclick={stop}>Stop search</button>{:else if status.canResume}<div class="resume-info"><p class="resume-info-label">Saved search · {status.savedMode === 'grid' ? 'Grid' : 'Detailed'}</p><p class="resume-query">{status.savedQuery}</p><button type="button" class="resume-button" disabled={processing} onclick={resume}>Resume search</button></div>{/if}
        <div class="search-status" role="status" aria-live="polite" aria-atomic="true">
          {#if status.phase && status.phase !== 'idle'}
            {#if status.phase !== 'error'}<p>{status.message}</p>{/if}
            {#if status.total > 0}<p>{status.results.length} of {status.total} businesses processed{#if status.elapsed && !status.running} · {status.elapsed}{/if}</p>{:else if status.elapsed && !status.running}<p>Elapsed time: {status.elapsed}</p>{/if}
            {#if failedCount > 0}<p>{failedCount} {failedCount === 1 ? 'business has' : 'businesses have'} incomplete details.</p>{/if}
          {/if}
        </div>
      </form>
    </aside>
    <main class="main-content">
      <section class="results-card" aria-label="Search results">
        <div class="card-heading"><div class="card-actions"><div class="filter-wrap"><Icon name="magnifying-glass" /><input bind:this={filterInput} aria-label="Filter results" placeholder="Search businesses" bind:value={filter} oninput={resetResultsScroll}/><kbd>{shortcut}</kbd></div><div class="results-actions"><button type="button" class="results-action" disabled={processing || filtered.length === 0} onclick={findEmails}><Icon name="envelope-simple-open" /> Find emails</button><button type="button" class="results-action" disabled={processing || !filtered.some(row => Boolean(row.fields?.emails?.trim()))} onclick={verifyEmails}><Icon name="check-circle" /> Verify emails</button><ColumnPicker bind:selected={selectedColumns} disabled={processing || status.results.length === 0} /><ResultFilterPanel bind:value={resultFilter} {categories} {maxReviews} onchange={resetResultsScroll} disabled={processing || status.results.length === 0} /><ExportMenu disabled={processing || filtered.length === 0} onexport={exportResults} /></div></div></div>
        {#if status.emailVerification && status.emailVerification.total > 0}
          <div class="email-progress" role="status" aria-live="polite">
            <div><strong role="status">{status.emailVerification.message}</strong><p>{status.emailVerification.done} of {status.emailVerification.total} checked · {status.emailVerification.domainFound} with MX records · {status.emailVerification.invalid} invalid syntax · {status.emailVerification.noMX} without MX records · {status.emailVerification.unknown} DNS unknown<br />SMTP: {status.emailVerification.smtpAccepted ?? 0} accepted · {status.emailVerification.smtpRejected ?? 0} mailbox rejected · {status.emailVerification.smtpUnknown ?? 0} inconclusive</p></div>
            {#if status.emailVerification.running}<button type="button" onclick={stopVerification}>Stop</button>{/if}
            <progress aria-label="Email verification progress" max={status.emailVerification.total} value={status.emailVerification.done}></progress>
          </div>
        {/if}
        {#if status.emailDiscovery && status.emailDiscovery.total > 0}
          <div class="email-progress" role="status" aria-live="polite">
            <div><strong>{status.emailDiscovery.message}</strong><p>{status.emailDiscovery.done} of {status.emailDiscovery.total} checked · {status.emailDiscovery.found} with new emails · {status.emailDiscovery.noNew} with no new emails · {status.emailDiscovery.noWebsite} without a website · {status.emailDiscovery.blocked} blocked · {status.emailDiscovery.failed} failed</p></div>
            {#if status.emailDiscovery.running}<button type="button" onclick={stopEmails}>Stop</button>{/if}
            <progress aria-label="Email search progress" max={status.emailDiscovery.total} value={status.emailDiscovery.done}></progress>
          </div>
        {/if}
        <!-- svelte-ignore a11y_no_noninteractive_tabindex (The scrollable table must be reachable for keyboard scrolling.) -->
        <div class="table-scroll" bind:this={tableScroller} role="region" aria-label="Business results table" tabindex="0"><table style={`width: ${visibleWidth}rem`}><caption class="visually-hidden">Business search results</caption><colgroup>{#each visibleColumns as [key]}<col style={`width: ${columnWidth(key)}rem`} />{/each}</colgroup><thead><tr>{#each visibleColumns as [key, label]}<th scope="col" class:business-column={key === 'title'}>{label}</th>{/each}</tr></thead><tbody>{#each pageRows as row}<tr>{#each visibleColumns as [key]}{#if key === 'title'}<th scope="row" class="business-name"><CellValue value={row.fields?.[key] || ''} onerror={(message) => { error = message; }} />{#if row.pending}<small class="row-error">{status.running ? 'Collecting details…' : 'Details incomplete'}</small>{:else if row.error}<small class="row-error">Some details unavailable</small>{/if}</th>{:else if key === 'category' && row.fields?.category}<td><span class="category-tag"><CellValue value={row.fields.category} /></span></td>{:else}<td><CellValue value={row.fields?.[key] || ''} onerror={(message) => { error = message; }} /></td>{/if}{/each}</tr>{/each}</tbody></table>
          {#if filtered.length === 0}
            <div class="empty">
              {#if status.results.length}<h3>No matching businesses</h3><p>Try a different filter.</p>
              {:else if starting || status.running}<progress class="results-loader" aria-label="Searching for businesses"></progress><h3>Searching for businesses</h3><p>Results will appear here as they are collected.</p>
              {:else if status.phase === 'error'}<h3>Search could not finish</h3><p>Check the notification and try again.</p>
              {:else if status.phase === 'stopped'}<h3>Search stopped</h3><p>Start a new search when you are ready.</p>
              {:else if status.phase === 'complete'}<h3>No businesses found</h3><p>Try another keyword or location.</p>
              {:else}<h3>Find businesses</h3><p>Enter a keyword and location to begin.</p>{/if}
            </div>
          {/if}
        </div>
        <Pagination page={currentPage} count={filtered.length} singular="business" plural="businesses" label="Business results pages" onchange={changePage} />
        {#if status.running}
          <div class="search-progress">
            <div class="search-progress-summary">
              <div><p class="search-progress-title">Collecting leads</p><p class="search-progress-count">{status.results.length.toLocaleString()} {status.results.length === 1 ? 'lead' : 'leads'} loaded</p></div>
              <p class="search-progress-time"><span>Elapsed time</span><strong>{status.elapsed || '0s'}</strong></p>
            </div>
            <progress aria-label="Search in progress"></progress>
          </div>
        {/if}
      </section>
    </main>
  </div>
  {/if}
</div>

<div class="notifications" role="region" aria-label="Notifications" bind:this={notificationRegion} {...({ popover: 'manual' } as any)}>
  {#if success}<Alert message={success} title={successTitle} variant="success" onclose={() => dismissNotification(() => success = '')} />{/if}
  {#if error}<Alert message={error} onclose={() => dismissNotification(() => error = '')} />{/if}
  {#if status.phase === 'error' && status.message && status.message !== dismissedStatusError}<Alert message={status.message} onclose={() => dismissNotification(() => dismissedStatusError = status.message)} />{/if}
</div>
