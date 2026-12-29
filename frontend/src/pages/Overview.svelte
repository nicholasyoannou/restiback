<script lang="ts">
  import { CloudUpload, ShieldCheck, TriangleAlert, FolderPlus, RefreshCw } from "@lucide/svelte";
  import { API, app, act, go } from "../lib/app.svelte";
  import { bytes, when, schedule, status, what, outcome } from "../lib/format";
  import Runs from "../lib/Runs.svelte";
  import FolderEditor from "./FolderEditor.svelte";

  const d = $derived(app.data!);
  const folders = $derived(d.folders ?? []);
  const active = $derived(d.active ?? []);
  let adding = $state(false);
  const bad = $derived(folders.filter((f) => f.missing || f.last?.status === "failed"));
  const linked = $derived(folders.some((f) => f.linked?.length));
  const last = $derived(folders.map((f) => f.lastGood).filter((t) => t).sort().at(-1));
  // The very first backup can take hours. That is normal, so it should not look like a warning.
  const starting = $derived(!last && !bad.length && active.some((r) => r.kind === "backup"));
  const title = $derived(
    starting ? "Your first backup is running"
    : !folders.length ? "Nothing is backed up yet"
    : bad.length ? `${bad.map((f) => f.name).join(", ")} ${bad.length === 1 ? "needs" : "need"} attention`
    : !last ? "The first backup has not finished yet"
    : folders.some((f) => !f.lastGood) ? "Some folders have no backup yet"
    : linked ? "Backed up, except some linked folders"
    : "Everything is backed up");
  const allGood = $derived(folders.length > 0 && !bad.length && !linked && folders.every((f) => f.lastGood));
  const all = () => act(async () => { for (const f of folders) await API.BackupNow(f.id); });
</script>

<div class="stack" style="gap: 20px">
  <div class="row">
    {#if starting}<CloudUpload size={34} color="var(--accent)" />{:else if allGood}<ShieldCheck size={34} color="var(--good)" />{:else}<TriangleAlert size={34} color="var(--warn)" />{/if}
    <div class="grow">
      <h1>{title}</h1>
      {#if starting}<p class="soft">This can take many hours. You can close this window, but keep the PC on.</p>
      {:else}<p class="soft">Last backup {when(last)}.{#if d.lastRestoreTest}{" "}Last restore test passed {when(d.lastRestoreTest)}.{/if}</p>{/if}
    </div>
    {#if starting}{:else if folders.length}<button class="main" onclick={all}><RefreshCw size={16} /> Back up now</button>
    {:else}<button class="main" onclick={() => (adding = true)}><FolderPlus size={16} /> Add a folder</button>{/if}
  </div>

  <Runs runs={active} />

  {#if folders.length}
    <section class="stack" style="gap: 8px">
      <h2>Folders</h2>
      <div class="list">
        {#each folders as f (f.id)}
          {@const s = f.last ? status(f.last) : { text: "No backup yet", tone: "" }}
          <div class="row">
            <div class="grow"><b>{f.name}</b><p class="soft small cut">{schedule(f)}{f.keepForever ? ", kept forever" : ""}</p></div>
            <span class="soft small">{f.last?.result.bytesTotal ? bytes(f.last.result.bytesTotal) : ""}</span>
            {#if f.linked?.length}<button class="small" onclick={() => go("folders")}>See linked folders</button>{/if}
            <span class="pill {f.missing ? 'bad' : s.tone}">{f.missing ? "Folder not found" : s.text}</span>
          </div>
        {/each}
      </div>
    </section>
  {/if}

  {#if d.storageTotal > 0}
    <section class="card">
      <div class="row"><h2 class="grow">{d.storage?.name}</h2><span class="soft small">{bytes(d.storageFree)} free of {bytes(d.storageTotal)}</span></div>
      <div class="bar" style="margin-top: 10px"><i style="width: {(1 - d.storageFree / d.storageTotal) * 100}%"></i></div>
    </section>
  {/if}

  {#if d.recent?.length}
    <section class="stack" style="gap: 8px">
      <div class="row"><h2 class="grow">Recent activity</h2><button class="plain small" onclick={() => go("activity")}>See all</button></div>
      <div class="list">
        {#each d.recent.slice(0, 5) as r (r.id)}
          {@const s = status(r)}
          <div class="row"><div class="grow"><b>{what(r)}</b><p class="soft small cut" title={outcome(r)}>{when(r.started)}. {outcome(r)}</p></div><span class="pill {s.tone}">{s.text}</span></div>
        {/each}
      </div>
    </section>
  {/if}
</div>
{#if adding}<FolderEditor onclose={() => (adding = false)} />{/if}
