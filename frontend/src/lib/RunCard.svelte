<script lang="ts">
  import { API, act, type Run } from "./app.svelte";
  import { bytes, count, duration, what } from "./format";
  let { run }: { run: Run } = $props();
  const p = $derived(run.progress);
  let stopping = $state(false);
  const lastStep = $derived(run.phase === "Removing from this PC");
</script>

<div class="card" style="border-color: var(--accent)">
  <div class="row">
    <div class="grow">
      <h2>{what(run)}</h2>
      <p class="soft small">{run.status === "waiting" ? "Waiting for another job to finish" : (run.phase || "Starting") + (p.counting ? ", still counting how much there is" : "")}</p>
    </div>
    {#if p.percent > 0}<strong>{Math.floor(p.percent * 100)}%</strong>{/if}
    <button disabled={stopping || lastStep} onclick={() => { stopping = true; act(() => API.Cancel(run.id)); }}>{stopping ? "Stopping" : "Stop"}</button>
  </div>
  <div class={["bar", { looking: p.counting }]} style="margin: 10px 0 8px" role="progressbar" aria-valuenow={p.counting ? undefined : Math.floor(p.percent * 100)} aria-label="Progress"><i style="width: {p.percent * 100}%"></i></div>
  <div class="row small soft">
    <span class="grow cut" title={p.current}>{p.current}</span>
    {#if p.filesTotal > 0}<span>{p.filesDone.toLocaleString()} of {p.counting ? "at least " : ""}{count(p.filesTotal, "file")}</span>{/if}
    {#if p.bytesTotal > 0}<span>{bytes(p.bytesDone)} of {p.counting ? "at least " : ""}{bytes(p.bytesTotal)}</span>{/if}
  </div>
  <div class="row small soft">
    <span class="grow">{#if p.secondsLeft > 0}About {duration(p.secondsLeft)} left{/if}</span>
    {#if p.filesPerSec > 0}<span>{count(p.filesPerSec, "file")} per second</span>{/if}
    {#if p.bytesPerSec > 0}<span>{bytes(p.bytesPerSec)} per second</span>{/if}
    {#if run.problemCount}<span style="color: var(--warn)">{run.problemCount} skipped</span>{/if}
  </div>
</div>

<style>
  .looking > i { width: 25% !important; animation: look 1.6s ease-in-out infinite alternate; }
  @keyframes look { to { transform: translateX(300%); } }
  @media (prefers-reduced-motion: reduce) { .looking > i { animation: none; } }
</style>
