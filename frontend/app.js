/* TeamVault frontend: vanilla JS against the REST gateway. */
"use strict";

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

const state = {
  token: localStorage.getItem("fv_token") || "",
  user: loadStoredUser(),
  view: "files",
  fileId: null,
};

/* ---------------- API ---------------- */

function loadStoredUser() {
  try {
    return JSON.parse(localStorage.getItem("fv_user") || "null");
  } catch {
    return null;
  }
}

function showAuthError(msg) {
  const el = $("#auth-error");
  if (!el) return;
  el.textContent = msg;
  el.hidden = false;
}

async function api(path, { method = "GET", body, form } = {}) {
  const headers = {};
  if (state.token) headers.Authorization = `Bearer ${state.token}`;
  let payload;
  if (body) {
    headers["Content-Type"] = "application/json";
    payload = JSON.stringify(body);
  } else if (form) {
    payload = form;
  }
  const res = await fetch(path, { method, headers, body: payload });
  const data = await res.json().catch(() => ({}));
  const isAuthEndpoint = path.startsWith("/api/auth/");
  if (res.status === 401 && !isAuthEndpoint) {
    const msg = data.error || "Session expired, please sign in again";
    if (state.token) logout();
    showAuthError(msg);
    throw new Error(msg);
  }
  if (!res.ok) throw new Error(data.error || data.message || `Request failed (${res.status})`);
  return data;
}

function toast(msg, isError = false) {
  const el = $("#toast");
  el.textContent = msg;
  el.classList.toggle("error", isError);
  el.hidden = false;
  clearTimeout(el._t);
  el._t = setTimeout(() => (el.hidden = true), 3500);
}

function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[c]));
}

