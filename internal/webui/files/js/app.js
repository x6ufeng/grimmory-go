initLang();

const $app = document.getElementById("app");
const state = { me: null, libraries: [], setupDone: true };

function el(html) {
  const d = document.createElement("div");
  d.innerHTML = html.trim();
  return d.firstElementChild;
}
function esc(s) {
  return String(s == null ? "" : s)
    .replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}
function authorsOf(b) {
  const a = (b.metadata && b.metadata.authors) || [];
  return a.length ? a.join("、") : t("unknownAuthor");
}
function titleOf(b) {
  return (b.metadata && b.metadata.title) || b.title || t("untitled");
}
function coverUrl(id) {
  return API.media("/api/v1/media/book/" + id + "/cover");
}
function hash() {
  return (location.hash || "#/library").replace(/^#/, "");
}
function go(p) { location.hash = p; }

function parseRoute() {
  const h = hash();
  const parts = h.split("/").filter(Boolean);
  if (parts[0] === "book" && parts[1]) return { name: "book", id: parts[1] };
  if (parts[0] === "read" && parts[1]) return { name: "read", id: parts[1] };
  if (parts[0] === "settings") return { name: "settings" };
  if (parts[0] === "login") return { name: "login" };
  if (parts[0] === "setup") return { name: "setup" };
  return { name: "library", q: new URLSearchParams(h.split("?")[1] || "") };
}

function shell(content, active) {
  return `
    <header class="topbar">
      <a class="brand" href="#/library">${esc(t("appName"))}<small>${esc(t("appTag"))}</small></a>
      <nav>
        <a href="#/library" class="${active === "library" ? "active" : ""}">${esc(t("library"))}</a>
        <a href="#/settings" class="${active === "settings" ? "active" : ""}">${esc(t("settings"))}</a>
      </nav>
      <form class="search" id="searchForm">
        <input name="q" value="${esc((parseRoute().q && parseRoute().q.get("q")) || "")}" placeholder="${esc(t("searchPlaceholder"))}">
      </form>
      <select class="lang" id="langSel">
        <option value="zh-CN" ${currentLang === "zh-CN" ? "selected" : ""}>${esc(t("langZhCN"))}</option>
        <option value="zh-TW" ${currentLang === "zh-TW" ? "selected" : ""}>${esc(t("langZhTW"))}</option>
      </select>
      <button class="ghost" id="logoutBtn">${esc(t("logout"))}</button>
    </header>
    <main class="wrap">${content}</main>`;
}

function bindShell() {
  const lang = document.getElementById("langSel");
  if (lang) lang.onchange = () => { setLang(lang.value); render(); };
  const lo = document.getElementById("logoutBtn");
  if (lo) lo.onclick = () => {
    if (confirm(t("confirmLogout"))) {
      API.clearTokens();
      go("/login");
    }
  };
  const sf = document.getElementById("searchForm");
  if (sf) sf.onsubmit = (e) => {
    e.preventDefault();
    const q = sf.q.value.trim();
    go("/library" + (q ? "?q=" + encodeURIComponent(q) : ""));
  };
}

async function render() {
  try {
    const st = await API.api("/api/v1/setup/status");
    state.setupDone = !!(st && (st.data === true || st.data === "true" || st === true));
  } catch (e) {
    state.setupDone = true;
  }
  const route = parseRoute();
  if (!state.setupDone && route.name !== "setup") {
    go("/setup");
    return drawSetup();
  }
  if (state.setupDone && route.name === "setup") {
    go("/login");
    return;
  }
  if (!API.getAccess() && route.name !== "login" && route.name !== "setup") {
    go("/login");
    return drawLogin();
  }
  if (route.name === "login") return drawLogin();
  if (route.name === "setup") return drawSetup();
  try {
    if (!state.me) state.me = await API.api("/api/v1/users/me");
  } catch (e) {
    API.clearTokens();
    go("/login");
    return drawLogin();
  }
  if (route.name === "book") return drawBook(route.id);
  if (route.name === "read") return drawReader(route.id);
  if (route.name === "settings") return drawSettings();
  return drawLibrary(route.q || new URLSearchParams());
}

function drawSetup() {
  $app.innerHTML = `<div class="auth">
    <h1>${esc(t("setupTitle"))}</h1>
    <p class="sub">${esc(t("setupLead"))}</p>
    <form id="f">
      <label>${esc(t("username"))}</label><input name="username" required>
      <label>${esc(t("name"))}</label><input name="name" required>
      <label>${esc(t("email"))}</label><input name="email" type="email" required>
      <label>${esc(t("password"))}</label><input name="password" type="password" required>
      <div class="row"><button class="btn" type="submit">${esc(t("submitSetup"))}</button></div>
      <div class="err" id="err"></div>
    </form>
  </div>`;
  document.getElementById("f").onsubmit = async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const body = Object.fromEntries(fd.entries());
    if (!body.username || !body.password || !body.name || !body.email) {
      document.getElementById("err").textContent = t("required");
      return;
    }
    try {
      await API.api("/api/v1/setup", { method: "POST", body: body });
      const tok = await API.api("/api/v1/auth/login", { method: "POST", body: { username: body.username, password: body.password } });
      API.setTokens(tok.accessToken, tok.refreshToken);
      go("/settings");
    } catch (err) {
      document.getElementById("err").textContent = err.message || t("unknownError");
    }
  };
}

