<script lang="ts">
  import { PAGE_SIZE, pageCount } from '../pagination';

  let { page, count, singular, plural, label, onchange }: {
    page: number;
    count: number;
    singular: string;
    plural: string;
    label: string;
    onchange: (page: number) => void;
  } = $props();
  let pages = $derived(pageCount(count));
</script>

{#if count > PAGE_SIZE}
  <nav class="pagination" aria-label={label}>
    <span><span aria-live="polite">Page {page}</span> of {pages} · {count.toLocaleString()} {count === 1 ? singular : plural}</span>
    <div>
      <button type="button" disabled={page <= 1} onclick={() => onchange(page - 1)}>Previous</button>
      <button type="button" disabled={page >= pages} onclick={() => onchange(page + 1)}>Next</button>
    </div>
  </nav>
{/if}

<style>
  .pagination { display:flex; align-items:center; justify-content:space-between; gap:1rem; padding:1rem 2.2rem; border-top:.1rem solid #e2e5e9; color:#59616f; font:400 1.3rem var(--font-ui); }
  .pagination div { display:flex; gap:.6rem; }
  .pagination button { min-height:3.6rem; padding:0 1rem; border:.1rem solid #c9cfd8; border-radius:.1rem; background:#fff; color:#171717; font:600 1.3rem var(--font-ui); }
  .pagination button:focus-visible { outline:.2rem solid #3026ed; outline-offset:.2rem; }
</style>
