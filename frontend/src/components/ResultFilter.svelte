<script lang="ts">
  import { tick } from 'svelte';
  import Icon from './Icon.svelte';
  import PresenceSelect from './PresenceSelect.svelte';
  import { defaultResultFilter, type ResultFilter } from '../resultFilters';
  let { value = $bindable(), categories, maxReviews, onchange, disabled = false }: { value: ResultFilter; categories: string[]; maxReviews: number; onchange: () => void; disabled?: boolean } = $props();
  let open = $state(false);
  $effect(() => { if (disabled) open = false; });
  let trigger: HTMLButtonElement;
  let panel = $state<HTMLDivElement>();
  let top = $state(0), right = $state(0), maxHeight = $state(0);
  let active = $derived(value.minRating > 0 || value.minReviews > 0 || value.categories !== null || value.website !== 'all' || value.email !== 'all');
  async function toggle() {
    if (open) { open = false; return; }
    const rect = trigger.getBoundingClientRect(), root = parseFloat(getComputedStyle(document.documentElement).fontSize);
    const topPx = Math.max(8, Math.min(rect.bottom + 6, window.innerHeight - 180));
    top = topPx / root; right = Math.max(8, window.innerWidth - rect.right) / root;
    maxHeight = Math.min(60, Math.max(0, window.innerHeight - topPx - 8) / root);
    open = true; await tick(); panel?.querySelector<HTMLInputElement>('input')?.focus();
  }
  function categoryChanged(category: string, checked: boolean) {
    const chosen = value.categories === null ? [...categories] : value.categories;
    value.categories = checked ? [...chosen, category] : chosen.filter(item => item !== category);
    if (value.categories.length === categories.length && categories.every(item => value.categories?.includes(item))) value.categories = null;
    onchange();
  }
  function outside(event: PointerEvent) { if (open && !trigger.contains(event.target as Node) && !panel?.contains(event.target as Node)) open = false; }
  function keydown(event: KeyboardEvent) { if (open && event.key === 'Escape') { event.preventDefault(); open = false; trigger.focus(); } }
