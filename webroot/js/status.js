// App State
let state = null;
let busy = false;
let refreshing = false;
let appsListSignature = "";
let lastLogRendered = null;
let statusPollCount = 0;

function setTextIfChanged(el, text) {
  if (el && el.textContent !== text) el.textContent = text;
}

function setClassIfChanged(el, cls) {
  if (el && el.className !== cls) el.className = cls;
}

// UI Rendering
function render() {
  const activePage = typeof currentPage === "string" ? currentPage : "control";

  if (!state) {
    const heroCard = $("hero-card");
    const heroState = $("hero-state");
    const heroSub = $("hero-sub");
    const heroToggleLabel = $("hero-toggle-label");
    setClassIfChanged(heroCard, "hero");
    setTextIfChanged(heroState, "Опрос службы…");
    setTextIfChanged(heroSub, "Соединение с демоном tgws…");
    setTextIfChanged(heroToggleLabel, "Запустить");
    return;
  }

  renderStealthUI();

  if (activePage === "control") {
    const heroCard = $("hero-card");
    const heroState = $("hero-state");
    const heroSub = $("hero-sub");
    const heroToggleLabel = $("hero-toggle-label");

    const on = !!state.enabled;
    const running = !!state.running;

    // Detected telegram clients
    const apps = (state.apps || []).map(a => a.name).filter((v, i, arr) => arr.indexOf(v) === i);
    const appLabel = apps.length ? " · " + apps.join(", ") : "";

    let heroCls = "hero";
    if (!on) {
      setTextIfChanged(heroState, "Обход выключен");
      setTextIfChanged(heroSub, "Нажмите «Запустить» для активации WSS обхода");
      setTextIfChanged(heroToggleLabel, "Запустить");
    } else if (!running) {
      setTextIfChanged(heroState, "Служба не запущена");
      setTextIfChanged(heroSub, "Перехватчик tgws остановлен в системе");
      heroCls = "hero bad";
      setTextIfChanged(heroToggleLabel, "Запустить");
    } else if ((state.ws || 0) > 0) {
      setTextIfChanged(heroState, "WebSocket активен");
      setTextIfChanged(heroSub, "DC1–DC5 · CDN203 в эфире" + appLabel);
      heroCls = "hero running";
      setTextIfChanged(heroToggleLabel, "Остановить");
    } else if ((state.fail || 0) > 0) {
      setTextIfChanged(heroState, "Ошибки соединения");
      setTextIfChanged(heroSub, "Перехват активен, сбои подключения к Cloudflare");
      heroCls = "hero bad";
      setTextIfChanged(heroToggleLabel, "Остановить");
    } else {
      setTextIfChanged(heroState, "Ожидание трафика");
      setTextIfChanged(heroSub, "Перехват активен · откройте Telegram" + appLabel);
      heroCls = "hero running";
      setTextIfChanged(heroToggleLabel, "Остановить");
    }
    setClassIfChanged(heroCard, heroCls);

    // Quick stats
    setTextIfChanged($("stat-active"), String(state.active || 0));
    setTextIfChanged($("stat-mem"), formatBytes(state.memNowBytes || 0));
    setTextIfChanged($("stat-peak"), formatBytes(state.memPeakBytes || 0));
    // DC Matrix
    const dc = state.dc || {};
    DCS.forEach(([id]) => {
      const el = $("dc" + id);
      if (!el) return;
      const n = dc[id] || 0;
      setTextIfChanged(el.querySelector("em"), String(n));
      el.classList.toggle("live", n > 0);
    });

    setTextIfChanged($("meta-active"), String(state.active || 0));
    setTextIfChanged($("meta-ws"), String(state.ws || 0));

    // Telegram Apps List — rebuilt only when the app set actually changes:
    // avoid JSON-serializing large base64 icons on every 3s poll tick.
    const appsList = $("appsList");
    const appsSignature = (state.apps || []).map(a =>
      `${a.uid || 0}:${a.pkg || ""}:${a.name || ""}:${a.iconMonet ? a.iconMonet.length : 0}:${a.iconNormal ? a.iconNormal.length : 0}`
    ).join("|");
    if (appsList && appsSignature !== appsListSignature) {
      appsListSignature = appsSignature;
      appsList.innerHTML = "";
      if (!state.apps || state.apps.length === 0) {
        appsList.innerHTML = `
          <div class="list-item">
            <span class="li-icon"><svg class="icon s20" aria-hidden="true"><use href="#i-apps"/></svg></span>
            <span class="li-text">
              <span class="li-primary">Ожидание трафика Telegram</span>
            </span>
          </div>
        `;
      } else {
        state.apps.forEach(app => {
          const item = document.createElement("div");
          item.className = "list-item";
          let iconHtml = "";
          // Forced Monet-themed icon display
          if (app.iconMonet) {
            iconHtml = `<div class="app-ico-wrap monet"><img class="app-ico-img" src="${esc(app.iconMonet)}" alt=""></div>`;
          } else if (app.iconNormal) {
            iconHtml = `<div class="app-ico-wrap monet"><img class="app-ico-img monet-tinted" src="${esc(app.iconNormal)}" alt=""></div>`;
          } else {
            iconHtml = `<div class="app-ico-wrap monet"><svg class="icon s24" aria-hidden="true"><use href="#i-tg"/></svg></div>`;
          }
          item.innerHTML = `
            <span class="li-icon">${iconHtml}</span>
            <span class="li-text">
              <span class="li-primary">${esc(app.name || "Telegram Client")}</span>
            </span>
          `;
          appsList.appendChild(item);
        });
      }
    }
  }

  if (activePage === "routing") {
    // Traffic Detailed Metrics
    $("trafficTotal").textContent = formatBytes(state.trafficTotalBytes);
    $("trafficUp").textContent = formatBytes(state.trafficUpBytes);
    $("trafficDown").textContent = formatBytes(state.trafficDownBytes);

    // Split bar: sent vs received. The total is authoritative; fall back to the
    // sum when an older daemon omits trafficTotalBytes.
    const barUp = $("trafficBarUp");
    const barDown = $("trafficBarDown");
    if (barUp && barDown) {
      const up = Math.max(0, Number(state.trafficUpBytes) || 0);
      const down = Math.max(0, Number(state.trafficDownBytes) || 0);
      const total = Number(state.trafficTotalBytes) || (up + down);
      const denom = total > 0 ? total : 1;
      barUp.style.width = (up / denom * 100).toFixed(2) + "%";
      barDown.style.width = (down / denom * 100).toFixed(2) + "%";
    }

    const media = state.media || {};
    if ($("mediaActivity")) {
      $("mediaActivity").textContent = `Активны ${media.active || 0} · Подключаются ${media.connecting || 0} · В очереди ${media.waiting || 0}`;
    }
    const rates = [media.bps5, media.bps15, media.bps60].map(n => formatBytes(n || 0) + "/с");
    if ($("mediaRates")) {
      $("mediaRates").textContent = `За 5 / 15 / 60 с — ${rates.join(" · ")}`;
    }
    if ($("mediaProgress")) {
      $("mediaProgress").textContent = `WSS · Ждут ответа ${media.pending || 0} · Первый ответ ${media.firstResponseMs || 0} мс · Макс. ожидание ${media.maxPendingMs || 0} мс · Обрывы ${media.partialTransfers || 0}`;
    }

    // Routing Switches & Inputs
    if ($("swMediaQueue")) $("swMediaQueue").checked = !!state.mediaQueue;
    if ($("swMediaDirectDNS")) $("swMediaDirectDNS").checked = !!state.mediaDirectDNS;
    if ($("swCFPriority")) $("swCFPriority").checked = !!state.cfPriority;
    if ($("swCFBalance")) $("swCFBalance").checked = !!state.cfBalance;
    if ($("swDoH")) $("swDoH").checked = !!state.dohEnabled;
    if ($("swH2Media")) $("swH2Media").checked = !!state.h2MediaEnabled;
    if ($("swForceTestDC")) $("swForceTestDC").checked = !!state.forceTestDc;
    if ($("swDC203")) $("swDC203").checked = state.dc203DirectTcp !== undefined ? !!state.dc203DirectTcp : true;
    if ($("swZoneSNI")) $("swZoneSNI").checked = state.zoneSni !== undefined ? !!state.zoneSni : true;
    if ($("meta-pop")) {
      const pop = state.lastCfPoP || "";
      $("meta-pop").textContent = pop ? pop : "—";
    }
    if ($("selectPoolSize") && document.activeElement !== $("selectPoolSize")) {
      $("selectPoolSize").value = String(typeof state.poolSize === "number" ? state.poolSize : 2);
    }
    if ($("selectTLSEvasion") && document.activeElement !== $("selectTLSEvasion")) {
      $("selectTLSEvasion").value = state.tlsEvasion || "auto";
    }
    if ($("meta-pool")) {
      const hits = state.poolHits || 0;
      const idle = state.poolIdle || 0;
      $("meta-pool").textContent = `${idle} гот / ${hits} хит`;
    }

    if ($("inputCustomDomain") && document.activeElement !== $("inputCustomDomain")) {
      $("inputCustomDomain").value = state.customCFDomain || "";
    }
    if ($("inputCustomWorker") && document.activeElement !== $("inputCustomWorker")) {
      $("inputCustomWorker").value = state.customCFWorker || "";
    }
    if ($("inputDCOverrides") && document.activeElement !== $("inputDCOverrides")) {
      $("inputDCOverrides").value = state.dcOverrides || "";
    }

    if ($("btnNetRenew")) {
      $("btnNetRenew").hidden = !!(state.isAndroid === false);
    }
    if (typeof syncPresetActiveState === "function") {
      syncPresetActiveState();
    }
  }

  if (activePage === "logs") {
    // Log View with Smart Auto-Scroll (only touch DOM when log text actually changes)
    const logView = $("logView");
    if (logView) {
      const nextLog = state.log || "Журнал пуст";
      if (nextLog !== lastLogRendered) {
        const atBottom = logView.scrollHeight - logView.scrollTop <= logView.clientHeight + 48;
        logView.textContent = nextLog;
        lastLogRendered = nextLog;
        if (atBottom) {
          logView.scrollTop = logView.scrollHeight;
        }
      }
    }
    // Repeated lines are folded into "[last message repeated N times]" summaries;
    // this says how many lines that hid, so a quiet log still shows the storm.
    const suppressed = $("log-suppressed");
    if (suppressed) {
      const n = state.logSuppressed || 0;
      suppressed.hidden = n === 0;
      suppressed.textContent = n > 0 ? "Свёрнуто повторов: " + n : "";
    }
  }
}

