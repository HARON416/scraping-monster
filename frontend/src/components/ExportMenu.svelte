<script lang="ts">
  import { tick } from 'svelte';
  import Icon from './Icon.svelte';

  type ExportFormat = 'csv' | 'json' | 'xlsx';
  let { disabled = false, onexport }: { disabled?: boolean; onexport: (format: ExportFormat) => void | Promise<void> } = $props();
  const menuId = $props.id();
  let open = $state(false);
  let root: HTMLDivElement;
  let trigger: HTMLButtonElement;
  let menu: HTMLDivElement | undefined = $state();

  $effect(() => { if (disabled) open = false; });

  async function showMenu(focusFirst: boolean) {
    open = true;
    if (focusFirst) {
      await tick();
      menu?.querySelector<HTMLButtonElement>('button')?.focus();
    }
  }
  function choose(format: ExportFormat) {
    open = false;
    trigger?.focus();
    void onexport(format);
  }
  function handleMenuKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape') { event.preventDefault(); open = false; trigger.focus(); return; }
    if (event.key === 'Tab') { open = false; return; }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
    const items = Array.from(menu?.querySelectorAll<HTMLButtonElement>('button') ?? []);
    const current = items.indexOf(document.activeElement as HTMLButtonElement);
    const index = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1 : (current + (event.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length;
    event.preventDefault(); items[index]?.focus();
  }
</script>

<svelte:window onpointerdown={(event) => { if (open && !root?.contains(event.target as Node)) open = false; }} />
<div class="export-wrap" bind:this={root}>
  <button type="button" class="export" bind:this={trigger} {disabled} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? menuId : undefined}
    onclick={(event) => { if (open) open = false; else void showMenu(event.detail === 0); }}
    onkeydown={(event) => { if (event.key === 'ArrowDown') { event.preventDefault(); if (open) menu?.querySelector<HTMLButtonElement>('button')?.focus(); else void showMenu(true); } else if (event.key === 'Escape' && open) { event.preventDefault(); open = false; } }}><Icon name="download-simple" /> Export</button>
  {#if open}
    <div id={menuId} class="export-menu" role="menu" aria-label="Export results" tabindex="-1" bind:this={menu} onkeydown={handleMenuKeydown}>
      <button type="button" role="menuitem" tabindex="-1" onclick={() => choose('csv')}>Export CSV</button>
      <button type="button" role="menuitem" tabindex="-1" onclick={() => choose('json')}>Export JSON</button>
      <button type="button" role="menuitem" tabindex="-1" onclick={() => choose('xlsx')}>Export Excel</button>
    </div>
  {/if}
</div>