</script>
<svelte:window onpointerdown={outside} onkeydown={keydown} onresize={() => open = false} />
<button type="button" class="results-action" bind:this={trigger} {disabled} aria-expanded={open} aria-controls={open ? 'result-filters' : undefined} onclick={toggle}><Icon name="funnel" /> Filter{#if active}<span class="active-dot" aria-label="Filters active"></span>{/if}</button>
{#if open}
  <div id="result-filters" class="filter-panel" bind:this={panel} style={`top:${top}rem; right:${right}rem; max-height:${maxHeight}rem`}>
    <div class="panel-heading"><strong>Filters</strong><button type="button" onclick={() => { value = defaultResultFilter(); onchange(); }}>Reset</button></div>
    <div class="filter-section">
      <label for="filter-rating">Minimum rating <span>{value.minRating ? value.minRating.toFixed(1) : 'Any'}</span></label>
      <input id="filter-rating" type="range" min="0" max="5" step="0.1" bind:value={value.minRating} oninput={onchange} />
      <div class="range-labels"><span>Any</span><span>5.0</span></div>
    </div>
    <div class="filter-section">
      <label for="filter-reviews">Minimum review count <span>{value.minReviews || 'Any'}</span></label>
      <input id="filter-reviews" type="range" min="0" max={Math.max(1, maxReviews, value.minReviews)} step="1" bind:value={value.minReviews} oninput={onchange} />
      <div class="range-labels"><span>Any</span><span>{Math.max(maxReviews, value.minReviews).toLocaleString()}</span></div>
    </div>
    <fieldset class="filter-section">
      <legend>Category</legend>
      <div class="category-actions"><button type="button" onclick={() => { value.categories = null; onchange(); }}>All</button><button type="button" onclick={() => { value.categories = []; onchange(); }}>Clear all</button></div>
      <div class="category-list">
        {#each categories as category}
          <label class="category-option"><input type="checkbox" checked={value.categories === null || value.categories.includes(category)} onchange={(event) => categoryChanged(category, event.currentTarget.checked)} /><span class="check-box" aria-hidden="true"></span><span>{category}</span></label>
        {:else}<p class="empty-categories">Categories appear as results are collected.</p>{/each}
      </div>
    </fieldset>
    <div class="filter-section">
      <span class="field-label">Has website</span>
      <PresenceSelect label="Has website" bind:value={value.website} {onchange} />
    </div>
    <div class="filter-section">
      <span class="field-label">Has email</span>
      <PresenceSelect label="Has email" bind:value={value.email} {onchange} />
    </div>
  </div>
{/if}
<style>
  .filter-panel { position:fixed; z-index:50; box-sizing:border-box; width:min(34rem, calc(100vw - 1.6rem)); overflow:auto; padding:0 1.5rem; border:.1rem solid #d8dce3; background:#fff; color:#171717; box-shadow:0 .3rem 1rem rgb(0 0 0 / 12%); font:400 1.3rem var(--font-ui); }
  .panel-heading { display:flex; align-items:center; justify-content:space-between; padding:1.3rem 0; border-bottom:.1rem solid #e2e5e9; font-size:1.4rem; }
  button:not(.results-action) { padding:.3rem; border:0; background:transparent; color:#3026bd; font:600 1.2rem var(--font-ui); cursor:pointer; }
  button:focus-visible, input:focus-visible { outline:.2rem solid #3026ed; outline-offset:.2rem; }
  .filter-section { box-sizing:border-box; display:block; min-width:0; margin:0; padding:1.4rem 0; border:0; border-bottom:.1rem solid #e2e5e9; }
  .filter-section:last-child { border-bottom:0; }
  .filter-section > label, .field-label, legend { display:block; margin:0 0 .8rem; padding:0; color:#171717; font:600 1.3rem var(--font-ui); letter-spacing:normal; }
  .filter-section > label span { float:right; color:#555e69; font-weight:400; }
  input[type=range] { display:block; width:100%; margin:0; accent-color:#3026ed; cursor:pointer; }
  .range-labels { display:flex; justify-content:space-between; margin-top:.4rem; color:#626b76; font-size:1.2rem; }
  .category-actions { display:flex; justify-content:flex-end; gap:1rem; margin-top:-2.4rem; margin-bottom:.5rem; }
  .category-list { max-height:18rem; overflow:auto; }
  .category-option { position:relative; display:flex; align-items:center; gap:.8rem; min-height:4.4rem; margin:0; padding:.3rem 0; color:#171717; font:400 1.3rem var(--font-ui); letter-spacing:normal; cursor:pointer; }
  input[type=checkbox] { position:absolute; width:.1rem; height:.1rem; padding:0; margin:-.1rem; overflow:hidden; clip-path:inset(50%); white-space:nowrap; }
  .check-box { position:relative; box-sizing:border-box; flex:none; width:1.7rem; height:1.7rem; border:.1rem solid #8c96a5; border-radius:.3rem; background:#fff; }
  .check-box::after { content:''; position:absolute; inset:0; background:#fff; mask:url('../assets/icons/check.svg') center / 1.3rem 1.3rem no-repeat; opacity:0; transform:scale(0); }
  input:checked + .check-box { border-color:#4149bf; background:#4149bf; }
  input:checked + .check-box::after { opacity:1; transform:scale(1); }
  input:focus-visible + .check-box { outline:.2rem solid #3026ed; outline-offset:.2rem; }
  @media (prefers-reduced-motion:no-preference) { .check-box { transition:background .1s ease; } .check-box::after { transition:transform .2s ease, opacity .2s ease; } input:checked + .check-box { animation:jelly .6s ease; } }
  @keyframes jelly { 30% { transform:scale(1.25,.75); } 40% { transform:scale(.75,1.25); } 50% { transform:scale(1.15,.85); } 65% { transform:scale(.95,1.05); } 75% { transform:scale(1.05,.95); } }
  @media (forced-colors:active) { .check-box { border-color:CanvasText; } input:checked + .check-box { background:Highlight; border-color:Highlight; } input:checked + .check-box::after { background:HighlightText; } }
  .empty-categories { margin:.8rem 0 0; color:#626b76; line-height:1.4; }
  .active-dot { width:.7rem; height:.7rem; border-radius:50%; background:#3026ed; }
</style>