// Data Refresh
async function refresh(opts) {
  if (refreshing || busy) return;
  refreshing = true;
  const full = !!(opts && opts.full);
  const onLogs = typeof currentPage === "string" && currentPage === "logs";
  const wantApps = full || !state || !Array.isArray(state.apps) || (statusPollCount % 10 === 0);
  const wantLog = full || !state || onLogs || !!(opts && opts.wantLog);
  statusPollCount++;
  const prevApps = state ? state.apps : null;
  const prevLog = state ? state.log : null;
  const reqOpts = {};
  if (!wantApps) reqOpts.omitApps = true;
  if (!wantLog) reqOpts.omitLog = true;
  try {
    const next = await api("status", reqOpts);
    if (!wantApps && Array.isArray(prevApps)) next.apps = prevApps;
    if (!wantLog && typeof prevLog === "string") next.log = prevLog;
    state = next;
  } catch (e) {
    $("hero-state").textContent = "Сбой соединения";
    $("hero-sub").textContent = e.message;
    $("hero-card").className = "hero bad";
    return;
  } finally {
    refreshing = false;
  }
  render();
}

// Hero Toggle (Start / Stop)
$("hero-toggle").addEventListener("click", async () => {
  if (busy) return;
  haptic(15);
  const next = !(state && state.enabled);
  busy = true;
  try {
    state = await api("set", { enabled: next });
    toast(next ? "Обход активирован" : "Обход деактивирован");
  } catch (e) {
    toast(e.message);
  } finally {
    busy = false;
  }
  render();
});

// Hero Restart (atomic single API call)
$("hero-restart").addEventListener("click", async () => {
  if (busy) return;
  haptic(20);
  busy = true;
  toast("Перезапуск перехватчика…");
  try {
    state = await api("restart");
    toast("Перехватчик успешно перезапущен");
  } catch (e) {
    toast(e.message);
  } finally {
    busy = false;
  }
  render();
});

// Refresh Button in App Bar
$("btn-refresh").addEventListener("click", async () => {
  haptic(10);
  toast("Обновление данных…");
  await refresh({ full: true });
});
