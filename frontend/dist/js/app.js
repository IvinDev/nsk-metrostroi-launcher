(function () {
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
  const PHOTOS = window.NSK_PHOTOS, STATIONS = window.NSK_STATIONS;
  const ICON = {
    ok: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="6.5" stroke-width="1.4"/><path d="M5.2 8.2l1.9 1.9 3.7-3.9"/></svg>',
    warn: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M8 1.8l6.6 11.6H1.4z" stroke-linejoin="round"/><path d="M8 6.3v3.4"/><circle cx="8" cy="11.6" r=".4" fill="currentColor"/></svg>',
    bad: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"><circle cx="8" cy="8" r="6.5" stroke-width="1.4"/><path d="M5.8 5.8l4.4 4.4M10.2 5.8l-4.4 4.4"/></svg>',
    wait: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><circle cx="8" cy="8" r="6.5" stroke-dasharray="2.2 2.2"/></svg>',
    check: '<svg viewBox="0 0 12 12" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 6.2l2.3 2.3 4.7-5"/></svg>',
  };

  let S = null;            // last state from the backend
  let SRV = null;          // last server status
  let mode = "server";
  let task = null;         // last task event
  let dialogKind = null;   // what the overlay currently shows

  // ---------------------------------------------------------------- utils
  function fmtBytes(n) {
    if (!n) return "0 Б";
    const u = ["Б", "КБ", "МБ", "ГБ", "ТБ"]; let i = 0;
    while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
    return n.toLocaleString("ru-RU", { maximumFractionDigits: n < 10 && i > 2 ? 1 : 0 }) + " " + u[i];
  }
  function toast(text, kind = "ok", ms = 4500) {
    const el = document.createElement("div");
    el.className = "toast " + kind; el.innerHTML = "<i></i><div>" + text + "</div>";
    $("#toasts").appendChild(el);
    setTimeout(() => { el.style.transition = "opacity .3s"; el.style.opacity = "0"; setTimeout(() => el.remove(), 320); }, ms);
  }
  function errText(e) { return (e && (e.message || e)) + ""; }
  async function call(name, ...args) {
    try { return await api[name](...args); }
    catch (e) { toast(esc(errText(e)), "bad", 7000); throw e; }
  }

  // ---------------------------------------------------------------- navigation
  function showPage(name) {
    $$("#rail button[data-page]").forEach((b) => b.classList.toggle("active", b.dataset.page === name));
    $$("main .page").forEach((p) => p.classList.toggle("active", p.id === "page-" + name));
    if (name === "news") { $("#newsBadge").classList.add("hidden"); try { localStorage.setItem("newsSeen", (S && S.news[0] && S.news[0].date) || ""); } catch (e) {} }
  }
  $$("#rail button[data-page]").forEach((b) => b.addEventListener("click", () => showPage(b.dataset.page)));
  $("#btnMin").onclick = () => win.minimise();
  $("#btnClose").onclick = () => win.quit();

  // ---------------------------------------------------------------- hero slideshow
  const hero = { imgs: $$("#hero img"), cur: 0, idx: -1, timer: null, hold: 0 };
  function showPhoto(i) {
    const p = PHOTOS[(i + PHOTOS.length) % PHOTOS.length];
    hero.idx = PHOTOS.indexOf(p);
    const next = hero.imgs[1 - hero.cur], prev = hero.imgs[hero.cur];
    const swap = () => {
      next.classList.remove("drift"); void next.offsetWidth; next.classList.add("show", "drift");
      prev.classList.remove("show"); hero.cur = 1 - hero.cur;
    };
    if (next.getAttribute("src") === p.src && next.complete) swap();
    else { next.onload = () => { next.onload = null; swap(); }; next.src = p.src; }
    $("#credit").innerHTML = '<span class="cap">' + esc(p.caption) + '</span><span>·</span><span>фото: <a data-url="' + esc(p.page) + '">' +
      esc(p.author) + "</a>, " + esc(p.license) + "</span>";
    $$("#stripHome .st").forEach((g) => g.classList.toggle("on", g.dataset.id === p.station));
    // preload the following one
    const n = PHOTOS[(hero.idx + 1) % PHOTOS.length]; const im = new Image(); im.src = n.src;
  }
  function heroTick() { if (Date.now() < hero.hold) return; showPhoto(hero.idx + 1); }
  function heroStation(id, holdMs = 9000) {
    const i = PHOTOS.findIndex((p) => p.station === id);
    if (i >= 0 && i !== hero.idx) showPhoto(i);
    hero.hold = Date.now() + holdMs;
  }

  // ---------------------------------------------------------------- line profile
  function buildProfile(el, W, H, big) {
    const ns = "http://www.w3.org/2000/svg";
    const ground = big ? 34 : 22, top = ground + (big ? 22 : 16), bottom = H - (big ? 58 : 44);
    const maxD = 16, k = (bottom - top) / maxD;
    const mx = big ? 90 : 62, step = (W - 2 * mx) / (STATIONS.length - 1);
    const pts = STATIONS.map((s, i) => ({ s, x: mx + i * step, y: top + s.depth * k }));
    let d = "M" + pts[0].x + " " + pts[0].y;
    for (let i = 1; i < pts.length; i++) {
      const a = pts[i - 1], b = pts[i], c = (b.x - a.x) * 0.5;
      d += " C" + (a.x + c) + " " + a.y + " " + (b.x - c) + " " + b.y + " " + b.x + " " + b.y;
    }
    const first = pts[0], last = pts[pts.length - 1];
    let svg = '<svg class="profile" viewBox="0 0 ' + W + " " + H + '" xmlns="' + ns + '">';
    svg += '<line class="ground" x1="0" y1="' + ground + '" x2="' + W + '" y2="' + ground + '"/>';
    svg += '<text class="ground-label" x="0" y="' + (ground - 8) + '">поверхность</text>';
    pts.forEach((p) => { svg += '<line class="shaft" x1="' + p.x + '" y1="' + ground + '" x2="' + p.x + '" y2="' + (p.y - (big ? 30 : 26)) + '"/>'; });
    svg += '<path class="tunnel-ext" d="M' + (first.x - mx + 8) + " " + first.y + " H" + first.x + '"/>';
    svg += '<path class="tunnel-ext" d="M' + last.x + " " + last.y + " H" + (W - 8) + '"/>';
    svg += '<path class="tunnel-bg" d="' + d + '"/><path class="tunnel" d="' + d + '"/>';
    pts.forEach((p) => {
      const lines = big ? [p.s.name.length > 18 ? p.s.short.join(" ").replace("- ", "-") : p.s.name] : p.s.short;
      svg += '<g class="st" data-id="' + p.s.id + '">';
      svg += '<circle class="hit" cx="' + p.x + '" cy="' + p.y + '" r="26"/>';
      svg += '<text class="depth" x="' + p.x + '" y="' + (p.y - (big ? 16 : 14)) + '">−' + p.s.depth + " м</text>";
      svg += '<circle class="ring" cx="' + p.x + '" cy="' + p.y + '" r="7"/>';
      lines.forEach((t, j) => { svg += '<text class="name" x="' + p.x + '" y="' + (p.y + (big ? 30 : 26) + j * 14.5) + '">' + esc(t) + "</text>"; });
      svg += "</g>";
    });
    svg += "</svg>";
    el.innerHTML = svg;
    $$(".st", el).forEach((g) => {
      g.addEventListener("mouseenter", () => heroStation(g.dataset.id));
      g.addEventListener("click", () => { heroStation(g.dataset.id, 20000); if (big) showPage("home"); });
    });
  }

  function buildStations() {
    $("#stations").innerHTML = STATIONS.map((s, i) =>
      '<div class="st-card" data-id="' + s.id + '"><div class="ph" style="background-image:url(\'' + s.photo + '\')"><span class="num">' + (i + 1) + "</span></div>" +
      '<div class="body"><h4>' + esc(s.name) + "</h4><dl><dt>Глубина</dt><dd>" + s.depth + " м</dd><dt>Открыта</dt><dd>" + s.opened +
      "</dd></dl><p>" + esc(s.text) + "</p></div></div>").join("");
    $$("#stations .st-card").forEach((c) => c.addEventListener("click", () => { heroStation(c.dataset.id, 20000); showPage("home"); }));
  }

  function buildCredits() {
    $("#credits").innerHTML = PHOTOS.map((p) =>
      '<li><div class="th" style="background-image:url(\'' + p.src + '\')"></div><div><b>' + esc(p.caption) + "</b><small>" +
      '<a data-url="' + esc(p.page) + '">' + esc(p.author) + "</a> · " + esc(p.license) + " · Wikimedia Commons</small></div></li>").join("");
  }

  // ---------------------------------------------------------------- state rendering
  function render(s) {
    S = s;
    $("#railVersion").textContent = "v" + s.version;
    $("#aboutVersion").textContent = "лаунчер v" + s.version;
    $("#setVersion").textContent = "v" + s.version + (s.update.available ? " · доступна v" + s.update.version : " · актуальная");
    $("#btnSelfUpdate").classList.toggle("hidden", !s.update.available);
    $("#settingsBadge").classList.toggle("hidden", !s.update.available);
    $("#tbGame").classList.toggle("hidden", !s.game.running);

    // server header
    if (!$("#srvName").dataset.live) {
      $("#srvAddr").textContent = s.server.address || "адрес не задан — укажите его в настройках";
      $("#srvName").textContent = s.server.name || "Сервер";
    }

    // maps
    const sel = $("#mapSelect"), cur = sel.value;
    sel.innerHTML = s.maps.map((m) => '<option value="' + esc(m.name) + '"' + (m.installed ? "" : " disabled") + ">" + esc(m.title || m.name) + (m.installed ? "" : " — не скачана") + "</option>").join("");
    if (cur) sel.value = cur;

    renderChecks();
    renderPlay();

    // settings
    $("#setGmod").textContent = s.gmod.found ? s.gmod.path + "  ·  сборка " + (s.gmod.build || "?") + (s.gmod.branch ? " (" + s.gmod.branch + ")" : "") : "не найден — укажите папку GarrysMod";
    $("#setInst").textContent = s.instance.path + (s.instance.freeBytes ? "  ·  свободно " + fmtBytes(s.instance.freeBytes) : "");
    $("#setInstSize").textContent = s.instance.exists ? "занимает " + fmtBytes(s.instance.sizeBytes) + "; аддоны и сохранения не трогаются" : "копии пока нет";
    $$("[data-set]").forEach((el) => {
      if (document.activeElement === el) return;
      const v = s.settings[el.dataset.set];
      if (el.type === "checkbox") el.checked = !!v; else el.value = v ?? "";
    });

    // news
    $("#news").innerHTML = s.news.map((n) => {
      const cls = /патч/i.test(n.tag) ? "patch" : /карт/i.test(n.tag) ? "map" : "";
      return '<article><div class="meta"><span class="tag ' + cls + '">' + esc(n.tag) + "</span><span>" +
        esc(new Date(n.date).toLocaleDateString("ru-RU", { day: "numeric", month: "long", year: "numeric" })) +
        "</span></div><h3>" + esc(n.title) + "</h3><p>" + esc(n.text) + "</p></article>";
    }).join("") || '<p class="note">Новостей пока нет.</p>';
    let seen = ""; try { seen = localStorage.getItem("newsSeen") || ""; } catch (e) {}
    $("#newsBadge").classList.toggle("hidden", !s.news.length || s.news[0].date <= seen);
  }

  function renderChecks() {
    const s = S, li = [];
    const add = (kind, html, link) => li.push('<li class="' + kind + '">' + ICON[kind] + "<span>" + html + "</span>" + (link || "") + "</li>");
    if (!s.steam.found) add("bad", "Steam не найден");
    else if (!s.steam.running) add("warn", "Steam не запущен — запустится сам");
    const i = s.instance;
    switch (i.status) {
      case "ready": add("ok", "Копия игры · сборка <b>" + esc(i.build) + "</b>"); break;
      case "missing": add(s.patch.available ? "wait" : "bad", s.patch.available ? "Копия игры ещё не создана" : "Нет патча для сборки <b>" + esc(s.gmod.build) + "</b>"); break;
      case "sync": add("warn", "Steam обновил игру — копия обновится перед запуском"); break;
      case "stale": add("warn", "Патча для новой сборки пока нет — играем на <b>" + esc(i.build) + "</b>", '<a data-act="whyStale">Почему?</a>'); break;
      default: add("bad", esc(i.message || "Копия игры повреждена"), '<a data-act="repair">Починить</a>');
    }
    if (i.exists && i.patch) add("ok", "Патч 483k · <b>" + esc(i.patch) + "</b>");
    else if (s.patch.available) add("wait", "Патч 483k · <b>" + esc(s.patch.name) + "</b>");
    if (mode === "server" && SRV && SRV.online && SRV.vac && s.settings.insecure)
      add("bad", "Сервер с VAC: игра с патчем запускается с -insecure и к нему не подключится. Сервер нужно запускать с -insecure.");
    if (mode === "server" && SRV && !SRV.online && s.server.address) add("warn", "Сервер не отвечает");
    if (mode === "single" && s.addons.checked) {
      if (s.addons.missing.length) add("warn", "Аддоны Metrostroi · <b>" + s.addons.have + " из " + s.addons.total + "</b>", '<a data-act="collection">Подписаться</a>');
      else add("ok", "Аддоны Metrostroi · <b>" + s.addons.total + "</b>");
    }
    $("#checks").innerHTML = li.join("");
  }

  function renderPlay() {
    const s = S, b = $("#playBtn"), t = $("#playText");
    b.className = "play"; b.disabled = false; b.dataset.act = "play";
    const busy = task && !task.finished;
    if (s.game.running) { t.textContent = "Игра запущена"; b.disabled = true; }
    else if (busy) { t.textContent = "Подождите…"; b.disabled = true; }
    else if (!s.gmod.found) { t.textContent = "Указать Garry's Mod"; b.classList.add("amber"); b.dataset.act = "pickGmod"; }
    else if (s.instance.status === "missing" && !s.patch.available) { t.textContent = "Патч не готов"; b.disabled = true; }
    else if (s.instance.status === "missing") { t.textContent = "Установить"; b.classList.add("blue"); b.dataset.act = "setup"; }
    else if (s.instance.status === "sync") { t.textContent = "Обновить и играть"; b.classList.add("blue"); }
    else if (s.instance.status === "broken") { t.textContent = "Починить"; b.classList.add("amber"); b.dataset.act = "repair"; }
    else if (mode === "server" && !s.server.address) { t.textContent = "Указать сервер"; b.classList.add("amber"); b.dataset.act = "serverAddress"; }
    else t.textContent = mode === "server" ? "Играть" : "Начать игру";
  }

  // ---------------------------------------------------------------- server status
  let srvBusy = false;
  async function refreshServer() {
    if (srvBusy || !S) return;
    if (!S.server.address) {
      SRV = null; $("#srvDot").className = "dot off"; delete $("#srvName").dataset.live;
      $("#srvPlayers").innerHTML = "–<small> / –</small>"; $("#srvMap").textContent = "—"; return;
    }
    srvBusy = true;
    $("#srvRefresh").classList.add("spin");
    try {
      const r = await api.QueryServer();
      SRV = r; renderChecks();
      $("#srvDot").className = "dot " + (r.online ? "on" : "off");
      if (r.online) {
        $("#srvName").textContent = r.name || S.server.name; $("#srvName").dataset.live = "1";
        $("#srvPlayers").innerHTML = r.players + "<small> / " + r.maxPlayers + "</small>";
        $("#srvMap").textContent = r.map;
        $("#srvAddr").textContent = r.address + " · " + (r.ping < 1 ? "<1" : r.ping) + " мс";
      } else {
        $("#srvPlayers").innerHTML = "–<small> / –</small>"; $("#srvMap").textContent = r.error ? "не отвечает" : "выключен";
        $("#srvAddr").textContent = r.address || S.server.address;
      }
    } catch (e) { $("#srvDot").className = "dot off"; SRV = null; }
    finally { srvBusy = false; $("#srvRefresh").classList.remove("spin"); }
  }

  // ---------------------------------------------------------------- tasks / progress
  function onTask(ev) {
    task = ev;
    const pr = $("#progress"), bar = $("#progBar");
    if (ev.finished) {
      pr.classList.add("hidden");
      if (ev.error) {
        if (dialogKind === "task") renderTaskDialog(ev); else toast(esc(ev.error), "bad", 9000);
      } else if (dialogKind === "task") {
        renderTaskDialog(ev);
        setTimeout(() => { if (dialogKind === "task" && task && task.finished && !task.error) closeDialog(); }, 1100);
      }
      api.GetState().then(render);
      return;
    }
    pr.classList.remove("hidden");
    const pct = ev.total ? Math.min(100, (ev.done / ev.total) * 100) : 0;
    bar.classList.toggle("indet", !ev.total);
    $("i", bar).style.width = pct + "%";
    const stepLabel = ev.steps && ev.steps[ev.step] ? ev.steps[ev.step].label : ev.title;
    $("#progText").textContent = stepLabel || "";
    $("#progNum").textContent = ev.total ? (ev.unit === "bytes" ? fmtBytes(ev.done) + " из " + fmtBytes(ev.total) : Math.round(pct) + "%") : "";
    if (dialogKind === "task") renderTaskDialog(ev);
    if (S) renderPlay();
  }

  // ---------------------------------------------------------------- dialogs
  function openDialog(kind, html, photo) {
    dialogKind = kind;
    $("#dlgHead").style.backgroundImage = "url('" + (photo || "assets/photos/zn_2025.jpg") + "')";
    $("#dlgBody").innerHTML = html;
    $("#overlay").classList.add("show");
  }
  function closeDialog() { dialogKind = null; $("#overlay").classList.remove("show"); }

  function setupDialog() {
    const s = S, i = s.instance;
    const short = i.freeBytes && i.freeBytes < i.needBytes * 1.1;
    openDialog("setup",
      "<h3>Подготовка к первому запуску</h3>" +
      "<p>Лаунчер создаст отдельную копию Garry's Mod и поставит на неё патч больших карт. Steam-версия игры останется как есть.</p>" +
      '<dl class="kv">' +
      "<dt>Garry's Mod</dt><dd>" + esc(s.gmod.path) + "<br><small class=\"note\">сборка " + esc(s.gmod.build) + "</small></dd><dd></dd>" +
      "<dt>Папка копии</dt><dd>" + esc(i.path) + "</dd><dd><button class=\"btn\" data-act=\"pickInstance\">Изменить</button></dd>" +
      "<dt>Нужно места</dt><dd>" + fmtBytes(i.needBytes) + " · свободно " + fmtBytes(i.freeBytes) + "</dd><dd></dd>" +
      "<dt>Патч</dt><dd>" + esc(s.patch.name) + "</dd><dd></dd>" +
      "</dl>" +
      (short ? '<div class="err">На диске мало места. Выберите другую папку.</div>' : "") +
      (!s.steam.running ? '<div class="note" style="margin-top:12px">Steam не запущен — для игры он понадобится, лаунчер запустит его сам.</div>' : "") +
      '<div class="actions"><button class="btn" data-act="close">Позже</button><button class="btn primary" data-act="prepare"' + (short ? " disabled" : "") + ">Создать копию</button></div>",
      "assets/photos/bridge_autumn.jpg");
  }

  function renderTaskDialog(ev) {
    const steps = ev.steps || [];
    const html = "<h3>" + esc(ev.title || "Подготовка") + "</h3>" +
      '<ul class="steps">' + steps.map((st, i) => {
        const cls = ev.error && i === ev.step ? "fail" : i < ev.step || ev.finished && !ev.error ? "done" : i === ev.step ? "run" : "";
        let extra = "";
        if (i === ev.step && !ev.finished && ev.total) extra = ev.unit === "bytes" ? fmtBytes(ev.done) + " / " + fmtBytes(ev.total) : Math.round(ev.done / ev.total * 100) + "%";
        return '<li class="' + cls + '"><span class="ic">' + ICON.check + "</span><span>" + esc(st.label) + "</span><small>" + extra + "</small></li>";
      }).join("") + "</ul>" +
      (ev.total && !ev.finished ? '<div class="bar"><i style="width:' + Math.min(100, ev.done / ev.total * 100) + '%"></i></div>' : "") +
      (ev.text && !ev.finished ? '<div class="note" style="margin-top:8px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">' + esc(ev.text) + "</div>" : "") +
      (ev.error ? '<div class="err">' + esc(ev.error) + "</div>" : "") +
      '<div class="actions">' + (ev.finished ? '<button class="btn primary" data-act="close">' + (ev.error ? "Закрыть" : "Готово") + "</button>"
        : '<button class="btn" data-act="cancel">Отменить</button>') + "</div>";
    $("#dlgBody").innerHTML = html;
  }

  function confirmDialog(title, text, okText, danger) {
    return new Promise((res) => {
      openDialog("confirm", "<h3>" + esc(title) + "</h3><p>" + text + "</p>" +
        '<div class="actions"><button class="btn" data-c="0">Отмена</button><button class="btn ' + (danger ? "danger" : "primary") + '" data-c="1">' + esc(okText) + "</button></div>",
        "assets/photos/bridge_savin.jpg");
      $$("#dlgBody [data-c]").forEach((b) => b.onclick = () => { closeDialog(); res(b.dataset.c === "1"); });
    });
  }

  // ---------------------------------------------------------------- actions
  const actions = {
    async play() {
      const m = mode === "single" ? $("#mapSelect").value : "";
      await call("Play", mode, m);
      if (S && S.settings.closeOnLaunch && win.isApp()) setTimeout(() => win.quit(), 1500);
    },
    setup() { setupDialog(); },
    serverAddress() { showPage("settings"); const i = $('[data-set="serverAddress"]'); setTimeout(() => { i.focus(); i.scrollIntoView({ block: "center" }); }, 350); },
    async prepare() { openDialog("task", "<h3>Подготовка</h3>", "assets/photos/zn_train.jpg"); renderTaskDialog({ title: "Подготовка копии игры", steps: [], step: 0 }); await call("Prepare"); },
    async repair() { openDialog("task", "<h3>Проверка</h3>", "assets/photos/mp_arch.jpg"); renderTaskDialog({ title: "Проверка копии игры", steps: [], step: 0 }); await call("Repair"); },
    cancel() { api.CancelTask(); },
    close() { closeDialog(); },
    async pickGmod() { render(await call("PickFolder", "gmod")); },
    async pickInstance() { render(await call("PickFolder", "instance")); if (dialogKind === "setup") setupDialog(); },
    openInstance() { api.OpenFolder("instance"); },
    collection() { api.OpenURL("steam://url/CommunityFilePage/" + S.addons.collection); },
    async logs() {
      const p = await call("CollectLogs");
      toast("Отчёт сохранён:<br><b>" + esc(p) + "</b>", "ok", 8000); api.OpenFolder("reports");
    },
    async removeInstance() {
      if (!S.instance.exists) return toast("Копии игры нет", "warn");
      const ok = await confirmDialog("Удалить копию игры?", "Будет удалена папка <b>" + esc(S.instance.path) + "</b> (" + fmtBytes(S.instance.sizeBytes) +
        "). Аддоны, карты, сохранения и Garry's Mod в Steam не трогаются — на них в копии только ссылки.", "Удалить", true);
      if (ok) { await call("RemoveInstance"); render(await api.GetState()); toast("Копия игры удалена"); }
    },
    async checkUpdates() {
      const s = await call("CheckUpdates"); render(s);
      toast(s.update.available ? "Доступна версия " + esc(s.update.version) : "Установлена последняя версия", s.update.available ? "warn" : "ok");
    },
    async selfUpdate() { toast("Скачиваю обновление…"); await call("SelfUpdate"); },
    whyStale() {
      openDialog("info", "<h3>Garry's Mod обновился</h3><p>" + esc(S.instance.message || "") + "</p><p>Патч переносится на каждую новую сборку вручную. Как только он выйдет, лаунчер скачает его сам и обновит копию. До тех пор играйте на сохранённой копии — сервер остаётся на той же сборке.</p>" +
        '<div class="actions"><button class="btn primary" data-act="close">Понятно</button></div>', "assets/photos/train_zaelts.jpg");
    },
  };
  document.addEventListener("click", (e) => {
    const a = e.target.closest("[data-act]");
    if (a && !a.disabled && actions[a.dataset.act]) { e.preventDefault(); actions[a.dataset.act]().catch?.(() => {}); return; }
    const u = e.target.closest("[data-url]");
    if (u) { e.preventDefault(); api.OpenURL(u.dataset.url); }
  });
  $("#srvRefresh").onclick = refreshServer;
  $$("#modeSeg button").forEach((b) => b.addEventListener("click", () => {
    mode = b.dataset.mode;
    $$("#modeSeg button").forEach((x) => x.classList.toggle("on", x === b));
    $("#serverBox").classList.toggle("hidden", mode !== "server");
    $("#singleBox").classList.toggle("hidden", mode !== "single");
    if (S) { renderChecks(); renderPlay(); }
  }));
  $$("[data-set]").forEach((el) => el.addEventListener("change", async () => {
    const v = el.type === "checkbox" ? el.checked : el.value.trim();
    render(await call("SaveSettings", { [el.dataset.set]: v }));
    if (el.dataset.set === "serverAddress") { delete $("#srvName").dataset.live; refreshServer(); }
  }));

  // ---------------------------------------------------------------- boot
  onEvent("task", onTask);
  onEvent("state", render);
  onEvent("game", (g) => {
    if (S) { S.game.running = g.running; render(S); }
    if (!g.running && g.code) toast("Игра закрылась с кодом " + g.code + ". Если это вылет — «Настройки → Отчёт для разработчиков».", "warn", 9000);
  });

  buildProfile($("#stripHome"), 640, 146, false);
  buildProfile($("#stripBig"), 980, 210, true);
  buildStations(); buildCredits();
  showPhoto(0);
  hero.timer = setInterval(heroTick, 9000);

  api.GetState().then((s) => {
    render(s);
    refreshServer(); setInterval(refreshServer, 30000);
    const pg = (location.hash.match(/page=(\w+)/) || [])[1]; if (pg) showPage(pg);
    if (/dialog=setup/.test(location.hash)) setupDialog();
    if (/dialog=task/.test(location.hash)) actions.prepare();
    if (/mode=single/.test(location.hash)) $('#modeSeg [data-mode="single"]').click();
  });
})();