function drawLogin() {
  $app.innerHTML = `<div class="auth">
    <h1>${esc(t("loginTitle"))}</h1>
    <p class="sub">${esc(t("loginLead"))}</p>
    <form id="f">
      <label>${esc(t("username"))}</label><input name="username" required autofocus>
      <label>${esc(t("password"))}</label><input name="password" type="password" required>
      <div class="row"><button class="btn" type="submit">${esc(t("submitLogin"))}</button></div>
      <div class="err" id="err"></div>
    </form>
  </div>`;
  document.getElementById("f").onsubmit = async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    try {
      const tok = await API.api("/api/v1/auth/login", { method: "POST", body: { username: fd.get("username"), password: fd.get("password") } });
      API.setTokens(tok.accessToken, tok.refreshToken);
      state.me = null;
      go("/library");
    } catch (err) {
      document.getElementById("err").textContent = t("invalidLogin");
    }
  };
}

async function drawLibrary(qs) {
  $app.innerHTML = shell(`<p class="sub">${esc(t("loading"))}</p>`, "library");
  bindShell();
  const q = (qs && qs.get("q")) || "";
  const libraryId = (qs && qs.get("libraryId")) || "";
  try {
    state.libraries = await API.api("/api/v1/libraries") || [];
    let url = "/api/v1/books?size=100";
    if (q) url += "&q=" + encodeURIComponent(q);
    if (libraryId) url += "&libraryId=" + encodeURIComponent(libraryId);
    const data = await API.api(url);
    const books = Array.isArray(data) ? data : (data && data.content) || [];
    const libOpts = [`<option value="">${esc(t("allLibraries"))}</option>`]
      .concat(state.libraries.map(l => `<option value="${l.id}" ${String(l.id)===libraryId?"selected":""}>${esc(l.name)}</option>`)).join("");
    let body;
    if (!books.length) {
      body = `<div class="empty">${esc(q ? t("noResults") : t("emptyLibrary"))}</div>`;
    } else {
      body = `<div class="grid">` + books.map(b => {
        const cover = `style="background-image:url('${coverUrl(b.id)}')"`;
        return `<a class="card" href="#/book/${b.id}">
          <div class="cover" ${cover}>${esc(titleOf(b).slice(0, 18))}</div>
          <div class="meta"><h3>${esc(titleOf(b))}</h3><p>${esc(authorsOf(b))}</p></div>
        </a>`;
      }).join("") + `</div>`;
    }
    $app.innerHTML = shell(`
      <div style="display:flex;gap:12px;align-items:center;margin-bottom:18px;">
        <h1 class="hero" style="margin:0;flex:1">${esc(t("library"))}</h1>
        <select id="libFilter">${libOpts}</select>
      </div>
      ${body}`, "library");
    bindShell();
    const lf = document.getElementById("libFilter");
    if (lf) lf.onchange = () => {
      const p = new URLSearchParams();
      if (q) p.set("q", q);
      if (lf.value) p.set("libraryId", lf.value);
      go("/library" + (p.toString() ? "?" + p.toString() : ""));
    };
  } catch (e) {
    $app.innerHTML = shell(`<div class="empty">${esc(t("loadFailed"))}：${esc(e.message)}</div>`, "library");
    bindShell();
  }
}

