//go:build windows && nativegui

package main

import (
	"strings"
	"time"

	"gioui.org/app"
	"gioui.org/widget"
)

func buildSingleBoolRequest(settingKey string, val bool) (apiRequest, bool) {
	v := val
	switch settingKey {
	case "cf_priority":
		return apiRequest{Cmd: "set", CFPriority: &v}, true
	case "cf_balance":
		return apiRequest{Cmd: "set", CFBalance: &v}, true
	case "doh":
		return apiRequest{Cmd: "set", DoHEnabled: &v}, true
	case "h2_media":
		return apiRequest{Cmd: "set", H2MediaEnabled: &v}, true
	case "media_queue":
		return apiRequest{Cmd: "set", MediaQueue: &v}, true
	case "media_direct_dns":
		return apiRequest{Cmd: "set", MediaDirectDNS: &v}, true
	case "force_test_dc":
		return apiRequest{Cmd: "set", ForceTestDC: &v}, true
	case "dc203_direct":
		return apiRequest{Cmd: "set", DC203DirectTCP: &v}, true
	case "zone_sni":
		return apiRequest{Cmd: "set", ZoneSNI: &v}, true
	default:
		return apiRequest{}, false
	}
}

func (st *guiState) switchPtrByKey(settingKey string) *widget.Bool {
	switch settingKey {
	case "cf_priority":
		return &st.swCFPriority
	case "cf_balance":
		return &st.swCFBalance
	case "doh":
		return &st.swDoH
	case "h2_media":
		return &st.swH2Media
	case "media_queue":
		return &st.swMediaQueue
	case "media_direct_dns":
		return &st.swMediaDirectDNS
	case "force_test_dc":
		return &st.swForceTestDC
	case "dc203_direct":
		return &st.swDC203
	case "zone_sni":
		return &st.swZoneSNI
	default:
		return nil
	}
}

func (st *guiState) applySingleSetting(w *app.Window, settingKey string, req apiRequest, rollback func(*guiState), onOK func(*guiState)) {
	st.mu.Lock()
	if st.settingInFlight == nil {
		st.settingInFlight = make(map[string]bool)
	}
	if st.settingInFlight[settingKey] {
		st.mu.Unlock()
		return
	}
	st.settingInFlight[settingKey] = true
	st.mu.Unlock()
	if w != nil {
		w.Invalidate()
	}

	go func() {
		_, err := apiDispatch(req)
		st.mu.Lock()
		delete(st.settingInFlight, settingKey)
		if err != nil {
			if rollback != nil {
				st.pendingRollbacks = append(st.pendingRollbacks, rollback)
			}
			st.saveMsg = "Ошибка: " + err.Error()
		} else {
			if onOK != nil {
				onOK(st)
			}
			st.saveMsg = "Сохранено"
		}
		st.saveMsgTime = time.Now()
		st.mu.Unlock()
		if w != nil {
			w.Invalidate()
		}
	}()
}

func (st *guiState) applyBoolSetting(w *app.Window, settingKey string, prevVal, newVal bool) {
	req, ok := buildSingleBoolRequest(settingKey, newVal)
	if !ok {
		return
	}
	st.applySingleSetting(
		w,
		settingKey,
		req,
		func(s *guiState) {
			if ptr := s.switchPtrByKey(settingKey); ptr != nil {
				ptr.Value = prevVal
			}
		},
		func(s *guiState) {
			setStatusBoolField(&s.st, settingKey, newVal)
		},
	)
}

func setStatusBoolField(s *Status, settingKey string, val bool) {
	switch settingKey {
	case "cf_priority":
		s.CFPriority = val
	case "cf_balance":
		s.CFBalance = val
	case "doh":
		s.DoHEnabled = val
	case "h2_media":
		s.H2MediaEnabled = val
	case "media_queue":
		s.MediaQueue = val
	case "media_direct_dns":
		s.MediaDirectDNS = val
	case "force_test_dc":
		s.ForceTestDC = val
	case "dc203_direct":
		s.DC203DirectTCP = val
	case "zone_sni":
		s.ZoneSNI = val
	}
}

