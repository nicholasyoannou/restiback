<script lang="ts">
  import { FolderPlus, Infinity as Forever, Link, TriangleAlert } from "@lucide/svelte";
  import { API, app, act, go, type Folder, type FolderView } from "../lib/app.svelte";
  import { bytes, count, when, schedule, status } from "../lib/format";
  import Modal from "../lib/Modal.svelte";
  import FolderEditor from "./FolderEditor.svelte";
  const folders = $derived(app.data?.folders ?? []);
  let editing = $state<FolderView | "new" | null>(null);
  let removing = $state<FolderView | null>(null);
  let linked = $state<Folder | null>(null);
  const name = (path: string) => path.split("\\").filter(Boolean).at(-1) ?? path;

  // The settings of the folder with the links are the best guess. Rules with a full path are about that folder only.
  const alsoBackUp = (f: FolderView, path: string) => (linked = { id: "", name: `${name(path)} (linked from ${f.name})`, path, schedule: { ...f.schedule },
    keepForever: f.keepForever, skipRebuildable: f.skipRebuildable, skip: (f.skip ?? []).filter((s) => !s.includes(":")) });
</script>

<div class="stack" style="gap: 20px">
  <div class="row"><div class="grow"><h1>Folders</h1><p class="soft">Copied to your storage on a schedule. Your files stay on this PC.</p></div>
    <button class="main" onclick={() => (editing = "new")}><FolderPlus size={16} /> Add a folder</button></div>
  {#each folders as f (f.id)}
    {@const s = f.last ? status(f.last) : { text: "No backup yet", tone: "" }}
    <div class="card stack" style="gap: 12px">
      <div class="row">
        <div class="grow"><h2>{f.name}</h2><p class="soft small cut sel" title={f.path}>{f.path}</p></div>
        {#if f.keepForever}<span class="pill now"><Forever size={13} style="vertical-align: -2px" /> Kept forever</span>{/if}
        <span class="pill {f.missing ? 'bad' : s.tone}">{f.missing ? "Folder not found" : s.text}</span>
      </div>
      <div class="facts small">
        <span class="soft">Schedule</span><span>{schedule(f)}{f.next ? `, next ${when(f.next)}` : ""}</span>
        <span class="soft">Last good backup</span><span>{when(f.lastGood)}{f.last?.result.filesTotal ? `, ${count(f.last.result.filesTotal, "file")}, ${bytes(f.last.result.bytesTotal)}` : ""}</span>
        <span class="soft">Left out</span><span>{f.skipRebuildable ? "Rebuildable folders" : "Nothing by default"}{f.skip?.length ? ` and ${count(f.skip.length, "rule")} of your own` : ""}</span>
        {#if f.last?.status === "failed"}<span class="soft">Problem</span><span style="color: var(--bad)" class="sel">{f.last.error}</span>{/if}
      </div>
      {#if f.linked?.length}
        <div class="note warn stack" style="gap: 10px">
          <div class="row"><TriangleAlert size={18} color="var(--warn)" style="flex: none" />
            <p class="grow"><b>{f.linked.length === 1 ? "A linked folder is" : `${f.linked.length} linked folders are`} not backed up</b><br />
              <span class="small">{f.name} has links to folders somewhere else. The links are saved, but not the files behind them.</span></p></div>
          {#each f.linked as l (l.path)}
            <div class="row linked"><Link size={16} style="flex: none" />
              <div class="grow"><p class="cut sel" title={l.path}><b>{l.path}</b></p><p class="soft small cut sel" title={l.at}>{l.links === 1 ? "Linked from" : `${l.links.toLocaleString()} links, such as`} {l.at.startsWith(f.path + "\\") ? l.at.slice(f.path.length + 1) : l.at}</p></div>
              <button onclick={() => alsoBackUp(f, l.path)}>Back up too</button>
              <button class="plain" title="Stop warning about this folder" onclick={() => act(() => API.LeaveOut(f.id, l.path), "You will not be warned about this folder again")}>Leave out</button></div>
          {/each}
        </div>
      {/if}
      <div class="row">
        <button onclick={() => act(() => API.BackupNow(f.id))}>Back up now</button>
        <button onclick={() => { app.restoreFolder = f.id; go("restore"); }}>Versions</button>
        <button onclick={() => (editing = f)}>Change</button>
        <button onclick={() => act(() => API.Open(f.path))}>Open</button>
        <span class="grow"></span>
        <button class="plain danger" onclick={() => (removing = f)}>Stop backing up</button>
      </div>
    </div>
  {:else}
    <div class="card empty">Add the first folder you want to keep safe.</div>
  {/each}
</div>

{#if editing}<FolderEditor folder={editing === "new" ? undefined : editing} onclose={() => (editing = null)} />{/if}
{#if linked}<FolderEditor start={linked} intro="Everything in this folder is backed up, including files that no link leads to." onclose={() => (linked = null)} />{/if}
{#if removing}
  {@const f = removing}
  <Modal title="Stop backing up {f.name}?" onclose={() => (removing = null)}>
    {#snippet children()}<p>The folder on this PC and the versions already saved are not deleted. To see them again later, add the same folder.</p>{/snippet}
    {#snippet actions()}<button onclick={() => (removing = null)}>Cancel</button><button class="danger" onclick={async () => { if (await act(() => API.RemoveFolder(f.id))) removing = null; }}>Stop backing up</button>{/snippet}
  </Modal>
{/if}

<style>
  .facts { display: grid; grid-template-columns: 130px minmax(0, 1fr); gap: 4px 12px; }
  .linked { background: var(--card); border-radius: 8px; padding: 8px 8px 8px 12px; }
</style>
