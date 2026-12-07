<script lang="ts">
  import { tick } from 'svelte';
  import Icon from './Icon.svelte';
  import { columns as defaultColumns } from '../columns';
  let { selected = $bindable(), disabled = false, columns = defaultColumns }: { selected: string[]; disabled?: boolean; columns?: readonly (readonly [string, string])[] } = $props();
  let open = $state(false);
  $effect(() => { if (disabled) open = false; });
  let query = $state('');
  let matches = $derived(columns.filter(([key, label]) => `${label} ${key}`.toLowerCase().includes(query.trim().toLowerCase())));
  let trigger: HTMLButtonElement;
  let panel = $state<HTMLDivElement>();
  let top = $state(0), right = $state(0), maxHeight = $state(0);

  async function toggle() {
    if (open) { open = false; return; }
    const rect = trigger.getBoundingClientRect();
    const rootSize = parseFloat(getComputedStyle(document.documentElement).fontSize);
    const topPx = Math.max(8, Math.min(rect.bottom + 6, window.innerHeight - 180));
    top = topPx / rootSize;
    right = Math.max(8, window.innerWidth - rect.right) / rootSize;
    maxHeight = Math.min(44, Math.max(0, window.innerHeight - topPx - 8) / rootSize);
    query = '';
    open = true;
    await tick();
    panel?.querySelector<HTMLInputElement>('input[type=search]')?.focus();
  }
  function setColumn(key: string, checked: boolean) {
    selected = checked ? [...selected, key] : selected.filter(value => value !== key);
  }
  function outside(event: PointerEvent) {
    const target = event.target as Node;
    if (open && !trigger.contains(target) && !panel?.contains(target)) open = false;
  }
  function keydown(event: KeyboardEvent) {
    if (open && event.key === 'Escape') { event.preventDefault(); open = false; trigger.focus(); }
  }
</script>

<svelte:window onpointerdown={outside} onkeydown={keydown} onresize={() => open = false} />
<button type="button" class="results-action" bind:this={trigger} {disabled} aria-expanded={open} aria-controls={open ? 'column-picker' : undefined} onclick={toggle}><Icon name="columns" /> Columns</button>
{#if open}
  <div id="column-picker" class="column-picker" bind:this={panel} style={`top:${top}rem; right:${right}rem; max-height:${maxHeight}rem`}>
    <search class="search-row">
      <Icon name="magnifying-glass" />
      <input type="search" aria-label="Search columns" placeholder="Search columns…" bind:value={query} autocomplete="off" autocapitalize="none" spellcheck="false" />
    </search>
    <fieldset>
      <legend class="visually-hidden">Columns</legend>
      {#each matches as [key, label]}
        <label class="column-option">
          <input type="checkbox" checked={selected.includes(key)} disabled={selected.length === 1 && selected.includes(key)} onchange={(event) => setColumn(key, event.currentTarget.checked)} />
          <span class="check-box" aria-hidden="true"></span>
          <span>{label}</span>
        </label>
      {/each}
      {#if matches.length === 0}<p class="no-results">No columns found.</p>{/if}
    </fieldset>
  </div>
{/if}

<style>
  .column-picker { position:fixed; z-index:50; width:min(29rem, calc(100vw - 1.6rem)); overflow:auto; padding:.4rem 0; border:.1rem solid #d8dce3; border-radius:.1rem; background:#fff; color:#171717; box-shadow:0 .3rem 1rem rgb(0 0 0 / 12%); font:400 1.4rem var(--font-ui); }
  fieldset { padding:0; margin:0; border:0; min-width:0; }
  .search-row { position:sticky; top:-.4rem; z-index:1; display:flex; align-items:center; gap:.8rem; padding:1rem 1.3rem; border-bottom:.1rem solid #eee; background:#fff; color:#555e69; font-size:1.6rem; }
  .search-row:focus-within { box-shadow:inset 0 -.2rem #3026ed; }
  .search-row input { width:100%; min-width:0; padding:.5rem 0; border:0; outline:none; background:transparent; color:#171717; font:400 1.5rem var(--font-ui); }
  .search-row input::placeholder { color:#626b76; }
  .no-results { margin:0; padding:1.6rem 1.3rem; color:#626b76; font-size:1.3rem; }
  .column-option { position:relative; display:flex; align-items:center; gap:1rem; min-height:4.4rem; margin:0; padding:.7rem 1.3rem; color:#171717; font:600 1.3rem var(--font-ui); letter-spacing:normal; line-height:1.4; cursor:pointer; }
  .column-option:hover { background:#edf1f7; }
  input[type="checkbox"] { position:absolute; width:.1rem; height:.1rem; padding:0; margin:-.1rem; overflow:hidden; clip-path:inset(50%); white-space:nowrap; }
  .check-box { position:relative; box-sizing:border-box; flex:none; width:1.7rem; height:1.7rem; border:.1rem solid #8c96a5; border-radius:.3rem; background:#fff; }
  .check-box::after { content:''; position:absolute; inset:0; background:#fff; mask:url('../assets/icons/check.svg') center / 1.3rem 1.3rem no-repeat; opacity:0; transform:scale(0); }
  input:checked + .check-box { border-color:#4149bf; background:#4149bf; }
  input:checked + .check-box::after { opacity:1; transform:scale(1); }
  input:focus-visible + .check-box { outline:.2rem solid #3026ed; outline-offset:.2rem; }
  input:disabled + .check-box { opacity:.6; }
  .column-option:has(input:disabled) { cursor:not-allowed; }
  @media (prefers-reduced-motion:no-preference) { .check-box { transition:background .1s ease; } .check-box::after { transition:transform .2s ease, opacity .2s ease; } input:checked + .check-box { animation:jelly .6s ease; } }
  @keyframes jelly { 30% { transform:scale(1.25,.75); } 40% { transform:scale(.75,1.25); } 50% { transform:scale(1.15,.85); } 65% { transform:scale(.95,1.05); } 75% { transform:scale(1.05,.95); } }
  @media (forced-colors:active) { .check-box { border-color:CanvasText; } input:checked + .check-box { background:Highlight; border-color:Highlight; } input:checked + .check-box::after { background:HighlightText; } }
</style>
