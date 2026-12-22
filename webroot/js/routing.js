// Routing Toggles — one factory instead of six copy-pasted handlers
function bindConfigToggle(id, key, msgOn, msgOff) {
  const el = $(id);
  if (!el) return;
  el.addEventListener("change", async (e) => {
    const targetEl = e.target;
    const val = targetEl.checked;
    if (busy) {
      targetEl.checked = !val;
      return;
    }
    busy = true;
    haptic(8);
    try {
      state = await api("setConfig", { [key]: val });
      toast(val ? msgOn : msgOff);
    } catch (err) {
      targetEl.checked = !val;
      toast(err.message);
    } finally {
      busy = false;
    }
    render();
  });
}

bindConfigToggle("swCFPriority", "cfPriority",
  "Приоритет Cloudflare включён", "Приоритет Cloudflare выключен");
bindConfigToggle("swCFBalance", "cfBalance",
  "Балансировка доменов включена", "Балансировка доменов выключена");
bindConfigToggle("swDoH", "dohEnabled",
  "Защищенный Multi-DoH включен", "Multi-DoH выключен");
bindConfigToggle("swH2Media", "h2MediaEnabled",
  "HTTP/2 ускорение медиа включено", "HTTP/2 ускорение медиа выключено");
bindConfigToggle("swMediaQueue", "mediaQueue",
  "Очередь медиа включена", "Очередь медиа выключена");
bindConfigToggle("swMediaDirectDNS", "mediaDirectDNS",
  "Прямой WSS через DNS включён", "Прямой WSS через DNS выключен");
bindConfigToggle("swForceTestDC", "forceTestDc",
  "Тестовые DC Telegram форсированы", "Тестовые DC отключены");
bindConfigToggle("swDC203", "dc203DirectTcp",
  "Прямой TCP CDN203 включен", "Прямой TCP CDN203 отключен");
bindConfigToggle("swZoneSNI", "zoneSni",
  "Zone SNI (скрытие kws в SNI) включен", "Zone SNI выключен");

// Exposed dropdowns persist only their own field without committing unsaved text drafts
function bindConfigSelect(id, key, parseVal, formatMsg) {
  const el = $(id);
  if (!el) return;
  el.addEventListener("change", async () => {
    const prev = state ? state[key] : undefined;
    const val = parseVal(el.value);
    if (busy) {
      if (prev !== undefined) el.value = String(prev);
      return;
    }
    busy = true;
    haptic(8);
    try {
      state = await api("setConfig", { [key]: val });
      toast(formatMsg(val));
    } catch (err) {
      if (prev !== undefined) el.value = String(prev);
      toast(err.message);
    } finally {
      busy = false;
    }
    render();
  });
}

bindConfigSelect("selectPoolSize", "poolSize",
  (v) => parseInt(v, 10),
  (v) => v > 0 ? `Пул WSS: ${v} на DC` : "Пул WSS отключён");
bindConfigSelect("selectTLSEvasion", "tlsEvasion",
  (v) => String(v),
  () => "Стратегия обхода DPI обновлена");

// Save Routing Settings
$("saveConfigBtn").addEventListener("click", async () => {
  if (busy) return;
  haptic(18);
  const saveBtn = $("saveConfigBtn");
  const customCFDomain = ($("inputCustomDomain").value || "").trim();
  const customCFWorker = ($("inputCustomWorker").value || "").trim();
  const dcOverrides = ($("inputDCOverrides").value || "").trim();
  const cfPriority = $("swCFPriority").checked;
  const cfBalance = $("swCFBalance").checked;
  const dohEnabled = $("swDoH") ? $("swDoH").checked : true;
  const h2MediaEnabled = $("swH2Media") ? $("swH2Media").checked : false;
  const forceTestDc = $("swForceTestDC") ? $("swForceTestDC").checked : false;
  const dc203DirectTcp = $("swDC203") ? $("swDC203").checked : true;
  const zoneSni = $("swZoneSNI") ? $("swZoneSNI").checked : true;
  const poolSize = $("selectPoolSize") ? parseInt($("selectPoolSize").value, 10) : 2;
  const tlsEvasion = $("selectTLSEvasion") ? $("selectTLSEvasion").value : "auto";

  busy = true;
  if (saveBtn) saveBtn.disabled = true;
  try {
    state = await api("setConfig", { customCFDomain, customCFWorker, dcOverrides, cfPriority, cfBalance, dohEnabled, h2MediaEnabled, forceTestDc, dc203DirectTcp, zoneSni, poolSize, tlsEvasion });
    toast("Настройки успешно сохранены");
  } catch (e) {
    toast(e.message);
  } finally {
    busy = false;
    if (saveBtn) saveBtn.disabled = false;
    render();
  }
});

