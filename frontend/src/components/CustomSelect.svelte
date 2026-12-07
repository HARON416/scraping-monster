<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Icon from './Icon.svelte';

  let { id, label, options, value = $bindable(''), disabled = false, describedby, onchange }:
    { id: string; label: string; options: {value:string; label:string}[]; value?: string; disabled?: boolean; describedby?: string; onchange?: () => void } = $props();
  let nativePicker = $state(false), open = $state(false), active = $state(0);
  let root: HTMLDivElement;
  let trigger = $state<HTMLButtonElement>(undefined!);
  let list = $state<HTMLDivElement>();
  const listId = $props.id();
  let position = $state({top:0, left:0, width:0, height:0});
  let search = '', lastKeyTime = 0;
  const selected = $derived(options.find(option => option.value === value)?.label || 'Select an option');

  onMount(() => {
    nativePicker = CSS.supports('appearance', 'base-select');
    const scroll = (event: Event) => { if (open && !list?.contains(event.target as Node)) open = false; };
    window.addEventListener('scroll', scroll, true);
    return () => window.removeEventListener('scroll', scroll, true);
  });
  $effect(() => { if (disabled) open = false; });
  async function show() {
    if (disabled) return;
    trigger.focus({preventScroll:true});
    active = Math.max(0, options.findIndex(option => option.value === value));
    const rect = trigger.getBoundingClientRect();
    const unit = parseFloat(getComputedStyle(document.documentElement).fontSize);
    const gap = .4 * unit, margin = .8 * unit;
    const below = Math.max(0, innerHeight - rect.bottom - gap - margin);
    const above = Math.max(0, rect.top - gap - margin);
    const desired = Math.min(options.length * 4.2 + .8, 25.2) * unit;
    const upward = below < desired && above > below;
    const height = Math.min(desired, upward ? above : below);
    const width = Math.min(rect.width, innerWidth - margin * 2);
    position = {top:(upward ? rect.top - gap - height : rect.bottom + gap)/unit,
      left:Math.max(margin, Math.min(rect.left, innerWidth - margin - width))/unit, width:width/unit, height:height/unit};
    open = true;
    await tick();
    if (typeof list?.showPopover === 'function') list.showPopover();
    reveal();
  }
  function reveal() { list?.querySelector(`[data-index="${active}"]`)?.scrollIntoView({block:'nearest'}); }
  function choose(index: number) {
    if (!options[index]) return;
    value = options[index].value; open = false; onchange?.(); trigger?.focus();
  }
  async function keydown(event: KeyboardEvent) {
    if (disabled || event.isComposing) return;
    if (event.key === 'Tab') { open = false; return; }
    if (event.key === 'Escape' && open) { event.preventDefault(); event.stopPropagation(); open = false; return; }
    if (event.key === 'Enter' || event.key === ' ') {
      // The trigger's native button click opens it; when expanded, activation
      // accepts the active option without submitting the surrounding form.
      if (open) { event.preventDefault(); choose(active); }
      return;
    }
    if (['ArrowDown','ArrowUp','Home','End'].includes(event.key)) {
      event.preventDefault();
      if (!open) {
        await show();
        if (event.key !== 'Home' && event.key !== 'End') return;
      }
      active = event.key === 'Home' ? 0 : event.key === 'End' ? options.length-1 :
        (active + (event.key === 'ArrowDown' ? 1 : options.length-1)) % options.length;
      await tick(); reveal();
    } else if (event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
      event.preventDefault();
      if (!open) await show();
      const now = Date.now(); search = now-lastKeyTime < 700 ? search+event.key : event.key; lastKeyTime = now;
      const match = options.findIndex(option => option.label.toLocaleLowerCase().startsWith(search.toLocaleLowerCase()));
      if (match >= 0) { active = match; await tick(); reveal(); }
    }
  }
</script>

<svelte:window onresize={() => open = false}
  onpointerdown={(event) => { if (open && !root?.contains(event.target as Node)) open = false; }}
  onfocusin={(event) => { if (open && !root?.contains(event.target as Node)) open = false; }} />

