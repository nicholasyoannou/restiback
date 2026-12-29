<script lang="ts">
  import { X } from "@lucide/svelte";
  import Modal from "../lib/Modal.svelte";
  import { API, app, act, say, type Folder } from "../lib/app.svelte";
  import { weekdays } from "../lib/format";
  // start fills in a new folder.
  let { folder, start, onclose, intro = "" }: { folder?: Folder; start?: Folder; onclose: () => void; intro?: string } = $props();

  // svelte-ignore state_referenced_locally
  let f = $state<Folder>(folder || start ? $state.snapshot(folder ?? start) as Folder
    : { id: "", name: "", path: "", schedule: { every: "daily", at: "12:00", weekday: 0 }, keepForever: false, skipRebuildable: true, skip: [] });
  let skip = $state<string[]>([...(f.skip ?? [])]);
  let entry = $state("");
  let backUp = $state(true);
  let list = $state(false);
  let sure = $state(false);
  // svelte-ignore state_referenced_locally
  const wasForever = folder?.keepForever ?? false;
  const dropsForever = $derived(wasForever && !f.keepForever);

  const pick = () => act(async () => { f.path = (await API.PickFolder("Choose a folder to back up")) || f.path; });
  const pickSkip = () => act(async () => {
    const p = await API.PickFolder("Choose a folder to leave out");
    if (!p) return;
    if (!p.toLowerCase().startsWith(f.path.toLowerCase())) return say("Choose a folder inside the one being backed up.", true);
    if (!skip.includes(p)) skip.push(p);
  });
  function add() {
    const s = entry.trim();
    if (s && !skip.includes(s)) skip.push(s);
    entry = "";
  }
  async function save() {
    add();
    if (dropsForever && !sure) return say("Tick the box to confirm that old versions may expire.", true);
    const ok = await act(async () => {
      const id = await API.SaveFolder({ ...$state.snapshot(f), skip: $state.snapshot(skip) } as Folder);
      if (!folder && backUp) await API.BackupNow(id);
    });
    if (ok) onclose();
  }
</script>

<Modal title={folder ? `Change ${folder.name}` : "Back up a folder"} {onclose}>
  {#snippet children()}
    {#if intro}<p class="soft">{intro}</p>{/if}
    <label class="field"><span>Folder</span>
      {#if folder}<span class="soft sel" style="font-weight: 400">{f.path}</span>
      {:else}<div class="row"><input bind:value={f.path} placeholder="C:\Users\You\Documents" /><button type="button" onclick={pick}>Choose</button></div>{/if}</label>
    <div class="row" style="align-items: flex-end">
      <label class="field grow"><span>When</span><select bind:value={f.schedule.every}>
          <option value="hourly">Every hour</option><option value="daily">Every day</option><option value="weekly">Every week</option><option value="manual">Only when I start it</option></select></label>
      {#if f.schedule.every === "weekly"}<label class="field grow"><span>Day</span><select bind:value={f.schedule.weekday}>{#each weekdays as d, i}<option value={i}>{d}</option>{/each}</select></label>{/if}
      {#if f.schedule.every === "daily" || f.schedule.every === "weekly"}<label class="field" style="width: 120px"><span>Time</span><input type="time" bind:value={f.schedule.at} required /></label>{/if}
    </div>
    <label class="check"><input type="checkbox" bind:checked={f.keepForever} /><span><b>Keep forever</b><br /><span class="soft small">Nothing from this folder ever expires, even after you delete it here. Uses more storage over time.</span></span></label>
    {#if dropsForever}<div class="note warn"><label class="check"><input type="checkbox" bind:checked={sure} /><span>Old versions of this folder may now expire, including things you already deleted from this PC. Offloaded projects are not affected.</span></label></div>{/if}
    <div class="stack" style="gap: 8px">
      <b>Leave out</b>
      <label class="check"><input type="checkbox" bind:checked={f.skipRebuildable} /><span>Things that can be downloaded or built again<br />
          <span class="soft small">Such as node_modules and Rust build folders. <button type="button" class="link" onclick={(e) => { e.preventDefault(); list = !list; }}>{list ? "Hide list" : "Show list"}</button></span></span></label>
      {#if list}<p class="soft small sel">{(app.data?.rebuildable ?? []).join(", ")}, and folders that mark themselves as caches</p>{/if}
      {#each skip as s, i (s)}
        <div class="row skip"><span class="grow cut sel" title={s}>{s}</span><button type="button" class="plain" aria-label="Remove {s}" onclick={() => skip.splice(i, 1)}><X size={15} /></button></div>
      {/each}
      <div class="row"><input bind:value={entry} placeholder="Name or pattern, such as videos or *.iso" onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); add(); } }} />
        <button type="button" onclick={add}>Add</button><button type="button" onclick={pickSkip} disabled={!f.path}>Choose folder</button></div>
    </div>
    {#if !folder}<label class="check"><input type="checkbox" bind:checked={backUp} /><span>Start the first backup now</span></label>{/if}
  {/snippet}
  {#snippet actions()}
    <button type="button" onclick={onclose}>{intro && !start ? "Skip for now" : "Cancel"}</button>
    <button type="button" class="main" disabled={!f.path} onclick={save}>{folder ? "Save" : "Add folder"}</button>
  {/snippet}
</Modal>

<style>
  .skip { background: var(--bg); border-radius: 8px; padding: 2px 4px 2px 12px; }
  .link { all: unset; color: var(--accent); cursor: pointer; text-decoration: underline; }
</style>
