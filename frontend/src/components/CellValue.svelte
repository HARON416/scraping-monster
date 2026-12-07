<script lang="ts">
  import { Browser } from '@wailsio/runtime';
  let { value = '', onerror = () => {} }: { value?: string; onerror?: (message: string) => void } = $props();

  function parts(text: string): { text: string; url?: string }[] {
    const result: { text: string; url?: string }[] = [];
    const pattern = /https?:\/\/[^\s"'<>\\,\[\]{}]+/gi;
    let offset = 0;
    let match: RegExpExecArray | null;
    while ((match = pattern.exec(text)) !== null) {
      const start = match.index;
      const candidate = match[0].replace(/[.,;:!?)]+$/, '');
      let url: URL;
      try { url = new URL(candidate); } catch { continue; }
      if (url.protocol !== 'http:' && url.protocol !== 'https:') continue;
      if (start > offset) result.push({ text: text.slice(offset, start) });
      result.push({ text: candidate, url: url.href });
      offset = start + candidate.length;
    }
    if (offset < text.length) result.push({ text: text.slice(offset) });
    return result;
  }
  let segments = $derived(parts(value));
  async function openURL(event: MouseEvent, url: string) {
    event.preventDefault();
    try { await Browser.OpenURL(url); }
    catch (error) { onerror(error instanceof Error ? error.message : String(error)); }
  }
</script>

<span class="cell-value" title={value || undefined}>{#each segments as segment}{#if segment.url}<a class="website-link" href={segment.url} target="_blank" rel="noopener noreferrer" onclick={(event) => openURL(event, segment.url as string)}>{segment.text}</a>{:else}{segment.text}{/if}{/each}</span>