// Quick Presets Handlers
const ROUTING_PRESETS = [
  {
    id: "btnPresetEco",
    label: "Энергосбережение",
    cfg: {
      cfPriority: false, cfBalance: false, dohEnabled: true, h2MediaEnabled: false,
      dc203DirectTcp: true, zoneSni: true, poolSize: 1, tlsEvasion: "auto"
    }
  },
  {
    id: "btnPresetTurbo",
    label: "Турбо / Медиа",
    cfg: {
      cfPriority: true, cfBalance: true, dohEnabled: true, h2MediaEnabled: true,
      dc203DirectTcp: true, zoneSni: true, poolSize: 4, tlsEvasion: "auto"
    }
  },
  {
    id: "btnPresetBypass",
    label: "Анти-блокировка",
    cfg: {
      cfPriority: true, cfBalance: true, dohEnabled: true, h2MediaEnabled: false,
      dc203DirectTcp: true, zoneSni: true, poolSize: 2, tlsEvasion: "split"
    }
  }
];

function syncPresetActiveState() {
  if (!state) return;
  for (const p of ROUTING_PRESETS) {
    const btn = $(p.id);
    if (!btn) continue;
    const c = p.cfg;
    const pool = typeof state.poolSize === "number" ? state.poolSize : 2;
    const tls = state.tlsEvasion || "auto";
    const dc203 = state.dc203DirectTcp !== undefined ? !!state.dc203DirectTcp : true;
    const zone = state.zoneSni !== undefined ? !!state.zoneSni : true;
    const match = !!state.cfPriority === c.cfPriority &&
      !!state.cfBalance === c.cfBalance &&
      !!state.dohEnabled === c.dohEnabled &&
      !!state.h2MediaEnabled === c.h2MediaEnabled &&
      dc203 === c.dc203DirectTcp &&
      zone === c.zoneSni &&
      pool === c.poolSize &&
      tls === c.tlsEvasion;
    btn.classList.toggle("active", match);
    btn.setAttribute("aria-pressed", match ? "true" : "false");
  }
}

async function applyRoutingPreset(name, cfg) {
  if (busy) return;
  haptic(16);
  busy = true;
  try {
    state = await api("setConfig", cfg);
    toast("Профиль «" + name + "» применён!");
    if ($("swCFPriority")) $("swCFPriority").checked = !!cfg.cfPriority;
    if ($("swCFBalance")) $("swCFBalance").checked = !!cfg.cfBalance;
    if ($("swDoH")) $("swDoH").checked = !!cfg.dohEnabled;
    if ($("swH2Media")) $("swH2Media").checked = !!cfg.h2MediaEnabled;
    if ($("swDC203") && cfg.dc203DirectTcp !== undefined) $("swDC203").checked = !!cfg.dc203DirectTcp;
    if ($("swZoneSNI") && cfg.zoneSni !== undefined) $("swZoneSNI").checked = !!cfg.zoneSni;
    if ($("selectPoolSize") && cfg.poolSize) $("selectPoolSize").value = String(cfg.poolSize);
    if ($("selectTLSEvasion") && cfg.tlsEvasion) $("selectTLSEvasion").value = String(cfg.tlsEvasion);
  } catch (err) {
    toast("Ошибка: " + err.message);
  } finally {
    busy = false;
    render();
  }
}

for (const preset of ROUTING_PRESETS) {
  const btn = $(preset.id);
  if (btn) {
    btn.addEventListener("click", () => applyRoutingPreset(preset.label, preset.cfg));
  }
}

function setBtnLabel(btn, text) {
  if (!btn) return;
  const lbl = btn.querySelector(".btn-label");
  if (lbl) {
    lbl.textContent = text;
  } else {
    btn.textContent = text;
  }
}

