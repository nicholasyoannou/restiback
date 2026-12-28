<script lang="ts">
  import { onMount } from "svelte";
  import { API, app, act, refresh, say } from "../lib/app.svelte";
  let { changeStorage }: { changeStorage: () => void } = $props();
  // svelte-ignore state_referenced_locally
  let s = $state($state.snapshot(app.data!.settings));
  let tray = $state(false);
  let limit = $state(Math.round((s.uploadLimitKB / 1000) * 10) / 10);
  onMount(async () => { tray = await API.Autostart(); });
  const save = () => act(() => API.SaveSettings({ ...$state.snapshot(s), uploadLimitKB: Math.round((limit || 0) * 1000) }), "Saved");
</script>

<div class="stack" style="gap: 18px; max-width: 680px">
  <h1>Settings</h1>
  <section class="card stack">
    <h2>Storage</h2>
    <p class="sel">{app.data?.storage?.name}<br /><span class="soft small">{app.data?.storage?.address}</span></p>
    <div class="row"><button onclick={changeStorage}>Use another storage</button><button onclick={() => act(() => API.RecoverySheet())}>Print a recovery sheet</button></div>
    <p class="soft small">The recovery sheet explains how to get everything back if this PC is lost. Keep it on paper with your backup password.</p>
  </section>
  <section class="card stack">
    <h2>This PC</h2>
    <label class="check"><input type="checkbox" bind:checked={tray} onchange={() => act(() => API.SetAutostart(tray))} /><span>Show the tray icon when Windows starts<br /><span class="soft small">Scheduled backups run either way.</span></span></label>
    <label class="check"><input type="checkbox" bind:checked={s.onlyOnPower} onchange={save} /><span>Only back up while plugged in</span></label>
    <label class="field"><span>Upload limit in MB per second</span><input type="number" min="0" step="0.5" bind:value={limit} onchange={save} /><small>0 means no limit.</small></label>
  </section>
  <section class="card stack">
    <h2>Warnings</h2>
    <label class="field"><span>Warn me when a folder has had no backup for this many days</span><input type="number" min="0" bind:value={s.staleDays} onchange={save} /></label>
    <label class="field"><span>Also send warnings to</span><input bind:value={s.alertURL} onchange={save} placeholder="https://discord.com/api/webhooks/..." /><small>A Discord webhook, or a Healthchecks.io address that emails you when backups stop.</small></label>
    <button style="align-self: flex-start" onclick={() => act(() => API.TestAlert(), "Sent")}>Show a test notification</button>
  </section>
  <section class="card stack">
    <h2>Updates</h2>
    {#if app.data?.canUpdate}
      <label class="check"><input type="checkbox" bind:checked={s.checkUpdates} onchange={save} /><span>Tell me when there is a new version<br /><span class="soft small">Asks GitHub once a day. Nothing is downloaded or installed until you click Update now.</span></span></label>
      <button style="align-self: flex-start" onclick={async () => { if (await act(() => API.CheckForUpdate())) { await refresh(); if (!app.data?.update) say("You have the newest version"); } }}>Check now</button>
    {:else}<p class="soft">This copy was built by hand, so it does not look for updates.</p>{/if}
  </section>
  <details class="card"><summary><b>Advanced</b></summary>
    <div class="stack" style="margin-top: 14px">
      <p class="soft small">How many versions to keep of folders that are not kept forever.</p>
      <div class="row"><label class="field grow"><span>Daily</span><input type="number" min="1" bind:value={s.keepDaily} onchange={save} /></label>
        <label class="field grow"><span>Weekly</span><input type="number" min="1" bind:value={s.keepWeekly} onchange={save} /></label>
        <label class="field grow"><span>Monthly</span><input type="number" min="1" bind:value={s.keepMonthly} onchange={save} /></label></div>
      <label class="field"><span>Cache folder</span><div class="row"><input bind:value={s.cacheDir} onchange={save} placeholder="Restic's own choice" />
          <button onclick={() => act(async () => { const p = await API.PickFolder("Choose a cache folder"); if (p) { s.cacheDir = p; await save(); } })}>Choose</button></div><small>Speeds up backups. Move it to another disk if space on this one is short.</small></label>
      <label class="field"><span>Space a cloud drive may use on this PC, in GB</span><input type="number" min="1" bind:value={s.driveCacheGB} onchange={save} /></label>
    </div></details>
  <p class="soft small">Restiback {app.data?.version}. Your backups are normal restic backups, so restic can open them without Restiback.</p>
</div>

<style>summary { cursor: pointer; }</style>
