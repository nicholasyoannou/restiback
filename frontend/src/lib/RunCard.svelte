<script lang="ts">
  import { API, act, type Run } from "./app.svelte";
  import { bytes, duration, what } from "./format";
  let { run }: { run: Run } = $props();
  const p = $derived(run.progress);
  let stopping = $state(false);
  const lastStep = $derived(run.phase === "Removing from this PC");
</script>

<div class="card" style="border-color: var(--accent)">
  <div class="row">
    <div class="grow">
      <h2>{what(run)}</h2>
      <p class="soft small">{run.status === "waiting" ? "Waiting for another job to finish" : (run.phase || "Starting") + (p.counting ? ", still counting your files" : "")}</p>
    </div>
    {#if p.percent > 0}<strong>{Math.floor(p.percent * 100)}%</strong>{/if}
    <button disabled={stopping || lastStep} onclick={() => { stopping = true; act(() => API.Cancel(run.id)); }}>{stopping ? "Stopping" : "Stop"}</button>
  </div>
  <div class="bar" style="margin: 10px 0 8px" role="progressbar" aria-valuenow={Math.floor(p.percent * 100)} aria-label="Progress"><i style="width: {p.percent * 100}%"></i></div>
  <div class="row small soft">
    <span class="grow cut" title={p.current}>{p.current}</span>
    {#if p.bytesPerSec > 0}<span>{bytes(p.bytesDone)}{p.counting ? " so far" : p.bytesTotal ? ` of ${bytes(p.bytesTotal)}` : ""}, {bytes(p.bytesPerSec)}/s</span>{/if}
    {#if p.secondsLeft > 0}<span>about {duration(p.secondsLeft)} left</span>{/if}
    {#if run.problemCount}<span style="color: var(--warn)">{run.problemCount} skipped</span>{/if}
  </div>
</div>
