<script lang="ts">
  import { ChevronDown, ChevronRight, X } from "@lucide/svelte";
  import { API, act, type Run } from "./app.svelte";
  import { count, what } from "./format";
  import RunCard from "./RunCard.svelte";
  let { runs }: { runs: Run[] } = $props();
  // What is going on now gets a card. What waits for it gets one line each, in the order it was asked for.
  const now = $derived(runs.filter((r) => r.status !== "waiting"));
  const waiting = $derived(runs.filter((r) => r.status === "waiting").sort((a, b) => a.started.localeCompare(b.started)));
  let open = $state(false);
</script>

{#each now as run (run.id)}<RunCard {run} />{/each}
{#if waiting.length}
  <div class="list">
    <div class="row">
      <button class="plain grow head" aria-expanded={open} onclick={() => (open = !open)}>
        {#if open}<ChevronDown size={16} />{:else}<ChevronRight size={16} />{/if}
        <b>{count(waiting.length, "job")} waiting</b>
        {#if !open}<span class="soft small cut">Next: {waiting.slice(0, 3).map((r) => r.name).join(", ")}</span>{/if}
      </button>
      {#if open && waiting.length > 1}<button class="small" onclick={() => act(async () => { for (const r of waiting) await API.Cancel(r.id); })}>Cancel all</button>{/if}
    </div>
    {#if open}
      {#each waiting as r (r.id)}
        <div class="row line"><span class="grow cut">{what(r)}</span><button class="plain" aria-label="Cancel {what(r)}" onclick={() => act(() => API.Cancel(r.id))}><X size={15} /></button></div>
      {/each}
    {/if}
  </div>
{/if}

<style>
  .head { justify-content: flex-start; padding: 2px 0; min-width: 0; }
  .head:hover { background: none; }
  .line { padding-block: 4px; }
</style>