<div class="custom-select" bind:this={root}>
  {#if nativePicker}
    <select {id} name={id} {disabled} bind:value aria-label={label} aria-describedby={describedby} onchange={() => onchange?.()}>
      {#each options as option}<option value={option.value}>{option.label}</option>{/each}
    </select>
    <span class="native-caret"><Icon name="caret-down" /></span>
  {:else}
    <input type="hidden" name={id} {value} {disabled} />
    <button {id} type="button" class="trigger" role="combobox" aria-label={label} {disabled} aria-describedby={describedby}
      aria-haspopup="listbox" aria-expanded={open} aria-controls={listId} aria-activedescendant={open ? `${listId}-${active}` : undefined}
      bind:this={trigger} onclick={() => open ? open = false : show()} onkeydown={keydown}>
      <span class="selected-value">{selected}</span><span class="caret" class:expanded={open}><Icon name="caret-down" /></span>
    </button>
    {#if open}
      <div id={listId} class="options" role="listbox" aria-label={label} bind:this={list} {...({popover:'manual'} as any)}
        style={`top:${position.top}rem;left:${position.left}rem;width:${position.width}rem;max-height:${position.height}rem`}>
        {#each options as option, index}
          <button type="button" role="option" id={`${listId}-${index}`} aria-selected={value === option.value} tabindex="-1"
            data-index={index} class:highlighted={active === index} onclick={() => choose(index)} onpointermove={() => active = index}>
            {option.label}
          </button>
        {/each}
      </div>
    {/if}
  {/if}
</div>

<style>
  .custom-select { position:relative; width:100%; min-width:0; }
  .trigger, select { display:flex; align-items:center; justify-content:space-between; gap:1rem; width:100%; min-width:0; min-height:4.4rem; margin:0; padding:.9rem 1.1rem; border:.1rem solid #c9cfd8; border-radius:.1rem; background:#fff; color:#171717; text-align:left; font:400 1.3rem var(--font-ui); letter-spacing:normal; cursor:pointer; }
  .selected-value { min-width:0; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .trigger:hover:not(:disabled), select:hover:not(:disabled) { border-color:#767e8a; }
  .trigger:focus-visible, select:focus-visible { outline:.2rem solid #3026ed; outline-offset:.2rem; }
  .trigger[aria-expanded='true'], select:open { border-color:#3026ed; }
  .trigger:disabled, select:disabled { opacity:1; background:#f4f5f7; color:#737d8c; cursor:not-allowed; }
  .caret, .native-caret { display:flex; color:#555e69; font-size:1.2rem; }
  .caret { transition:transform .15s ease; }
  .caret.expanded { transform:rotate(180deg); }
  .native-caret { position:absolute; inset-inline-end:1.2rem; top:50%; transform:translateY(-50%); pointer-events:none; }
  select, select::picker(select) { appearance:base-select; }
  select { padding-inline-end:3.4rem; }
  select::picker-icon { display:none; }
  select::picker(select) { margin-block:.4rem; max-height:25.2rem; padding:.4rem 0; border:.1rem solid #d8dce3; border-radius:.1rem; background:#fff; color:#171717; box-shadow:0 .3rem 1rem rgb(0 0 0 / 12%); font:400 1.3rem var(--font-ui); }
  select option { min-height:4.2rem; padding:1rem 1.3rem; cursor:pointer; }
  select option::checkmark { display:none; }
  select option:checked { background:#eff0ff; color:#24245b; font-weight:600; }
  select option:hover, select option:focus { background:#edf1f7; outline:.2rem solid #3026ed; outline-offset:-.2rem; }
  .options { position:fixed; inset:auto; z-index:60; overflow:auto; margin:0; padding:.4rem 0; border:.1rem solid #d8dce3; border-radius:.1rem; background:#fff; color:#171717; box-shadow:0 .3rem 1rem rgb(0 0 0 / 12%); }
  .options button { display:block; width:100%; min-height:4.2rem; padding:1rem 1.3rem; border:0; background:#fff; color:#171717; text-align:left; font:400 1.3rem var(--font-ui); }
  .options button[aria-selected='true'] { background:#eff0ff; color:#24245b; font-weight:600; }
  .options button.highlighted, .options button:focus-visible { background:#edf1f7; outline:.2rem solid #3026ed; outline-offset:-.2rem; }
  @media (prefers-reduced-motion:reduce) { .caret { transition:none; } }
  @media (forced-colors:active) { .options button[aria-selected='true'], select option:checked { outline:.1rem solid Highlight; outline-offset:-.2rem; } }
</style>
