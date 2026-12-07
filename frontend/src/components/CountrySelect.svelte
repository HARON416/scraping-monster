<script lang="ts">
  import { tick } from 'svelte';
  import countries from '../countries.json';
  import Icon from './Icon.svelte';
  const flagURLs = import.meta.glob<string>('../assets/flags/rectangular/*.svg', { eager: true, query: '?url', import: 'default' });

  let { value = $bindable(''), disabled = false }: { value?: string; disabled?: boolean } = $props();
  let open = $state(false), query = $state(''), active = $state(-1);
  let root: HTMLDivElement;
  let trigger: HTMLButtonElement;
  let search = $state<HTMLInputElement>();
  let selected = $derived(countries.find(country => country.name === value));
  let matches = $derived(countries.filter(country => `${country.name} ${country.code}`.toLowerCase().includes(query.trim().toLowerCase())));
  const flag = (code: string) => flagURLs[`../assets/flags/rectangular/${code.toLowerCase()}.svg`];

  async function show() {
    if (disabled) return;
    query = '';
    active = -1;
    open = true;
    await tick();
    search?.focus();
  }
  function reveal() { root?.querySelector(`[data-index="${active}"]`)?.scrollIntoView({ block: 'center' }); }
  function choose(name: string) { value = name; open = false; trigger?.focus(); }
  async function keydown(event: KeyboardEvent) {
    if (event.isComposing) return;
    if (event.key === 'Escape') { event.preventDefault(); open = false; trigger?.focus(); }
    else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      active = active < 0 ? (event.key === 'ArrowDown' ? 0 : matches.length - 1) : Math.max(0, Math.min(matches.length - 1, active + (event.key === 'ArrowDown' ? 1 : -1)));
      await tick(); reveal();
    } else if (event.key === 'Enter') { event.preventDefault(); if (matches[active < 0 ? 0 : active]) choose(matches[active < 0 ? 0 : active].name); }
    else if (event.key === 'Tab') open = false;
  }
</script>

<svelte:window onpointerdown={(event) => { if (open && !root?.contains(event.target as Node)) open = false; }} />
<div class="country-select" bind:this={root}>
  <button id="country" type="button" class="trigger" bind:this={trigger} {disabled} aria-haspopup="listbox" aria-expanded={open} aria-controls="country-options" onclick={() => open ? open = false : show()} onkeydown={(event) => { if (event.key === 'ArrowDown' || event.key === 'ArrowUp') { event.preventDefault(); void show(); } }}>
    {#if selected}<img class="flag" src={flag(selected.code)} alt="" />{:else}<span class="globe"><Icon name="globe" /></span>{/if}
    <span class:placeholder={!selected}>{selected?.name || 'Select a country'}</span>
    <span class:expanded={open} class="chevron"><Icon name="caret-down" /></span>
  </button>
  {#if open}
    <div class="dropdown">
      <div class="search-row"><Icon name="magnifying-glass" /><input bind:this={search} bind:value={query} oninput={() => active = -1} onkeydown={keydown} role="combobox" aria-label="Search countries" aria-expanded="true" aria-autocomplete="list" aria-controls="country-options" aria-activedescendant={active >= 0 && matches[active] ? `country-option-${matches[active].code}` : undefined} placeholder="Search countries…" autocomplete="off" /></div>
      <div id="country-options" class="options" role="listbox" aria-label="Countries">
        {#each matches as country, index (country.code)}
          <button type="button" id={`country-option-${country.code}`} role="option" aria-selected={value === country.name} tabindex="-1" data-index={index} class:highlighted={active === index} onclick={() => choose(country.name)}>
            <img class="flag" src={flag(country.code)} alt="" /><span class="name">{country.name}</span>
          </button>
        {/each}
        {#if !matches.length}<p class="no-results">No countries found.</p>{/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .country-select { position: relative; width: 100%; }
  .trigger { display: flex; align-items: center; gap: 1.3rem; width: 100%; min-height: 5rem; padding: .9rem 1.8rem; border: .1rem solid #ddd; border-radius: .1rem; background: #fff; color: #333; text-align: left; font: inherit; font-weight: 400; box-shadow: 0 .1rem .2rem rgb(0 0 0 / 8%); }
  .trigger:hover:not(:disabled) { border-color: #aaa; }
  .trigger:focus-visible { outline: .1rem solid #3026ed; outline-offset: .2rem; }
  .trigger:disabled { opacity: .5; cursor: not-allowed; }
  .placeholder { color: #777; }
  .globe { display: flex; justify-content: center; width: 2.2rem; color: #666; font-size: 1.9rem; }
  .chevron { display: flex; margin-left: auto; color: #555; font-size: 1.2rem; transition: transform .15s; }
  .chevron.expanded { transform: rotate(180deg); }
  .flag { display: block; width: 2.4rem; height: 1.8rem; border-radius: .1rem; object-fit: cover; flex-shrink: 0; }
  .dropdown { position: absolute; top: calc(100% + 1.2rem); inset-inline: 0; z-index: 30; background: #fff; border: .1rem solid #ddd; border-radius: .1rem; box-shadow: 0 .1rem .2rem rgb(0 0 0 / 10%); overflow: hidden; }
  .search-row { display: flex; align-items: center; gap: .8rem; padding: 1rem 1.8rem; border-bottom: .1rem solid #eee; color: #999; font-size: 1.6rem; }
  .search-row input { width: 100%; min-width: 0; padding: .5rem 0; border: 0; outline: none; background: #fff; color: #171717; font: inherit; font-size: 1.5rem; font-weight: 400; }
  .search-row:focus-within { box-shadow: inset 0 -.1rem #3026ed; }
  .options { max-height: min(25.2rem, 35vh); overflow-y: auto; padding: .3rem 0; }
  .options button { display: flex; align-items: center; gap: 1.3rem; width: 100%; min-height: 4.2rem; padding: 1rem 1.8rem; border: 0; border-inline-start: .4rem solid transparent; background: #fff; color: #444; text-align: left; font: inherit; font-weight: 400; cursor: pointer; }
  .options button:hover, .options button.highlighted { background: #edf1f7; color: #171717; }
  .options button[aria-selected='true'] { border-inline-start-color: #43bbdf; color: #222; }
  .name { flex: 1; min-width: 0; }
  .no-results { padding: 1.6rem 1.8rem; color: #777; }
  .trigger { background: #fff; color: #171717; border-color: #767676; border-radius: .1rem; box-shadow: none; }
  .trigger:hover:not(:disabled) { border-color: #444; }
  .trigger:focus-visible, .trigger[aria-expanded='true'] { outline: none; border-color: #3026ed; box-shadow: 0 0 0 .2rem rgb(48 38 237 / 25%); }
  .placeholder, .globe, .chevron { color: #555e69; }
  .search-row { background: #fff; color: #555e69; }
  .search-row input { background: transparent; color: #171717; }
  .search-row input::placeholder { color: #626b76; }
  .search-row:focus-within { box-shadow: inset 0 -.2rem #3026ed; }
</style>