async function drawBook(id) {
  $app.innerHTML = shell(`<p class="sub">${esc(t("loading"))}</p>`, "library");
  bindShell();
  try {
    const b = await API.api("/api/v1/books/" + id);
    const m = b.metadata || {};
    const ext = ((b.primaryFile && (b.primaryFile.extension || b.primaryFile.bookType)) || "").toLowerCase();
    const isEpub = ext.indexOf("epub") >= 0 || ext.indexOf("kepub") >= 0;
    const canRead = isEpub || ext === "pdf" || ["cbz","cbr","cb7"].indexOf(ext) >= 0 || ["m4b","m4a","mp3","opus"].indexOf(ext) >= 0;
    const cats = (m.categories || []).map(c => `<span class="chip">${esc(c)}</span>`).join("");
    const rating = m.goodreadsRating ? `${m.goodreadsRating}${m.goodreadsReviewCount ? " · " + m.goodreadsReviewCount + " " + t("reviews") : ""}` : "";
    $app.innerHTML = shell(`
      <p><a href="#/library">${esc(t("back"))}</a></p>
      <div class="detail">
        <div><div class="cover-lg" style="background-image:url('${coverUrl(b.id)}')"></div></div>
        <div>
          <h1>${esc(titleOf(b))}</h1>
          <p class="muted">${esc(m.subtitle || "")}</p>
          <p>${esc(t("author"))}：${esc(authorsOf(b))}</p>
          ${m.publisher ? `<p>${esc(t("publisher"))}：${esc(m.publisher)}</p>` : ""}
          ${m.publishedDate ? `<p>${esc(t("published"))}：${esc(m.publishedDate)}</p>` : ""}
          ${m.language ? `<p>${esc(t("language"))}：${esc(m.language)}</p>` : ""}
          ${m.pageCount ? `<p>${esc(t("pages"))}：${esc(m.pageCount)}</p>` : ""}
          ${m.isbn13 || m.isbn10 ? `<p>${esc(t("isbn"))}：${esc(m.isbn13 || m.isbn10)}</p>` : ""}
          ${m.seriesName ? `<p>${esc(t("series"))}：${esc(m.seriesName)}${m.seriesNumber != null ? " · " + m.seriesNumber : ""}</p>` : ""}
          ${rating ? `<p>${esc(t("goodreads"))}：${esc(rating)}</p>` : ""}
          ${b.primaryFile ? `<p>${esc(t("format"))}：${esc(b.primaryFile.bookType || b.primaryFile.extension || "")}</p>` : ""}
          <div class="chips">${cats}</div>
          <div class="row">
            ${canRead ? `<a class="btn" href="#/read/${b.id}">${esc(t("read"))}</a>` : ""}
            <a class="btn secondary" href="${API.media("/api/v1/books/"+b.id+"/download")}">${esc(t("download"))}</a>
            ${isEpub ? `<a class="btn secondary" id="kepubDl" href="${API.media("/api/v1/books/"+b.id+"/kepub")}">${esc(t("downloadKepub"))}</a>
                        <button class="ghost" id="kepubBtn">${esc(t("convertKepub"))}</button>` : ""}
            <button class="ghost" id="sendBtn">${esc(t("sendKindle"))}</button>
          </div>
          <div class="ok" id="msg"></div>
          <div class="err" id="err"></div>
          ${m.description ? `<h2>${esc(t("description"))}</h2><div class="desc">${esc(m.description)}</div>` : ""}
          <h2>${esc(t("metadata"))}</h2>
          <div class="row">
            <select id="prov">
              <option value="Google">${esc(t("providerGoogle"))}</option>
              <option value="OpenLibrary">${esc(t("providerOpenLibrary"))}</option>
              <option value="Kobo">${esc(t("providerKobo"))}</option>
              <option value="Goodreads">${esc(t("providerGoodreads"))}</option>
            </select>
            <button class="btn" id="fetchBtn">${esc(t("fetchMetadata"))}</button>
          </div>
          <div id="hits" class="hits"></div>
        </div>
      </div>
    `, "library");
    bindShell();
    const msg = document.getElementById("msg");
    const errBox = document.getElementById("err");
    document.getElementById("kepubBtn") && (document.getElementById("kepubBtn").onclick = async () => {
      msg.textContent = t("converting");
      try {
        await API.api("/api/v1/books/" + id + "/kepub", { method: "POST" });
        msg.textContent = t("convertDone");
      } catch (e) { errBox.textContent = t("convertFail") + "：" + e.message; msg.textContent = ""; }
    });
    document.getElementById("sendBtn").onclick = () => openSend(id, msg, errBox);
    document.getElementById("fetchBtn").onclick = async () => {
      const prov = document.getElementById("prov").value;
      const hits = document.getElementById("hits");
      hits.innerHTML = `<p class="muted">${esc(t("fetching"))}</p>`;
      try {
        const items = await API.api("/api/v1/metadata/fetch", {
          method: "POST",
          body: { bookId: Number(id), title: titleOf(b), author: authorsOf(b) === t("unknownAuthor") ? "" : ((m.authors||[])[0]||""), isbn: m.isbn13 || m.isbn10 || "", provider: prov }
        }) || [];
        if (!items.length) { hits.innerHTML = `<p class="muted">${esc(t("noHits"))}</p>`; return; }
        hits.innerHTML = items.map((it, i) => `
          <div class="hit">
            <h4>${esc(it.title || "")}</h4>
            <p class="muted">${esc((it.authors||[]).join("、"))} · ${esc(it.provider || prov)}
              ${it.goodreadsRating ? " · " + it.goodreadsRating : ""}
              ${it.publishedDate ? " · " + it.publishedDate : ""}</p>
            <p>${esc((it.description || "").slice(0, 180))}</p>
            <button class="btn" data-i="${i}">${esc(t("apply"))}</button>
          </div>`).join("");
        hits.querySelectorAll("button[data-i]").forEach(btn => {
          btn.onclick = async () => {
            const it = items[Number(btn.getAttribute("data-i"))];
            try {
              await API.api("/api/v1/books/" + id + "/metadata", { method: "PUT", body: it });
              if (it.thumbnailUrl) {
                try { await API.api("/api/v1/books/" + id + "/metadata/cover/from-url", { method: "POST", body: { url: it.thumbnailUrl } }); } catch (e) {}
              }
              msg.textContent = t("applied");
              drawBook(id);
            } catch (e) { errBox.textContent = e.message; }
          };
        });
      } catch (e) {
        hits.innerHTML = `<p class="err">${esc(e.message)}</p>`;
      }
    };
  } catch (e) {
    $app.innerHTML = shell(`<div class="empty">${esc(t("loadFailed"))}：${esc(e.message)}</div>`, "library");
    bindShell();
  }
}