function fmtSize(n) {
  if (n < 1024) return `${n} B`;
  if (n < 1048576) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1048576).toFixed(1)} MB`;
}

function fmtDate(unix) {
  if (!unix) return "—";
  return new Date(unix * 1000).toLocaleString();
}

/* ---------------- auth ---------------- */

function showAuth() {
  $("#auth-screen").hidden = false;
  $("#main-screen").hidden = true;
  $("#auth-error").hidden = true;
}

function showApp() {
  $("#auth-screen").hidden = true;
  $("#main-screen").hidden = false;
  $("#user-name").textContent = state.user ? state.user.username : "";
  navigate("files");
}

function logout() {
  state.token = "";
  state.user = null;
  localStorage.removeItem("fv_token");
  localStorage.removeItem("fv_user");
  showAuth();
}

function bindAuthForms() {
  $$("[data-toggle]").forEach((a) =>
    a.addEventListener("click", (e) => {
      e.preventDefault();
      const toRegister = a.dataset.toggle === "register";
      $("#login-form").hidden = toRegister;
      $("#register-form").hidden = !toRegister;
      $("#auth-error").hidden = true;
    })
  );

  $("#login-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    $("#auth-error").hidden = true;
    const f = new FormData(e.target);
    try {
      const data = await api("/api/auth/login", {
        method: "POST",
        body: {
          username: String(f.get("username")).trim(),
          password: f.get("password"),
        },
      });
      state.token = data.token;
      state.user = data.user;
      localStorage.setItem("fv_token", data.token);
      localStorage.setItem("fv_user", JSON.stringify(data.user));
      showApp();
    } catch (err) {
      const el = $("#auth-error");
      el.textContent = err.message;
      el.hidden = false;
    }
  });

  $("#register-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    $("#auth-error").hidden = true;
    const f = new FormData(e.target);
    try {
      await api("/api/auth/register", {
        method: "POST",
        body: {
          username: String(f.get("username")).trim(),
          email: String(f.get("email")).trim(),
          password: f.get("password"),
        },
      });
      toast("Account created — sign in now");
      $("#login-form").hidden = false;
      $("#register-form").hidden = true;
    } catch (err) {
      const el = $("#auth-error");
      el.textContent = err.message;
      el.hidden = false;
    }
  });
}

/* ---------------- navigation ---------------- */

function navigate(view, param = null) {
  state.view = view;
  state.fileId = view === "file" ? param : null;
  $$(".nav-btn").forEach((b) => b.classList.toggle("active", b.dataset.nav === view));
  const render = {
    files: renderFiles,
    file: renderFileDetail,
    teams: renderTeams,
    team: renderTeamDetail,
    audit: renderAudit,
  }[view];
  render(param).catch((err) => {
    $("#view").innerHTML = `<div class="empty">${esc(err.message)}</div>`;
  });
}

/* ---------------- files ---------------- */

async function renderFiles() {
  const { files } = await api("/api/files");
  const rows = files
    .map(
      (f) => `<tr>
        <td><span class="file-link" data-file="${f.id}">${esc(f.name)}</span></td>
        <td>${esc(f.ownerName)}</td>
        <td>v${f.currentVersion}</td>
        <td>${fmtSize(f.sizeBytes)}</td>
        <td>${fmtDate(f.updatedAt)}</td>
        <td><button class="btn small" data-download="${f.id}">Download</button></td>
      </tr>`
    )
    .join("");

  $("#view").innerHTML = `
    <div class="page-head">
      <h2>Files</h2>
      <button class="btn primary" id="upload-btn">＋ Upload file</button>
    </div>
    ${files.length ? `
      <div class="card"><table>
        <thead><tr><th>Name</th><th>Owner</th><th>Version</th><th>Size</th><th>Updated</th><th></th></tr></thead>
        <tbody>${rows}</tbody>
      </table></div>` : `<div class="empty">No files yet — upload your first one.</div>`}
  `;

  $("#upload-btn").addEventListener("click", () =>
    openUploadModal().catch((err) => toast(err.message, true)));
  $$("[data-file]").forEach((el) =>
    el.addEventListener("click", () => navigate("file", el.dataset.file))
  );
  $$("[data-download]").forEach((el) =>
    el.addEventListener("click", () => downloadFile(el.dataset.download))
  );
}

function downloadFile(fileId, version = null) {
  const url = version
    ? `/api/files/${fileId}/versions/${version}/download`
    : `/api/files/${fileId}/download`;
  fetch(url, { headers: { Authorization: `Bearer ${state.token}` } })
    .then(async (res) => {
      if (res.status === 401) {
        logout();
        return;
      }
      if (!res.ok) throw new Error((await res.json()).error || "download failed");
      const blob = await res.blob();
      const cd = res.headers.get("Content-Disposition") || "";
      const match = cd.match(/filename="?([^";]+)"?/);
      const a = document.createElement("a");
      const href = URL.createObjectURL(blob);
      a.href = href;
      a.download = match ? match[1] : "download";
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(href), 1000);
    })
    .catch((err) => toast(err.message, true));
}

async function openUploadModal() {
  const { teams } = await api("/api/teams");
  const teamOptions = teams
    .map((t) => `<option value="${t.id}">${esc(t.name)}</option>`)
    .join("");
  openModal(`
    <h2>Upload file</h2>
    <p class="muted">Files are deduplicated by content hash and versioned on every change.</p>
    <form id="upload-form">
      <div class="form-row">
        <label>File <input type="file" name="file" required></label>
      </div>
      <div class="form-row">
        <label>Display name <input name="name" placeholder="defaults to filename"></label>
        <label>Team
          <select name="team_id">
            <option value="">— personal —</option>
            ${teamOptions}
          </select>
        </label>
      </div>
      <div class="form-row">
        <label>Comment <input name="comment" placeholder="what is this version?"></label>
      </div>
      <div class="actions">
        <button type="button" class="btn ghost" data-close>Cancel</button>
        <button type="submit" class="btn primary">Upload</button>
      </div>
    </form>
  `);

  $("#upload-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const form = new FormData(e.target);
    try {
      const data = await api("/api/files", { method: "POST", form });
      closeModal();
      toast(`Uploaded ${data.file.name} (v${data.file.currentVersion})`);
      navigate("file", data.file.id);
    } catch (err) {
      toast(err.message, true);
    }
  });
}

/* ---------------- file detail ---------------- */

async function renderFileDetail(fileId) {
  const [fileRes, historyRes, permRes, conflictRes] = await Promise.all([
    api(`/api/files/${fileId}`),
    api(`/api/files/${fileId}/versions`),
    api(`/api/files/${fileId}/permissions`).catch(() => ({ permissions: [] })),
    api(`/api/files/${fileId}/conflicts`).catch(() => ({ conflicts: [] })),
  ]);
  const f = fileRes.file;
  const versions = historyRes.versions || [];
  const permissions = permRes.permissions || [];
  const conflicts = conflictRes.conflicts || [];

  $("#view").innerHTML = `
    <div class="page-head">
      <div>
        <button class="back" id="back-btn">← All files</button>
        <h2>${esc(f.name)}</h2>
        <p class="muted">
          owned by ${esc(f.ownerName)} · v${f.currentVersion} · ${fmtSize(f.sizeBytes)}
          · ${esc(f.mimeType)} · updated ${fmtDate(f.updatedAt)}
        </p>
      </div>
      <div style="display:flex; gap:.6rem; flex-wrap:wrap">
        <button class="btn" id="dl-current">Download</button>
        <button class="btn primary" id="new-version">Upload new version</button>
        <button class="btn danger" id="del-file">Delete</button>
      </div>
    </div>

    ${conflicts.length ? `
      <div class="card" style="border-color: var(--red)">
        <h3>⚠ Open conflicts <span class="badge open">${conflicts.length}</span></h3>
        ${conflicts.map((c) => `
          <p>v${c.baseVersion} → v${c.currentVersion}, detected ${fmtDate(c.detectedAt)}
            <button class="btn small" data-resolve="${c.id}">Resolve</button></p>`).join("")}
      </div>` : ""}

    <div class="grid2">
      <div class="card">
        <h3>Version history</h3>
        <ul class="timeline">
          ${versions.map((v) => `
            <li>
              <div class="v-title">v${v.number} ${v.number === f.currentVersion ? '<span class="badge">current</span>' : ""}</div>
              <div class="v-meta">${esc(v.createdByName)} · ${fmtDate(v.createdAt)} · ${fmtSize(v.sizeBytes)}<br>
                ${esc(v.comment || "")}</div>
              <div class="v-actions">
                <button class="btn small" data-dl-ver="${v.number}">Download</button>
                <button class="btn small" data-revert="${v.number}">Revert to this</button>
              </div>
            </li>`).join("") || "<li class='muted'>No versions</li>"}
        </ul>
        ${versions.length > 1 ? `
          <h3 style="margin-top:1rem">Compare versions</h3>
          <div class="form-row">
            <label>From <select id="diff-from">${versions.map((v) => `<option value="${v.number}">v${v.number}</option>`).join("")}</select></label>
            <label>To <select id="diff-to">${versions.map((v, i) => `<option value="${v.number}" ${i === 0 ? "selected" : ""}>v${v.number}</option>`).join("")}</select></label>
            <button class="btn small" id="diff-btn">Show diff</button>
          </div>
          <div id="diff-out"></div>` : ""}
      </div>

      <div class="card">
        <h3>Sharing & permissions</h3>
        <table>
          <thead><tr><th>Who</th><th>Role</th><th></th></tr></thead>
          <tbody>
            ${permissions.map((p) => `
              <tr>
                <td>${p.userId ? esc(p.username) : "👥 " + esc(p.teamName)}</td>
                <td><span class="badge ${p.role}">${p.role}</span></td>
                <td><button class="btn small danger" data-revoke="${p.id}">Revoke</button></td>
              </tr>`).join("") || `<tr><td colspan="3" class="muted">Owner only — nobody else has access.</td></tr>`}
          </tbody>
        </table>
        <form id="grant-form" class="form-row" style="margin-top:.9rem">
          <label>Share with <input name="target" placeholder="username"></label>
          <label>Role <select name="role">
            <option value="read">read</option>
            <option value="edit">edit</option>
            <option value="admin">admin</option>
          </select></label>
          <button class="btn small primary" type="submit">Grant</button>
        </form>
        <p class="muted" style="font-size:.8rem">Tip: set the field to a team name? Share per user here; team files inherit team roles.</p>
      </div>
    </div>
  `;

  $("#back-btn").addEventListener("click", () => navigate("files"));
  $("#dl-current").addEventListener("click", () => downloadFile(fileId));
  $("#del-file").addEventListener("click", async () => {
    if (!confirm("Delete this file? Versions and history are removed.")) return;
    try {
      await api(`/api/files/${fileId}`, { method: "DELETE" });
      toast("File deleted");
      navigate("files");
    } catch (err) { toast(err.message, true); }
  });
  $("#new-version").addEventListener("click", () => openEditModal(f));

  $$("[data-dl-ver]").forEach((b) =>
    b.addEventListener("click", () => downloadFile(fileId, +b.dataset.dlVer)));
  $$("[data-revert]").forEach((b) =>
    b.addEventListener("click", async () => {
      if (!confirm(`Revert to v${b.dataset.revert}? A new version is created.`)) return;
      try {
        const res = await api(`/api/files/${fileId}/revert`, {
          method: "POST", body: { version: +b.dataset.revert },
        });
        toast(`Reverted — now v${res.version.number}`);
        renderFileDetail(fileId).catch((err) => toast(err.message, true));
      } catch (err) { toast(err.message, true); }
    }));
  $$("[data-resolve]").forEach((b) =>
    b.addEventListener("click", () => openConflictModal(fileId, b.dataset.resolve)));
  $$("[data-revoke]").forEach((b) =>
    b.addEventListener("click", async () => {
      try {
        await api(`/api/permissions/${b.dataset.revoke}`, { method: "DELETE" });
        toast("Permission revoked");
        renderFileDetail(fileId).catch((err) => toast(err.message, true));
      } catch (err) { toast(err.message, true); }
    }));

  $("#diff-btn")?.addEventListener("click", async () => {
    const from = $("#diff-from").value, to = $("#diff-to").value;
    try {
      const d = await api(`/api/files/${fileId}/diff?from=${from}&to=${to}`);
      const lines = (d.lines || []).map((l) => {
        const cls = l.op === "ADD" ? "add" : l.op === "DEL" ? "del" : "same";
        const mark = l.op === "ADD" ? "+" : l.op === "DEL" ? "-" : " ";
        return `<div class="${cls}">${mark} ${esc(l.text)}</div>`;
      }).join("");
      $("#diff-out").innerHTML = `
        <p class="muted">+${d.additions} −${d.deletions} (v${from} → v${to})</p>
        <div class="diff">${lines || "<div class='same'>identical</div>"}</div>`;
    } catch (err) { toast(err.message, true); }
  });

  $("#grant-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const f2 = new FormData(e.target);
    try {
      await api(`/api/files/${fileId}/permissions`, {
        method: "POST",
        body: { username: f2.get("target"), role: f2.get("role") },
      });
      toast("Permission granted");
      renderFileDetail(fileId).catch((err) => toast(err.message, true));
    } catch (err) { toast(err.message, true); }
  });
}

function openEditModal(file) {
  openModal(`
    <h2>Upload new version</h2>
    <p class="muted">You are editing from <strong>v${file.currentVersion}</strong>.
      If someone else saves first you will be asked to resolve a conflict.</p>
    <form id="edit-form">
      <div class="form-row">
        <label>File <input type="file" name="file" required></label>
      </div>
      <div class="form-row">
        <label>Comment <input name="comment" placeholder="describe your change"></label>
      </div>
      <input type="hidden" name="base_version" value="${file.currentVersion}">
      <div class="actions">
        <button type="button" class="btn ghost" data-close>Cancel</button>
        <button type="submit" class="btn primary">Save version</button>
      </div>
    </form>
  `);

  $("#edit-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const form = new FormData(e.target);
    try {
      const res = await api(`/api/files/${file.id}/edit`, { method: "POST", form });
      closeModal();
      toast(`Saved v${res.file.currentVersion}`);
      renderFileDetail(file.id);
    } catch (err) {
      closeModal();
      toast(err.message, true);
      // A 409 carries the conflict id in the payload; re-fetch open conflicts.
      renderFileDetail(file.id).then(() => {
        api(`/api/files/${file.id}/conflicts`)
          .then(({ conflicts }) => {
            if (conflicts.length) openConflictModal(file.id, conflicts[0].id);
          })
          .catch(() => {});
      });
    }
  });
}

/* ---------------- conflict resolution ---------------- */

async function openConflictModal(fileId, conflictId) {
  let preview;
  try {
    preview = await api(`/api/conflicts/${conflictId}/preview`);
  } catch (err) {
    toast(err.message, true);
    return;
  }
  const c = preview.conflict;
  openModal(`
    <h2>Resolve edit conflict</h2>
    <p class="muted">
      You edited from <strong>v${c.baseVersion}</strong> while the file moved to
      <strong>v${c.currentVersion}</strong>. Review the merged result below.
      ${preview.autoMerged
        ? "Changes do not overlap — the merge is clean."
        : "Changes overlap — edit the markers away, or pick a strategy."}
    </p>
    <textarea id="merge-text">${esc(preview.mergedContent)}</textarea>
    <div class="actions">
      <button class="btn ghost" id="cf-keep">Keep server version</button>
      <button class="btn danger" id="cf-overwrite">Overwrite with mine</button>
      <button class="btn primary" id="cf-save">
        ${preview.autoMerged ? "Accept merged result" : "Save edited merge"}
      </button>
    </div>
  `);

  const resolve = async (body) => {
    try {
      const res = await api(`/api/conflicts/${conflictId}/resolve`, { method: "POST", body });
      closeModal();
      toast(res.newVersion
        ? `Resolved (${body.strategy}) — now v${res.newVersion}`
        : "Conflict dismissed");
      renderFileDetail(fileId).catch((err) => toast(err.message, true));
    } catch (err) { toast(err.message, true); }
  };

  $("#cf-keep").addEventListener("click", () => resolve({ strategy: "keep_current" }));
  $("#cf-overwrite").addEventListener("click", () => resolve({ strategy: "overwrite" }));
  $("#cf-save").addEventListener("click", () => {
    const content = $("#merge-text").value;
    const strategy = preview.autoMerged ? "auto_merge" : "manual";
    resolve({ strategy, content });
  });
}

/* ---------------- teams ---------------- */

async function renderTeams() {
  const { teams } = await api("/api/teams");
  $("#view").innerHTML = `
    <div class="page-head">
      <h2>Teams</h2>
      <button class="btn primary" id="create-team">＋ New team</button>
    </div>
    ${teams.length ? `
      <div class="card"><table>
        <thead><tr><th>Name</th><th>Description</th><th>Created by</th><th>Your role</th><th></th></tr></thead>
        <tbody>${teams.map((t) => `
          <tr>
            <td><span class="file-link" data-team="${t.id}">${esc(t.name)}</span></td>
            <td class="muted">${esc(t.description)}</td>
            <td>${esc(t.createdByName)}</td>
            <td><span class="badge ${t.role}">${t.role}</span></td>
            <td></td>
          </tr>`).join("")}</tbody>
      </table></div>` : `<div class="empty">You are not part of any team yet.</div>`}
  `;

  $$("[data-team]").forEach((el) =>
    el.addEventListener("click", () => navigate("team", el.dataset.team)));
  $("#create-team").addEventListener("click", () => {
    openModal(`
      <h2>New team</h2>
      <form id="team-form">
        <div class="form-row"><label>Name <input name="name" required maxlength="64"></label></div>
        <div class="form-row"><label>Description <input name="description"></label></div>
        <div class="actions">
          <button type="button" class="btn ghost" data-close>Cancel</button>
          <button type="submit" class="btn primary">Create</button>
        </div>
      </form>`);
    $("#team-form").addEventListener("submit", async (e) => {
      e.preventDefault();
      const f = new FormData(e.target);
      try {
        const res = await api("/api/teams", {
          method: "POST",
          body: { name: f.get("name"), description: f.get("description") },
        });
        closeModal();
        toast("Team created");
        navigate("team", res.team.id);
      } catch (err) { toast(err.message, true); }
    });
  });
}

async function renderTeamDetail(teamId) {
  const [teamRes, membersRes] = await Promise.all([
    api(`/api/teams/${teamId}`),
    api(`/api/teams/${teamId}/members`),
  ]);
  const t = teamRes.team;
  const members = membersRes.members || [];
  const canManage = t.role === "owner" || t.role === "admin";

  $("#view").innerHTML = `
    <div class="page-head">
      <div>
        <button class="back" id="back-btn">← All teams</button>
        <h2>${esc(t.name)} <span class="badge ${t.role}">${t.role}</span></h2>
        <p class="muted">${esc(t.description || "No description")}</p>
      </div>
    </div>
    <div class="card">
      <h3>Members (${members.length})</h3>
      <table>
        <thead><tr><th>User</th><th>Role</th><th>Joined</th>${canManage ? "<th></th>" : ""}</tr></thead>
        <tbody>
          ${members.map((m) => `
            <tr>
              <td>${esc(m.username)}</td>
              <td><span class="badge ${m.role}">${m.role}</span></td>
              <td class="muted">${fmtDate(m.joinedAt)}</td>
              ${canManage ? `<td style="display:flex; gap:.4rem">
                <select data-role-for="${m.userId}" style="width:auto">
                  ${["owner", "admin", "member"].map((r) =>
                    `<option value="${r}" ${r === m.role ? "selected" : ""}>${r}</option>`).join("")}
                </select>
                <button class="btn small" data-save-role="${m.userId}">Save</button>
                <button class="btn small danger" data-remove="${m.userId}">Remove</button>
              </td>` : ""}
            </tr>`).join("")}
        </tbody>
      </table>
      ${canManage ? `
        <form id="add-member" class="form-row" style="margin-top:1rem">
          <label>Add by username <input name="username" required placeholder="username"></label>
          <label>Role <select name="role">
            <option value="member">member</option>
            <option value="admin">admin</option>
            <option value="owner">owner</option>
          </select></label>
          <button class="btn small primary" type="submit">Add member</button>
        </form>` : ""}
    </div>
  `;

  $("#back-btn").addEventListener("click", () => navigate("teams"));
  if (canManage) {
    $("#add-member").addEventListener("submit", async (e) => {
      e.preventDefault();
      const f = new FormData(e.target);
      try {
        await api(`/api/teams/${teamId}/members`, {
          method: "POST",
          body: { username: f.get("username"), role: f.get("role") },
        });
        toast("Member added");
        renderTeamDetail(teamId);
      } catch (err) { toast(err.message, true); }
    });
    $$("[data-save-role]").forEach((b) =>
      b.addEventListener("click", async () => {
        const uid = b.dataset.saveRole;
        const role = $(`[data-role-for="${uid}"]`).value;
        try {
          await api(`/api/teams/${teamId}/members/${uid}`, { method: "PUT", body: { role } });
          toast("Role updated");
          renderTeamDetail(teamId);
        } catch (err) { toast(err.message, true); }
      }));
    $$("[data-remove]").forEach((b) =>
      b.addEventListener("click", async () => {
        if (!confirm("Remove this member?")) return;
        try {
          await api(`/api/teams/${teamId}/members/${b.dataset.remove}`, { method: "DELETE" });
          toast("Member removed");
          renderTeamDetail(teamId);
        } catch (err) { toast(err.message, true); }
      }));
  }
}

/* ---------------- audit ---------------- */

async function renderAudit() {
  const { entries } = await api("/api/audit?limit=200");
  $("#view").innerHTML = `
    <div class="page-head"><h2>Audit log</h2>
      <span class="muted">immutable trail of your actions</span></div>
    ${entries && entries.length ? `
      <div class="card"><table>
        <thead><tr><th>When</th><th>Action</th><th>Resource</th><th>Detail</th></tr></thead>
        <tbody>${entries.map((e) => `
          <tr>
            <td class="muted">${fmtDate(e.at)}</td>
            <td><span class="badge">${esc(e.action)}</span></td>
            <td>${esc(e.resourceType)}/${esc(e.resourceId.slice(0, 8))}</td>
            <td class="muted" style="font-size:.8rem">${esc(e.detail)}</td>
          </tr>`).join("")}</tbody>
      </table></div>` : `<div class="empty">No actions recorded yet.</div>`}
  `;
}

/* ---------------- modal helpers ---------------- */

function openModal(html) {
  $("#modal-root").innerHTML = `<div class="modal-backdrop"><div class="modal">${html}</div></div>`;
  $("[data-close]")?.addEventListener("click", closeModal);
  $(".modal-backdrop").addEventListener("click", (e) => {
    if (e.target.classList.contains("modal-backdrop")) closeModal();
  });
}

function closeModal() {
  $("#modal-root").innerHTML = "";
}

/* ---------------- boot ---------------- */

document.addEventListener("DOMContentLoaded", () => {
  bindAuthForms();
  $$(".nav-btn, [data-nav]").forEach((el) =>
    el.addEventListener("click", () => navigate(el.dataset.nav)));
  $("#logout-btn").addEventListener("click", logout);
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") closeModal();
  });
  if (state.token && state.user) showApp();
  else showAuth();
});