// Network Latency Measurement Handler
if ($("btnTestLatency")) {
  $("btnTestLatency").addEventListener("click", async () => {
    const btn = $("btnTestLatency");
    const container = $("latencyResults");
    const prog = $("rtt-progress");
    const card = btn ? btn.closest(".rtt-card") : null;
    if (!container) return;
    haptic(12);
    btn.disabled = true;
    setBtnLabel(btn, "Замер…");
    if (prog) prog.classList.add("active");
    if (card) card.setAttribute("aria-busy", "true");
    container.innerHTML = '<div class="latency-running">Выполняется замер RTT до узлов…</div>';

    try {
      const renderLatencyRows = (rows) => {
        if (!rows.length) {
          container.innerHTML = '<div class="latency-empty bad">Нет данных пинга</div>';
          return;
        }
        let html = "";
        for (const row of rows) {
          const msMatch = /(\d+)\s*ms/.exec(row.val);
          let badgeCls = "neutral";
          if (msMatch) {
            const ms = parseInt(msMatch[1], 10);
            if (ms < 70) {
              badgeCls = "ok";
            } else if (ms < 160) {
              badgeCls = "warn";
            } else {
              badgeCls = "bad";
            }
          } else if (row.val.indexOf("timeout") >= 0 || row.val.indexOf("❌") >= 0 || row.err) {
            badgeCls = "bad";
          }
          html += '<div class="latency-row">' +
                  '<span class="latency-host">' + esc(row.host) + '</span>' +
                  '<span class="latency-badge ' + badgeCls + '">' + esc(row.val) + '</span>' +
                  '</div>';
        }
        container.innerHTML = html;
      };

      if (hasBridge()) {
        const res = await kexec("sh /data/adb/modules/teleweb/action.sh ping 2>/dev/null || sh /data/adb/modules_update/teleweb/action.sh ping 2>/dev/null");
        const raw = (res.stdout || "").trim();
        const lines = raw.split("\n").filter(l => l.indexOf("===") < 0 && l.trim().length > 0);
        const rows = [];
        for (const line of lines) {
          const parts = line.trim().split(/\s+/);
          if (parts.length >= 2) rows.push({ host: parts[0], val: parts.slice(1).join(" ") });
        }
        renderLatencyRows(rows);
      } else {
        const targets = ["web.telegram.org"];
        if (state && state.customCFWorker) targets.push(state.customCFWorker);
        if (state && state.customCFDomain) targets.push(state.customCFDomain);
        const probes = await Promise.all(targets.slice(0, 3).map(async (target) => {
          try {
            const p = await api("cftest", { target });
            if (p && (p.reachable || p.ok)) {
              const pop = p.pop ? ` (${p.pop})` : "";
              return { host: p.host || target, val: `${p.latency_ms} ms${pop}` };
            }
            return { host: target, val: `❌ ${(p && p.error) ? "ошибка" : "timeout"}`, err: true };
          } catch (_) {
            return { host: target, val: "❌ ошибка", err: true };
          }
        }));
        renderLatencyRows(probes);
      }
    } catch (err) {
      container.innerHTML = '<div class="latency-empty bad">' + esc(err.message || "Ошибка замера") + '</div>';
    } finally {
      if (card) card.removeAttribute("aria-busy");
      if (prog) prog.classList.remove("active");
      btn.disabled = false;
      setBtnLabel(btn, "Замер RTT");
    }
  });
}

if ($("btnNetRenew")) {
  $("btnNetRenew").addEventListener("click", async () => {
    const btn = $("btnNetRenew");
    const prog = $("rtt-progress");
    const card = btn ? btn.closest(".rtt-card") : null;
    haptic(15);
    btn.disabled = true;
    setBtnLabel(btn, "Смена IP…");
    if (card) card.setAttribute("aria-busy", "true");
    if (prog) prog.classList.add("active");
    toast("Запрос смены IP от вышки сотовой связи…");
    try {
      let res;
      if (hasBridge()) {
        res = await kexec("sh /data/adb/modules/teleweb/action.sh net-renew 2>/dev/null || sh /data/adb/modules_update/teleweb/action.sh net-renew 2>/dev/null");
      } else {
        const r = await fetch("/api", { method: "POST", body: b64(JSON.stringify({ cmd: "netRenew" })) });
        res = await r.json();
      }
      const out = (res.stdout || res.output || (res.data && res.data.output) || "").trim();
      const apiOK = res && !res.error && (hasBridge() ? res.errno === 0 : !!(res.ok && (!res.data || res.data.ok !== false)));
      if (out.indexOf("успешно") >= 0 || out.indexOf("Новый IP") >= 0 || apiOK) {
        toast("Внешний IP мобильной сети обновлён! ✅");
      } else if (res.error || (res.data && res.data.error)) {
        toast("Ошибка: " + (res.error || res.data.error));
      } else {
        toast("Не удалось сменить IP сотовой сети");
      }
    } catch (e) {
      toast("Ошибка: " + (e.message || "сбой"));
    } finally {
      if (card) card.removeAttribute("aria-busy");
      if (prog) prog.classList.remove("active");
      btn.disabled = false;
      setBtnLabel(btn, "Сменить IP");
    }
  });
}
