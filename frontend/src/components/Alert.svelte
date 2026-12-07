<script lang="ts">
  import Icon from './Icon.svelte';
  let { message, onclose, title, variant = 'error' }: { message: string; onclose: () => void; title?: string; variant?: 'error' | 'success' } = $props();
</script>
<div class="notice" class:success={variant === 'success'} role={variant === 'success' ? 'status' : 'alert'}>
  <span class="notice-icon"><Icon name={variant === 'success' ? 'check-circle' : 'warning-circle'} /></span>
  <div class="notice-content"><strong>{title ?? (variant === 'success' ? 'Success' : 'Something went wrong')}</strong><p>{message}</p></div>
  <button type="button" class="notice-close" aria-label="Dismiss alert" onclick={onclose}><Icon name="x" /></button>
</div>
<style>
  .notice { display:flex; align-items:flex-start; gap:1rem; margin:0; padding:1.5rem; border:.1rem solid #e3a5a5; border-radius:.4rem; background:#fff1f0; color:#611b1b; box-shadow:0 .4rem 1.8rem rgb(0 0 0 / 18%); font:400 1.4rem var(--font-ui); line-height:1.45; }
  .notice.success { border-color:#a3d3b0; background:#edf9f0; color:#174a29; }
  .success .notice-icon { color:#287a46; }
  .notice-icon { display:flex; flex:none; color:#b4232b; font-size:1.8rem; }
  .notice-content { flex:1; min-width:0; overflow-wrap:anywhere; }
  .notice-content strong { display:block; font-weight:600; }
  .notice-content p { margin:.3rem 0 0; }
  .notice-close { display:flex; align-items:center; justify-content:center; flex:none; width:2.4rem; height:2.4rem; margin:-.3rem -.3rem 0 0; padding:0; border:0; background:transparent; color:#444; font-size:1.5rem; }
  .notice-close:focus-visible { outline:.2rem solid #3026ed; outline-offset:.1rem; }
</style>
