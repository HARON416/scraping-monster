<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Icon from './Icon.svelte';
  type Presence = 'all' | 'yes' | 'no';
  let { value = $bindable(), label, onchange }: { value: Presence; label: string; onchange: () => void } = $props();
  const options: { value: Presence; label: string }[] = [{ value:'all', label:'All' }, { value:'yes', label:'Yes' }, { value:'no', label:'No' }];
  let open = $state(false);
  let root: HTMLDivElement;
  let trigger: HTMLButtonElement;
  let list = $state<HTMLDivElement>();
  let active = $state(0);
  const listId = $props.id();
  let menuTop = $state(0), menuLeft = $state(0), menuWidth = $state(0), menuMaxHeight = $state(0);
  onMount(() => {
    const onScroll = (event: Event) => { if (open && !list?.contains(event.target as Node)) open = false; };
    window.addEventListener('scroll', onScroll, true);
    return () => window.removeEventListener('scroll', onScroll, true);
  });
  async function show() {
    active = Math.max(0, options.findIndex(option => option.value === value));
    const rect = trigger.getBoundingClientRect();
    const rootSize = parseFloat(getComputedStyle(document.documentElement).fontSize);
    const gap = 4, margin = 8;
    const below = Math.max(0, window.innerHeight - rect.bottom - gap - margin);
    const above = Math.max(0, rect.top - gap - margin);
    const desired = 13 * rootSize;
    const upwards = below < desired && above > below;
    const available = upwards ? above : below;
    const height = Math.min(desired, available);
    menuTop = (upwards ? rect.top - gap - height : rect.bottom + gap) / rootSize;
    menuWidth = Math.min(rect.width, window.innerWidth - margin * 2) / rootSize;
    menuLeft = Math.max(margin, Math.min(rect.left, window.innerWidth - margin - menuWidth * rootSize)) / rootSize;
    menuMaxHeight = height / rootSize;
    open = true;
    await tick();
    if (typeof list?.showPopover === 'function') list.showPopover();
    list?.querySelectorAll<HTMLButtonElement>('button')[active]?.focus();
  }
  function choose(next: Presence) { value = next; open = false; onchange(); trigger.focus(); }
  async function navigate(event: KeyboardEvent) {
    if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); open = false; trigger.focus(); return; }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
    event.preventDefault(); event.stopPropagation();
    active = event.key === 'Home' ? 0 : event.key === 'End' ? options.length - 1 : (active + (event.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length;
    await tick(); list?.querySelectorAll<HTMLButtonElement>('button')[active]?.focus();
  }
</script>
<svelte:window onresize={() => open = false} onpointerdown={(event) => { if (open && !root?.contains(event.target as Node)) open = false; }} />
<div class="presence-select" bind:this={root}>
  <button type="button" class="trigger" bind:this={trigger} aria-label={label} aria-haspopup="listbox" aria-expanded={open} aria-controls={open ? listId : undefined} onclick={() => open ? open = false : show()} onkeydown={(event) => { if (!open && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) { event.preventDefault(); void show(); } }}>
    <span>{options.find(option => option.value === value)?.label}</span><Icon name="caret-down" />
  </button>
  {#if open}
    <div id={listId} class="options" role="listbox" aria-label={label} tabindex="-1" bind:this={list} onkeydown={navigate} {...({ popover: 'manual' } as any)} style={`top:${menuTop}rem; left:${menuLeft}rem; width:${menuWidth}rem; max-height:${menuMaxHeight}rem`}>
      {#each options as option, index}
        <button type="button" role="option" aria-selected={value === option.value} tabindex={index === active ? 0 : -1} onclick={() => choose(option.value)} onfocus={() => active = index}>{option.label}</button>
      {/each}
    </div>
  {/if}
</div>
<style>
  .presence-select { position:relative; }
  .trigger { display:flex; align-items:center; justify-content:space-between; width:100%; min-height:4rem; padding:.7rem 1rem; border:.1rem solid #767676; border-radius:.1rem; background:#fff; color:#171717; text-align:left; font:600 1.3rem var(--font-ui); cursor:pointer; }
  .trigger:focus-visible, .trigger[aria-expanded='true'] { outline:.2rem solid #3026ed; outline-offset:.1rem; }
  .options { position:fixed; inset:auto; z-index:60; box-sizing:border-box; overflow:auto; margin:0; padding:.4rem 0; border:.1rem solid #d8dce3; background:#fff; box-shadow:0 .3rem 1rem rgb(0 0 0 / 12%); }
  .options button { display:block; width:100%; min-height:4rem; padding:.9rem 1.3rem; border:0; background:#fff; color:#171717; text-align:left; font:600 1.3rem var(--font-ui); cursor:pointer; }
  .options button:hover, .options button:focus-visible { background:#edf1f7; outline:.2rem solid #3026ed; outline-offset:-.2rem; }
  .options button[aria-selected='true'] { border-inline-start:.3rem solid #3026ed; }
</style>
