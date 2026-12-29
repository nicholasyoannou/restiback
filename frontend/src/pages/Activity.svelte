<script lang="ts">
  import { API, app, act } from "../lib/app.svelte";
  import { bytes, count, duration, when, status, what, outcome } from "../lib/format";
  import RunCard from "../lib/RunCard.svelte";
  const recent = $derived(app.data?.recent ?? []);
</script>

<div class="stack" style="gap: 18px">
  <div class="row"><div class="grow"><h1>Activity</h1><p class="soft">Everything Restiback has done, newest first.</p></div>
    <button onclick={() => act(() => API.TestRestore(), "Restore test started")}>Test a restore now</button></div>
  {#each app.data?.active ?? [] as run (run.id)}<RunCard {run} />{/each}
  <div class="list">
    {#each recent as r (r.id)}
      {@const s = status(r)}
      <details>
        <summary class="row"><div class="grow"><b>{what(r)}</b><p class="soft small cut">{when(r.started)}. {outcome(r)}</p></div><span class="pill {s.tone}">{s.text}</span></summary>
        <div class="more small sel stack" style="gap: 8px">
          <p>Took {duration(r.finished ? (new Date(r.finished).getTime() - new Date(r.started).getTime()) / 1000 : 0)}{r.result.filesTotal ? `, ${count(r.result.filesTotal, "file")}, ${bytes(r.result.bytesTotal)} in total` : ""}</p>
          {#if r.detail && r.detail !== r.error && r.detail !== "interrupted"}<pre>{r.detail}</pre>{/if}
          {#if r.problems?.length}
            <div>{#each r.problems as p}<div class="problem"><span>{p.path}</span><span class="soft">{p.message}</span></div>{/each}</div>
            {#if r.problemCount > r.problems.length}<p class="soft">And {(r.problemCount - r.problems.length).toLocaleString()} more</p>{/if}
            {#if r.kind === "backup"}<p class="soft">Skipped files are tried again in the next backup.</p>{/if}
          {/if}
          {#if r.kind === "backup" && (r.status === "failed" || r.status === "partial")}<button style="align-self: flex-start" onclick={() => act(() => API.BackupNow(r.folderID))}>Try again</button>{/if}
        </div>
      </details>
    {:else}<div class="empty">Nothing yet.</div>{/each}
  </div>
</div>

<style>
  summary { cursor: pointer; list-style: none; }
  .more { padding: 10px 0 4px; }
  pre { margin: 0; padding: 8px 10px; background: var(--bg); border-radius: 8px; white-space: pre-wrap; overflow-wrap: anywhere; }
  .problem { display: grid; grid-template-columns: minmax(0, 1fr) 200px; gap: 12px; overflow-wrap: anywhere; padding: 2px 0; }
</style>
