<script lang="ts">
  import caretDown from '../assets/icons/caret-down.svg?raw';
  import arrowLeft from '../assets/icons/arrow-left.svg?raw';
  import globe from '../assets/icons/globe.svg?raw';
  import magnifyingGlass from '../assets/icons/magnifying-glass.svg?raw';
  import buildings from '../assets/icons/buildings.svg?raw';
  import chatCircle from '../assets/icons/chat-circle.svg?raw';
  import envelope from '../assets/icons/envelope.svg?raw';
  import facebookLogo from '../assets/icons/facebook-logo.svg?raw';
  import columns from '../assets/icons/columns.svg?raw';
  import funnel from '../assets/icons/funnel.svg?raw';
  import downloadSimple from '../assets/icons/download-simple.svg?raw';
  import envelopeSimpleOpen from '../assets/icons/envelope-simple-open.svg?raw';
  import checkCircle from '../assets/icons/check-circle.svg?raw';
  import warningCircle from '../assets/icons/warning-circle.svg?raw';
  import x from '../assets/icons/x.svg?raw';
  import folder from '../assets/icons/folder.svg?raw';
  const icons = { 'warning-circle': warningCircle, x, 'envelope-simple-open': envelopeSimpleOpen, 'check-circle': checkCircle, 'download-simple': downloadSimple, columns, funnel, buildings, 'chat-circle': chatCircle, envelope, 'facebook-logo': facebookLogo, 'arrow-left': arrowLeft, 'caret-down': caretDown, globe, 'magnifying-glass': magnifyingGlass };
  const allIcons = { ...icons, folder };
  let { name }: { name: keyof typeof allIcons } = $props();
</script>

<span class="icon" aria-hidden="true">{@html allIcons[name]}</span>

<style>
  .icon { display: inline-flex; align-items: center; justify-content: center; width: 1em; height: 1em; flex-shrink: 0; }
  .icon :global(svg) { display: block; width: 100%; height: 100%; fill: currentColor; }
</style>