async function openSend(bookId, msg, errBox) {
  try {
    const rec = await API.api("/api/v1/email/recipients") || [];
    if (!rec.length) { errBox.textContent = t("noSmtp"); return; }
    const pick = rec.find(r => r.default) || rec[0];
    const id = prompt(t("chooseRecipient") + "\n" + rec.map(r => r.id + " — " + r.name + " <" + r.email + ">").join("\n"), pick.id);
    if (!id) return;
    await API.api("/api/v1/email/book/" + bookId, { method: "POST", body: { bookId: Number(bookId), recipientIds: [Number(id)] } });
    msg.textContent = t("sent");
    errBox.textContent = "";
  } catch (e) {
    errBox.textContent = t("sendFail") + "：" + e.message;
  }
}

async function drawReader(id) {
  $app.innerHTML = shell(`<p class="sub">${esc(t("loading"))}</p>`, "library");
  bindShell();
  let b;
  try { b = await API.api("/api/v1/books/" + id); }
  catch (e) {
    $app.innerHTML = shell(`<div class="empty">${esc(t("loadFailed"))}</div>`, "library");
    bindShell(); return;
  }
  const ext = ((b.primaryFile && (b.primaryFile.extension || b.primaryFile.bookType)) || "").toLowerCase();
  if (ext === "pdf") return drawPdf(b);
  if (["cbz","cbr","cb7"].indexOf(ext) >= 0) return drawComic(b);
  if (["m4b","m4a","mp3","opus"].indexOf(ext) >= 0) return drawAudio(b);
  if (ext.indexOf("epub") < 0 && ext.indexOf("kepub") < 0) {
    $app.innerHTML = shell(`<p><a href="#/book/${id}">${esc(t("back"))}</a></p><div class="empty">${esc(t("notSupported"))}</div>`, "library");
    bindShell(); return;
  }
  let nav = [];
  try { nav = await API.api("/api/v1/epub/" + id + "/nav") || []; } catch (e) { nav = []; }
  let notes = [];
  try { notes = await API.api("/api/v1/annotations?bookId=" + id) || []; } catch (e) { notes = []; }
  const saved = (b.epubProgress && (b.epubProgress.href || (b.epubProgress.chapterTitle))) || "";
  let idx = 0;
  if (saved) {
    const i = nav.findIndex(n => n.href === saved || n.title === saved);
    if (i >= 0) idx = i;
  }
  const renderStage = () => {
    const item = nav[idx] || { href: "", title: t("chapter") };
    const src = API.media("/api/v1/epub/" + id + "/file?path=" + encodeURIComponent(item.href));
    const toc = nav.map((n, i) => `<a href="#" class="${i===idx?"active":""}" data-i="${i}">${esc(n.title || (t("chapter")+" "+(i+1)))}</a>`).join("");
    const noteHtml = notes.length
      ? notes.map(n => `<p><strong>${esc(n.chapterTitle || "")}</strong> ${esc(n.text || "")}${n.note ? " — " + esc(n.note) : ""}</p>`).join("")
      : `<p class="muted">${esc(t("noAnnotations"))}</p>`;
    $app.innerHTML = `
      <header class="topbar">
        <a class="brand" href="#/book/${id}">${esc(t("back"))}</a>
        <div style="flex:1;font-family:var(--serif)">${esc(titleOf(b))}</div>
        <select class="lang" id="langSel">
          <option value="zh-CN" ${currentLang==="zh-CN"?"selected":""}>${esc(t("langZhCN"))}</option>
          <option value="zh-TW" ${currentLang==="zh-TW"?"selected":""}>${esc(t("langZhTW"))}</option>
        </select>
      </header>
      <div class="reader">
        <aside class="toc">
          <strong>${esc(t("chapter"))}</strong>
          ${toc}
          <h3>${esc(t("annotations"))}</h3>
          ${noteHtml}
        </aside>
        <div class="stage">
          <div class="toolbar">
            <button class="ghost" id="prevCh">${esc(t("prev"))}</button>
            <span class="muted">${esc(item.title || "")}</span>
            <button class="ghost" id="nextCh">${esc(t("next"))}</button>
          </div>
          <iframe id="chap" src="${src}" style="width:100%;min-height:80vh;border:0;background:#fffaf2;border-radius:8px;box-shadow:var(--shadow)"></iframe>
        </div>
      </div>`;
    document.getElementById("langSel").onchange = (e) => { setLang(e.target.value); renderStage(); };
    document.querySelectorAll(".toc a[data-i]").forEach(a => a.onclick = (e) => { e.preventDefault(); idx = Number(a.getAttribute("data-i")); renderStage(); saveProg(); });
    document.getElementById("prevCh").onclick = () => { if (idx > 0) { idx--; renderStage(); saveProg(); } };
    document.getElementById("nextCh").onclick = () => { if (idx < nav.length - 1) { idx++; renderStage(); saveProg(); } };
  };
  const saveProg = () => {
    const item = nav[idx] || {};
    const pct = nav.length ? Math.round(((idx + 1) / nav.length) * 100) : 0;
    API.api("/api/v1/books/progress", {
      method: "POST",
      body: { bookId: Number(id), epubProgress: { href: item.href || "", chapterTitle: item.title || "", percent: pct } }
    }).catch(() => {});
  };
  if (!nav.length) {
    $app.innerHTML = shell(`<p><a href="#/book/${id}">${esc(t("back"))}</a></p><div class="empty">${esc(t("notSupported"))}</div>`, "library");
    bindShell(); return;
  }
  renderStage();
  saveProg();
}

