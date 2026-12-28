<script lang="ts">
  import { File, HardDriveUpload, Gauge, Clock, FolderOpen, TriangleAlert, Square, LoaderCircle } from "@lucide/svelte";
  import { API, app, act, type Run } from "./app.svelte";
  import { bytes, duration, what } from "./format";
  let { run }: { run: Run } = $props();
  const p = $derived(run.progress);
  let stopping = $state(false);
  const lastStep = $derived(run.phase === "Removing from this PC");
  const waiting = $derived(run.status === "waiting");
  const plus = $derived(p.counting ? "+" : "");

  // The project being worked on and the file in it, instead of a long path.
  const place = $derived.by(() => {
    const root = run.job.path && !run.job.snapshot ? run.job.path : (app.data?.folders?.find((f) => f.id === run.folderID)?.path ?? "");
    const inside = root && p.current.toLowerCase().startsWith(root.toLowerCase() + "\\") ? p.current.slice(root.length + 1) : p.current;
    const parts = inside.split("\\");
    return { project: parts.length > 1 ? parts[0] : "", file: parts.at(-1) ?? "" };
  });
</script>

<div class="card run">
  <div class="row">
    <div class="grow">
      <h2>{what(run)}</h2>
      <p class="soft small">{waiting ? "Waiting for another job to finish" : p.counting ? "Saving while counting your files" : run.phase || "Starting"}</p>
    </div>
    {#if !waiting && !p.counting && p.percent > 0}<strong class="percent">{Math.floor(p.percent * 100)}%</strong>{/if}
    <button disabled={stopping || lastStep} onclick={() => { stopping = true; act(() => API.Cancel(run.id)); }}>
      {#if stopping}<LoaderCircle size={14} class="spin" /> Stopping{:else}<Square size={13} /> Stop{/if}
    </button>
  </div>

  <div class={["bar", { looking: p.counting || (!waiting && p.percent === 0) }]} role="progressbar" aria-label="Progress" aria-valuenow={p.counting ? undefined : Math.floor(p.percent * 100)}><i style="width: {p.percent * 100}%"></i></div>

  {#if p.filesTotal > 0 || p.bytesTotal > 0}
    <dl>
      {#if p.filesTotal > 0}
        <div title="Files saved so far"><File size={18} /><dt>Files</dt><dd>{p.filesDone.toLocaleString()} <span>of {p.filesTotal.toLocaleString()}{plus}</span></dd></div>
      {/if}
      {#if p.bytesTotal > 0}
        <div title="Data saved so far"><HardDriveUpload size={18} /><dt>Size</dt><dd>{bytes(p.bytesDone)} <span>of {bytes(p.bytesTotal)}{plus}</span></dd></div>
      {/if}
      <div title="Average of the last two minutes"><Gauge size={18} /><dt>Speed</dt><dd>{bytes(p.bytesPerSec)}/s {#if p.filesPerSec > 0}<span>{p.filesPerSec.toLocaleString()} files/s</span>{/if}</dd></div>
      <div title="An estimate that gets better over time"><Clock size={18} /><dt>Time left</dt><dd>{#if p.secondsLeft > 0}About {duration(p.secondsLeft)}{:else}<span>{p.counting ? "Known after counting" : "Working it out"}</span>{/if}</dd></div>
    </dl>
  {/if}

  {#if place.file || run.problemCount}
    <div class="row small now">
      {#if place.file}
        <FolderOpen size={15} />
        <span class="grow cut sel" title={p.current}>{#if place.project}<b>{place.project}</b>{/if} <span class="soft">{place.file}</span></span>
      {:else}<span class="grow"></span>{/if}
      {#if run.problemCount}<span class="pill warn"><TriangleAlert size={12} style="vertical-align: -1px" /> {run.problemCount.toLocaleString()} skipped</span>{/if}
    </div>
  {/if}
</div>

<style>
  .run { border-color: var(--accent); padding: 20px 22px; display: flex; flex-direction: column; gap: 16px; }
  .percent { font-size: 22px; font-weight: 600; font-variant-numeric: tabular-nums; margin-right: 6px; }
  .bar { height: 8px; border-radius: 4px; }
  dl { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 14px 20px; margin: 0; }
  dl > div { display: grid; grid-template-columns: 34px minmax(0, 1fr); column-gap: 10px; align-items: center; }
  dl > div > :global(svg) { grid-row: 1 / 3; box-sizing: content-box; padding: 8px; border-radius: 9px; background: var(--accent-soft); color: var(--accent); }
  dt { font-size: 12px; color: var(--soft); line-height: 1.3; }
  dd { margin: 0; font-weight: 600; font-variant-numeric: tabular-nums; line-height: 1.35; }
  dd span { font-weight: 400; color: var(--soft); font-size: 12.5px; }
  .now { border-top: 1px solid var(--line); padding-top: 13px; color: var(--soft); }
  .now b { color: var(--text); font-weight: 600; margin-right: 8px; }
  .looking > i { width: 25% !important; animation: look 1.6s ease-in-out infinite alternate; }
  @keyframes look { to { transform: translateX(300%); } }
  @media (prefers-reduced-motion: reduce) { .looking > i { animation: none; } }
</style>
