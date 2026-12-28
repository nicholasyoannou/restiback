<script lang="ts">
  import type { Snippet } from "svelte";
  let { title, onclose, children, actions }: { title: string; onclose: () => void; children: Snippet; actions: Snippet } = $props();
  let box: HTMLDialogElement;
  $effect(() => box.showModal());
</script>

<dialog bind:this={box} oncancel={(e) => { e.preventDefault(); onclose(); }} aria-label={title}>
  <h2>{title}</h2>
  <div class="body stack">{@render children()}</div>
  <div class="row end">{@render actions()}</div>
</dialog>

<style>
  dialog { width: min(560px, 92vw); max-height: 88vh; padding: 0; border: 1px solid var(--line); border-radius: 14px; background: var(--card); color: var(--text); }
  dialog[open] { display: flex; flex-direction: column; }
  dialog::backdrop { background: rgb(0 0 0 / 0.5); }
  h2 { padding: 18px 22px 0; font-size: 17px; }
  .body { padding: 14px 22px; overflow-y: auto; }
  .end { justify-content: flex-end; padding: 12px 22px 18px; }
</style>