function drawPdf(b) {
  const src = API.media("/api/v1/pdf/" + b.id + "/file");
  $app.innerHTML = `
    <header class="topbar"><a class="brand" href="#/book/${b.id}">${esc(t("back"))}</a><div style="flex:1">${esc(titleOf(b))}</div></header>
    <iframe src="${src}" style="width:100%;height:calc(100vh - 62px);border:0;background:#333"></iframe>`;
}

async function drawComic(b) {
  let total = 1;
  try {
    const d = await API.api("/api/v1/cbx/" + b.id + "/pages");
    total = (d && d.pages) || 1;
  } catch (e) { total = 1; }
  let page = 1;
  const show = () => {
    const src = API.media("/api/v1/cbx/" + b.id + "/pages/" + page);
    $app.innerHTML = `
      <header class="topbar"><a class="brand" href="#/book/${b.id}">${esc(t("back"))}</a>
        <div style="flex:1">${esc(titleOf(b))}</div>
        <button class="ghost" id="p">${esc(t("prevPage"))}</button>
        <span>${esc(t("pageN", { n: page, total: total }))}</span>
        <button class="ghost" id="n">${esc(t("nextPage"))}</button>
      </header>
      <div class="stage" style="text-align:center"><img class="page" src="${src}" alt=""></div>`;
    document.getElementById("p").onclick = () => { if (page > 1) { page--; show(); } };
    document.getElementById("n").onclick = () => { if (page < total) { page++; show(); } };
    API.api("/api/v1/books/progress", { method: "POST", body: { bookId: b.id, cbxProgress: { page: page, total: total } } }).catch(() => {});
  };
  show();
}

