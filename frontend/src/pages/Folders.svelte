<script lang="ts">
  import { FolderPlus, Infinity as Forever } from "@lucide/svelte";
  import { API, app, act, go, type FolderView } from "../lib/app.svelte";
  import { bytes, count, when, schedule, status } from "../lib/format";
  import Modal from "../lib/Modal.svelte";
  import FolderEditor from "./FolderEditor.svelte";
  const folders = $derived(app.data?.folders ?? []);
  let editing = $state<FolderView | "new" | null>(null);
  let removing = $state<FolderView | null>(null);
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
{#if removing}
  {@const f = removing}
  <Modal title="Stop backing up {f.name}?" onclose={() => (removing = null)}>
    {#snippet children()}<p>The folder on this PC and the versions already saved are not deleted. To see them again later, add the same folder.</p>{/snippet}
    {#snippet actions()}<button onclick={() => (removing = null)}>Cancel</button><button class="danger" onclick={async () => { if (await act(() => API.RemoveFolder(f.id))) removing = null; }}>Stop backing up</button>{/snippet}
  </Modal>
{/if}

<style>.facts { display: grid; grid-template-columns: 130px minmax(0, 1fr); gap: 4px 12px; }</style>
