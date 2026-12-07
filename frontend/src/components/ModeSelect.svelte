<script lang="ts">
  import { tick } from 'svelte';
  import Icon from './Icon.svelte';
  let { value = $bindable('detailed'), disabled = false }: { value?: string; disabled?: boolean } = $props();
  const options = [{value:'detailed', label:'Detailed listings'}, {value:'grid', label:'Grid search'}];
  let open = $state(false), active = $state(0);
  let root: HTMLDivElement;
  let trigger: HTMLButtonElement;
  let selected = $derived(options.find(option => option.value === value) ?? options[0]);
  async function show() { if (disabled) return; active = Math.max(0, options.findIndex(option => option.value === value)); open = true; await tick(); root?.querySelector<HTMLButtonElement>(`[data-index="${active}"]`)?.focus(); }
  function choose(index: number) { value = options[index].value; open = false; trigger?.focus(); }
  async function keydown(event: KeyboardEvent) {
    if (event.key === 'Escape') { event.preventDefault(); open = false; trigger?.focus(); }
    else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') { event.preventDefault(); active = (active + (event.key === 'ArrowDown' ? 1 : options.length - 1)) % options.length; await tick(); root?.querySelector<HTMLButtonElement>(`[data-index="${active}"]`)?.focus(); }
    else if (event.key === 'Home' || event.key === 'End') { event.preventDefault(); active = event.key === 'Home' ? 0 : options.length - 1; await tick(); root?.querySelector<HTMLButtonElement>(`[data-index="${active}"]`)?.focus(); }
    else if (event.key === 'Tab') open = false;
  }
</script>
<svelte:window onpointerdown={(event) => { if (open && !root?.contains(event.target as Node)) open = false; }} />
<div class="mode-select" bind:this={root}>
  <button id="mode" type="button" class="mode-trigger" bind:this={trigger} {disabled} aria-haspopup="listbox" aria-expanded={open} aria-controls={open ? 'mode-options' : undefined} onclick={() => open ? open = false : show()} onkeydown={(event) => { if (!open && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) { event.preventDefault(); void show(); } }}>
    <span>{selected.label}</span><span class:expanded={open} class="mode-chevron"><Icon name="caret-down" /></span>
  </button>
  {#if open}
    <div id="mode-options" class="mode-options" role="listbox" tabindex="-1" aria-label="Search mode" onkeydown={keydown}>
      {#each options as option, index}
        <button type="button" role="option" aria-selected={value === option.value} tabindex={active === index ? 0 : -1} data-index={index} onclick={() => choose(index)}>{option.label}</button>
      {/each}
    </div>
  {/if}
</div>
<style>
 .mode-select { position: relative; }
 .mode-trigger { display:flex; align-items:center; justify-content:space-between; width:100%; min-height:5rem; padding:.9rem 1.3rem; border:.1rem solid #767676; border-radius:.1rem; background:#fff; color:#171717; text-align:left; font:600 1.5rem var(--font-ui); }
 .mode-trigger:hover:not(:disabled) { border-color:#444; }
 .mode-trigger:focus-visible, .mode-trigger[aria-expanded='true'] { outline:.2rem solid #3026ed; outline-offset:.1rem; }
 .mode-chevron { display:flex; color:#555e69; font-size:1.2rem; transition:transform .15s; }
 .mode-chevron.expanded { transform:rotate(180deg); }
 .mode-options { position:absolute; inset-inline:0; top:calc(100% + .6rem); z-index:30; padding:.3rem 0; border:.1rem solid #ddd; background:#fff; box-shadow:0 .2rem .6rem rgb(0 0 0 / 12%); }
 .mode-options button { display:block; width:100%; min-height:4.2rem; padding:1rem 1.3rem; border:0; border-inline-start:.4rem solid transparent; background:#fff; color:#333; text-align:left; font:600 1.4rem var(--font-ui); }
 .mode-options button:hover, .mode-options button:focus-visible { background:#edf1f7; outline:.2rem solid #3026ed; outline-offset:-.2rem; }
 .mode-options button[aria-selected='true'] { border-inline-start-color:#43bbdf; }
</style>