function drawAudio(b) {
  const src = API.media("/api/v1/media/book/" + b.id + "/audio");
  $app.innerHTML = shell(`
    <p><a href="#/book/${b.id}">${esc(t("back"))}</a></p>
    <h1 class="hero">${esc(titleOf(b))}</h1>
    <audio controls style="width:100%" src="${src}"></audio>
  `, "library");
  bindShell();
}

async function drawSettings() {
  $app.innerHTML = shell(`<p class="sub">${esc(t("loading"))}</p>`, "settings");
  bindShell();
  let kobo = {}, settings = {}, providers = [], recipients = [];
  try { kobo = await API.api("/api/v1/kobo/settings") || {}; } catch (e) {}
  try { settings = await API.api("/api/v1/settings") || {}; } catch (e) {}
  try { providers = await API.api("/api/v1/email/providers") || []; } catch (e) {}
  try { recipients = await API.api("/api/v1/email/recipients") || []; } catch (e) {}
  try { state.libraries = await API.api("/api/v1/libraries") || []; } catch (e) {}
  const origin = location.origin;
  const koboUrl = kobo.token ? origin + "/api/kobo/" + kobo.token : "";
  const mps = settings.metadataProviderSettings || {};
  const koboSet = mps.kobo || {};
  const storeVal = koboSet.store || "us/en";
  const stores = [
    ["tw/zh", t("storeTW")],["hk/zh", t("storeHK")],["sg/en", t("storeSG")],
    ["jp/ja", t("storeJP")],["us/en", t("storeUS")],["ca/en", t("storeCA")],
    ["gb/en", t("storeGB")],["au/en", t("storeAU")],["de/de", t("storeDE")],
    ["fr/fr", t("storeFR")]
  ];
  $app.innerHTML = shell(`
    <h1 class="hero">${esc(t("settingsTitle"))}</h1>
    <p class="sub">${esc(t("settingsLead"))}</p>
    <div class="settings">
      <section class="block">
        <h2>${esc(t("languageSection"))}</h2>
        <select id="langSel2">
          <option value="zh-CN" ${currentLang==="zh-CN"?"selected":""}>${esc(t("langZhCN"))}</option>
          <option value="zh-TW" ${currentLang==="zh-TW"?"selected":""}>${esc(t("langZhTW"))}</option>
        </select>
      </section>
      <section class="block">
        <h2>${esc(t("librariesSection"))}</h2>
        ${(state.libraries||[]).map(l => `<p>${esc(l.name)} — ${(l.paths||[]).map(p=>esc(p.path)).join(", ")}</p>`).join("") || `<p class="muted">${esc(t("emptyLibrary"))}</p>`}
        <form id="libForm">
          <label>${esc(t("libraryName"))}</label><input name="name" value="${esc(t("library"))}" required>
          <label>${esc(t("libraryPath"))}</label><input name="path" placeholder="/books" required>
          <p class="muted">${esc(t("pathHint"))}</p>
          <div class="row">
            <button class="btn" type="submit">${esc(t("addLibrary"))}</button>
            <button class="ghost" type="button" id="scanBtn">${esc(t("rescan"))}</button>
          </div>
          <div class="ok" id="libMsg"></div>
          <div class="err" id="libErr"></div>
        </form>
      </section>
      <section class="block">
        <h2>${esc(t("koboSection"))}</h2>
        <p>${esc(t("koboLead"))}</p>
        <p>${esc(t("koboToken"))}：<span class="mono">${esc(kobo.token || "")}</span></p>
        <p>${esc(t("koboUrl"))}：<span class="mono" id="koboUrl">${esc(koboUrl)}</span>
          <button class="ghost" type="button" id="copyKobo">${esc(t("copy"))}</button></p>
        <label>${esc(t("koboStore"))}</label>
        <select id="koboStore">${stores.map(([v,l]) => `<option value="${v}" ${v===storeVal?"selected":""}>${esc(l)}</option>`).join("")}</select>
        <p class="muted">${esc(t("koboFetcherHint"))}</p>
        <div class="row"><button class="btn" type="button" id="saveKobo">${esc(t("saveKobo"))}</button></div>
        <div class="ok" id="koboMsg"></div>
      </section>
      <section class="block">
        <h2>${esc(t("koreaderSection"))}</h2>
        <p>${esc(t("koreaderLead"))}</p>
        <p>${esc(t("koreaderUrl"))}：<span class="mono">${esc(origin + "/api/koreader")}</span>
          <button class="ghost" type="button" id="copyKo">${esc(t("copy"))}</button></p>
      </section>
      <section class="block">
        <h2>${esc(t("emailSection"))}</h2>
        <p>${esc(t("emailLead"))}</p>
        ${providers.map(p => `<p>${esc(p.name)} — ${esc(p.host)}:${p.port} ${p.default ? "(" + t("default") + ")" : ""}</p>`).join("")}
        <form id="smtpForm">
          <label>${esc(t("smtpName"))}</label><input name="name" required>
          <label>${esc(t("smtpHost"))}</label><input name="host" required>
          <label>${esc(t("smtpPort"))}</label><input name="port" type="number" value="587">
          <label>${esc(t("smtpUser"))}</label><input name="username">
          <label>${esc(t("smtpPass"))}</label><input name="password" type="password">
          <label>${esc(t("smtpFrom"))}</label><input name="fromAddress">
          <div class="row"><button class="btn" type="submit">${esc(t("saveProvider"))}</button></div>
        </form>
        ${recipients.map(r => `<p>${esc(r.name)} &lt;${esc(r.email)}&gt; ${r.default ? "(" + t("default") + ")" : ""}</p>`).join("")}
        <form id="rcptForm">
          <label>${esc(t("recipientName"))}</label><input name="name" required>
          <label>${esc(t("recipientEmail"))}</label><input name="email" type="email" required>
          <div class="row"><button class="btn" type="submit">${esc(t("saveRecipient"))}</button></div>
        </form>
        <div class="ok" id="mailMsg"></div>
        <div class="err" id="mailErr"></div>
      </section>
      <section class="block">
        <h2>${esc(t("opdsSection"))}</h2>
        <p>${esc(t("opdsLead"))}</p>
        <p>${esc(t("opdsUrl"))}：<span class="mono">${esc(origin + "/api/v1/opds")}</span>
          <button class="ghost" type="button" id="copyOpds">${esc(t("copy"))}</button></p>
      </section>
      <section class="block">
        <h2>${esc(t("providersSection"))}</h2>
        <p>${esc(t("providersLead"))}</p>
        <ul>
          <li>${esc(t("providerGoogle"))}</li>
          <li>${esc(t("providerOpenLibrary"))}</li>
          <li>${esc(t("providerKobo"))}</li>
          <li>${esc(t("providerGoodreads"))}</li>
        </ul>
      </section>
    </div>
  `, "settings");
  bindShell();
  document.getElementById("langSel2").onchange = (e) => { setLang(e.target.value); render(); };
  const copy = (id, text) => {
    navigator.clipboard.writeText(text).then(() => {
      const n = document.createElement("span");
      n.className = "ok"; n.textContent = " " + t("copied");
      document.getElementById(id).after(n);
      setTimeout(() => n.remove(), 1500);
    }).catch(() => {});
  };
  document.getElementById("copyKobo").onclick = () => copy("copyKobo", koboUrl);
  document.getElementById("copyKo").onclick = () => copy("copyKo", origin + "/api/koreader");
  document.getElementById("copyOpds").onclick = () => copy("copyOpds", origin + "/api/v1/opds");
  document.getElementById("saveKobo").onclick = async () => {
    const cur = settings;
    const m = Object.assign({}, cur.metadataProviderSettings || {});
    m.kobo = Object.assign({}, m.kobo || {}, { enabled: true, store: document.getElementById("koboStore").value });
    try {
      await API.api("/api/v1/settings", { method: "PUT", body: Object.assign({}, cur, { metadataProviderSettings: m }) });
      document.getElementById("koboMsg").textContent = t("saved");
    } catch (e) { document.getElementById("koboMsg").textContent = e.message; }
  };
  document.getElementById("libForm").onsubmit = async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    try {
      await API.api("/api/v1/libraries", { method: "POST", body: { name: fd.get("name"), paths: [{ path: fd.get("path") }] } });
      document.getElementById("libMsg").textContent = t("scanDone");
      setTimeout(render, 600);
    } catch (err) { document.getElementById("libErr").textContent = err.message; }
  };
  document.getElementById("scanBtn").onclick = async () => {
    document.getElementById("libMsg").textContent = t("scanning");
    try {
      await API.api("/api/v1/libraries/scan", { method: "POST" });
      document.getElementById("libMsg").textContent = t("scanDone");
    } catch (err) { document.getElementById("libErr").textContent = err.message; }
  };
  document.getElementById("smtpForm").onsubmit = async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const body = Object.fromEntries(fd.entries());
    body.port = Number(body.port || 587);
    body.default = providers.length === 0;
    try {
      await API.api("/api/v1/email/providers", { method: "POST", body: body });
      document.getElementById("mailMsg").textContent = t("saved");
      render();
    } catch (err) { document.getElementById("mailErr").textContent = err.message; }
  };
  document.getElementById("rcptForm").onsubmit = async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    try {
      await API.api("/api/v1/email/recipients", { method: "POST", body: { name: fd.get("name"), email: fd.get("email"), default: recipients.length === 0 } });
      document.getElementById("mailMsg").textContent = t("saved");
      render();
    } catch (err) { document.getElementById("mailErr").textContent = err.message; }
  };
}

window.addEventListener("hashchange", render);
render();
