// Bridge to the Go side (Wails binds methods of main.App on window.go.main.App and events on window.runtime).
// Opened in a plain browser the page runs against a mock, so the design can be worked on without the app;
// the mock scenario is picked with the URL hash: #missing (default), #ready, #stale, #game, #vac, #update, #noaddr.
(function () {
  const go = () => window.go && window.go.main && window.go.main.App;

  // ---------------- mock ----------------
  const listeners = {};
  const emit = (ev, data) => (listeners[ev] || []).forEach((fn) => fn(data));
  const scenario = (location.hash.match(/#(\w+)/) || [])[1] || "missing";
  const GB = 1024 ** 3;

  const mock = {
    s: {
      version: "1.0.0",
      steam: { found: true, running: true, path: "D:\\steam" },
      gmod: { found: true, path: "D:\\steam\\steamapps\\common\\GarrysMod", build: "27128702", branch: "public", state: "stock" },
      instance: { path: "D:\\NSKMetro\\game", exists: false, status: "missing", build: "", patch: "", sizeBytes: 0, freeBytes: 212 * GB, needBytes: 1.7 * GB, message: "" },
      patch: { available: true, name: "2026-12-03-public", note: "GMod 483k + raised limits + static props 524288 (public, Steam build 27128702)" },
      addons: { checked: true, have: 36, total: 37, missing: [{ id: "2251498001", title: "Metrostroi NSK pack" }], collection: "2252191851" },
      server: { name: "Novosibirsk Metrostroi", address: "203.0.113.10:27015" },
      maps: [{ name: "gm_metro_nsk_line_2_v7_line", title: "Дзержинская линия (v7)", installed: true }],
      settings: { windowed: false, resolution: "", noVideo: true, singleMaxPlayers: "1", extraArgs: "", closeOnLaunch: false, serverAddress: "", insecure: true, gmodPath: "", instancePath: "" },
      game: { running: false },
      update: { available: false, version: "", notes: "" },
      news: [
        { date: "2026-12-05", tag: "Лаунчер", title: "Первый выпуск лаунчера", text: "Отдельная копия игры с патчем, запуск на сервер в один клик, профиль линии и фотографии станций." },
        { date: "2026-12-05", tag: "Карта", title: "Дзержинская линия v7: тоннели и оптимизация", text: "Пути от Площади Гарина-Михайловского до Золотой Нивы.\nЗакрыт разрыв пути после Берёзовой рощи.\nОболочка вдоль тоннелей и areaportal'ы — станции за поворотами больше не рисуются." },
        { date: "2026-12-04", tag: "Патч", title: "Патч 1.5.5-public.5", text: "Порт на обновление Garry's Mod от 3 декабря. Исправлены камера и транспорт (GetProp — Invalid input)." },
      ],
      busy: false,
    },
    init() {
      const s = this.s;
      if (scenario !== "missing") {
        Object.assign(s.instance, { exists: true, status: "ready", build: "27128702", patch: "2026-12-03-public", sizeBytes: 1.68 * GB });
      }
      if (scenario === "stale") {
        s.gmod.build = "27301144"; s.patch.available = false;
        Object.assign(s.instance, { status: "stale", message: "Garry's Mod обновился до сборки 27301144, патча для неё пока нет. Игра запускается с сохранённой копией сборки 27128702." });
      }
      if (scenario === "game") s.game.running = true;
      if (scenario === "noaddr") s.server.address = "";
      if (scenario === "update") Object.assign(s.update, { available: true, version: "1.0.1", notes: "Исправления" });
    },
    async GetState() { return structuredClone(this.s); },
    async RefreshState() { return this.GetState(); },
    async QueryServer() {
      await sleep(450);
      return { online: true, name: "Novosibirsk Metrostroi · Дзержинская линия", map: "gm_metro_nsk_line_2_v7_line", players: 3, maxPlayers: 20, ping: 34, vac: scenario === "vac", address: this.s.server.address };
    },
    async SaveSettings(set) { Object.assign(this.s.settings, set); return this.GetState(); },
    async PickFolder(which) { return this.GetState(); },
    async OpenFolder() {}, async OpenURL(u) { window.open(u, "_blank"); },
    async CancelTask() { this.cancel = true; },
    async Prepare() { return this.runTask("prepare"); },
    async Repair() { return this.runTask("repair"); },
    async RemoveInstance() {
      Object.assign(this.s.instance, { exists: false, status: "missing", sizeBytes: 0 }); emit("state", structuredClone(this.s));
    },
    async CollectLogs() { await sleep(600); return "D:\\NSKMetro\\reports\\nskmetro-report-20261205-1830.zip"; },
    async CheckUpdates() { await sleep(500); return this.GetState(); },
    async SelfUpdate() {},
    async Play(mode, map) {
      if (this.s.instance.status === "missing" || this.s.instance.status === "sync") await this.runTask("prepare");
      emit("task", { id: "launch", title: "Запуск", text: "Запуск Garry's Mod…", done: 0, total: 0, finished: false });
      await sleep(900);
      emit("task", { id: "launch", title: "Запуск", text: "", finished: true });
      this.s.game.running = true; emit("game", { running: true });
      setTimeout(() => { this.s.game.running = false; emit("game", { running: false, code: 0 }); }, 7000);
    },
    async runTask(kind) {
      const steps = [
        { key: "check", label: "Проверка Garry's Mod в Steam" },
        { key: "copy", label: "Копирование файлов игры" },
        { key: "link", label: "Ссылки на аддоны, кэш и контент" },
        { key: "patch", label: "Патч 483k" },
        { key: "extras", label: "Карты и дополнения" },
      ];
      const total = 1.68 * GB;
      for (let i = 0; i < steps.length; i++) {
        const st = steps[i];
        if (st.key === "copy") {
          for (let d = 0; d <= total; d += total / 40) {
            emit("task", { id: kind, title: "Подготовка копии игры", steps, step: i, text: "garrysmod\\garrysmod_00" + (d / total * 3 | 0) + ".vpk", done: d, total, unit: "bytes", finished: false });
            await sleep(60);
          }
        } else {
          emit("task", { id: kind, title: "Подготовка копии игры", steps, step: i, text: st.label, done: 0, total: 0, finished: false });
          await sleep(500);
        }
      }
      Object.assign(this.s.instance, { exists: true, status: "ready", build: this.s.gmod.build, patch: this.s.patch.name, sizeBytes: total });
      emit("task", { id: kind, title: "Подготовка копии игры", steps, step: steps.length, finished: true });
      emit("state", structuredClone(this.s));
    },
  };
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  mock.init();

  // ---------------- public api ----------------
  window.api = new Proxy({}, {
    get(_, name) {
      return (...args) => {
        const g = go();
        if (g) return g[name](...args);
        if (!mock[name]) return Promise.reject(new Error("no mock for " + String(name)));
        return mock[name](...args);
      };
    },
  });
  window.onEvent = (ev, fn) => {
    if (window.runtime && window.runtime.EventsOn) return window.runtime.EventsOn(ev, fn);
    (listeners[ev] = listeners[ev] || []).push(fn);
  };
  window.win = {
    minimise() { window.runtime ? window.runtime.WindowMinimise() : null; },
    quit() { window.runtime ? window.runtime.Quit() : window.close(); },
    isApp() { return !!go(); },
  };
})();