func (st *guiState) applyPoolSetting(w *app.Window, newSize int) {
	st.mu.Lock()
	prev := st.poolSize
	if prev == newSize || st.settingInFlight["pool_size"] {
		st.mu.Unlock()
		return
	}
	st.poolSize = newSize
	st.mu.Unlock()

	v := newSize
	st.applySingleSetting(
		w,
		"pool_size",
		apiRequest{Cmd: "set", PoolSize: &v},
		func(s *guiState) { s.poolSize = prev },
		func(s *guiState) { s.st.PoolSize = newSize },
	)
}

func (st *guiState) applyTLSEvasionSetting(w *app.Window, newMode string) {
	st.mu.Lock()
	prev := st.tlsEvasionMode
	if prev == newMode || st.settingInFlight["tls_evasion"] {
		st.mu.Unlock()
		return
	}
	st.tlsEvasionMode = newMode
	st.mu.Unlock()

	v := newMode
	st.applySingleSetting(
		w,
		"tls_evasion",
		apiRequest{Cmd: "set", TLSEvasion: &v},
		func(s *guiState) { s.tlsEvasionMode = prev },
		func(s *guiState) { s.st.TLSEvasion = newMode },
	)
}

func isTextConfigDirty(dom, work, dc, savedDom, savedWork, savedDC string) bool {
	return strings.TrimSpace(dom) != strings.TrimSpace(savedDom) ||
		strings.TrimSpace(work) != strings.TrimSpace(savedWork) ||
		strings.TrimSpace(dc) != strings.TrimSpace(savedDC)
}

func (st *guiState) submitTextSettings(w *app.Window) {
	st.mu.Lock()
	if st.busy {
		st.mu.Unlock()
		return
	}
	cDom := strings.TrimSpace(st.edCustomDomain.Text())
	cWork := strings.TrimSpace(st.edCustomWorker.Text())
	dcOvr := strings.TrimSpace(st.edDCOverrides.Text())
	if !isTextConfigDirty(cDom, cWork, dcOvr, st.savedDomain, st.savedWorker, st.savedDCOverrides) {
		st.mu.Unlock()
		return
	}
	st.busy = true
	st.busyAct = "save_text"
	st.mu.Unlock()
	w.Invalidate()

	go func() {
		_, err := apiDispatch(apiRequest{
			Cmd:            "set",
			CustomCFDomain: &cDom,
			CustomCFWorker: &cWork,
			DCOverrides:    &dcOvr,
		})
		st.mu.Lock()
		st.busy = false
		st.busyAct = ""
		if err != nil {
			st.saveMsg = "Ошибка: " + err.Error()
		} else {
			st.savedDomain = cDom
			st.savedWorker = cWork
			st.savedDCOverrides = dcOvr
			st.st.CustomCFDomain = cDom
			st.st.CustomCFWorker = cWork
			st.st.DCOverrides = dcOvr
			st.saveMsg = "Адреса сохранены"
		}
		st.saveMsgTime = time.Now()
		st.mu.Unlock()
		st.refresh()
		w.Invalidate()
	}()
}

func (st *guiState) setThemeMode(w *app.Window, mode string) {
	norm := normalizeGUIThemeMode(mode)
	st.mu.Lock()
	st.themeMode = norm
	st.pal = resolvePalette(norm, st.sysApp)
	st.mu.Unlock()
	go func() {
		if err := saveGUIThemeMode(norm); err != nil {
			logf("gui: save theme mode: %v", err)
		}
	}()
	w.Invalidate()
}

func (st *guiState) isInFlight(settingKey string) bool {
	st.mu.Lock()
	v := st.settingInFlight[settingKey]
	st.mu.Unlock()
	return v
}
