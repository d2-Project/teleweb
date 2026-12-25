package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func createFramerForTest(t testing.TB) (*mtprotoPacketFramer, cipher.Stream) {
	init := make([]byte, 64)
	for i := 0; i < 56; i++ {
		init[i] = byte(i + 1)
	}
	key := init[8:40]
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	ctr := cipher.NewCTR(block, init[40:56])
	ctr.XORKeyStream(make([]byte, 56), make([]byte, 56))
	plainTail := make([]byte, 8)
	binary.LittleEndian.PutUint32(plainTail[:4], 0xEFEFEFEF)
	plainTail[4], plainTail[5] = 0x12, 0x34
	ctr.XORKeyStream(init[56:], plainTail)

	f, err := newMTProtoPacketFramer(init)
	if err != nil {
		t.Fatal(err)
	}

	key = init[8:40]
	block, _ = aes.NewCipher(key)
	clientStream := cipher.NewCTR(block, init[40:56])
	clientStream.XORKeyStream(make([]byte, 64), make([]byte, 64))
	return f, clientStream
}

// TestMemoryLeak_MTProtoFramer streams 20,000 packets through the framer
// and verifies that slice compaction prevents memory runaway and buffer retention.
func TestMemoryLeak_MTProtoFramer(t *testing.T) {
	f, clientStream := createFramerForTest(t)

	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	// Drain server side in background
	go func() {
		buf := make([]byte, 64*1024)
		for {
			_, err := server.Read(buf)
			if err != nil {
				return
			}
		}
	}()

	ws := &wsConn{conn: client, r: bufio.NewReader(client)}

	// Measure retained memory after both generations of sync.Pool expire.
	retained := func() int64 {
		runtime.GC()
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return int64(stats.HeapAlloc)
	}
	before := retained()

	// Stream 20,000 packets with varying sizes
	payloadSample := make([]byte, 1024)
	for i := range payloadSample {
		payloadSample[i] = byte(i % 251)
	}

	for i := 0; i < 20000; i++ {
		// Abridged packet: 1 byte len (words) + payload
		words := (i % 60) + 1
		pLen := words * 4
		pkt := make([]byte, 1+pLen)
		pkt[0] = byte(words)
		copy(pkt[1:], payloadSample[:pLen])

		enc := make([]byte, len(pkt))
		clientStream.XORKeyStream(enc, pkt)

		if err := f.feed(enc, ws); err != nil {
			t.Fatalf("feed failed at packet %d: %v", i, err)
		}

		// Verify cap stays within memory bounds (less than 256KB)
		if cap(f.raw) > 256*1024 {
			t.Fatalf("packet %d: f.raw capacity ballooned to %d bytes without compaction", i, cap(f.raw))
		}
	}

	// Large media chunk test: feed a 256KB packet to force slice expansion,
	// then verify that on complete drain (len==0), the oversized capacity is reclaimed.
	largeWords := 65536 // 256KB payload
	largePkt := make([]byte, 4+largeWords*4)
	largePkt[0] = 0x7f
	largePkt[1] = byte(largeWords & 0xff)
	largePkt[2] = byte((largeWords >> 8) & 0xff)
	largePkt[3] = byte((largeWords >> 16) & 0xff)
	largeEnc := make([]byte, len(largePkt))
	clientStream.XORKeyStream(largeEnc, largePkt)

	if err := f.feed(largeEnc, ws); err != nil {
		t.Fatalf("feed large packet failed: %v", err)
	}

	if len(f.raw) != 0 {
		t.Fatalf("expected len(f.raw) == 0 after large packet dispatch, got %d", len(f.raw))
	}
	if cap(f.raw) > 128*1024 {
		t.Fatalf("f.raw capacity remained %d bytes (> 128KB) after drain; memory compaction failed", cap(f.raw))
	}

	after := retained()
	growth := after - before
	t.Logf("retained growth=%d bytes, final raw cap=%d, plain cap=%d", growth, cap(f.raw), cap(f.plain))

	if growth > 1024*1024 {
		t.Errorf("potential memory leak in framer: heap growth %d bytes (> 1MB)", growth)
	}
}

// TestMemoryLeak_WsPool_Churn ensures that creating, cycling, and closing connections
// in WsPool leaves zero leaked goroutines or open sockets.
func TestMemoryLeak_WsPool_Churn(t *testing.T) {
	runtime.GC()
	initialGoroutines := runtime.NumGoroutine()

	// Pre-cancel the pool context: Get() kicks off Refill, and a live Refill
	// would dial real Telegram WSS endpoints from a unit test and leave its
	// goroutines running past the leak check.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	defer cancel()

	pool := newWsPool(ctx, 2)
	slot := poolSlot{dc: 2, isMedia: false, isTest: false}
	q, _ := pool.getQueue(slot)

	// Cycle 1,000 connections through the queue
	for i := 0; i < 1000; i++ {
		c1, c2 := net.Pipe()
		ws := &wsConn{conn: c1, host: "test-pool.invalid"}
		entry := &poolEntry{ws: ws, createdAt: time.Now()}

		select {
		case q <- entry:
		default:
			_ = ws.Close()
			_ = c2.Close()
			continue
		}

		// Retrieve from queue
		got := pool.Get(2, false, false)
		if got != nil {
			_ = got.Close()
			_ = c2.Close()
		}
	}

	// The daemon never tears the pool down; mirror a shutdown the way the
	// runtime would: stop the rotation goroutine and drain queued sockets.
	pool.cancel()
	pool.drainAll()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()

	finalGoroutines := runtime.NumGoroutine()
	t.Logf("WsPool churn: initial goroutines=%d, final goroutines=%d", initialGoroutines, finalGoroutines)

	// Allow a tolerance of +/- 2 for standard Go background runtime threads
	if finalGoroutines > initialGoroutines+3 {
		t.Errorf("goroutine leak detected in WsPool: initial=%d, final=%d", initialGoroutines, finalGoroutines)
	}
}

// TestMemoryLeak_DoHCache_Churn verifies that the DoH cache evicts expired entries
// and enforces a hard ceiling of 256 items under continuous churn.
func TestMemoryLeak_DoHCache_Churn(t *testing.T) {
	// Store 1,000 expired entries
	for i := 0; i < 1000; i++ {
		host := fmt.Sprintf("expired-%d.example.com", i)
		storeDoHCache(host, dohCacheEntry{
			ips:     []netip.Addr{netip.MustParseAddr("1.1.1.1")},
			expires: time.Now().Add(-1 * time.Minute), // expired
		})
	}

	// Store 100 fresh entries
	for i := 0; i < 100; i++ {
		host := fmt.Sprintf("fresh-%d.example.com", i)
		storeDoHCache(host, dohCacheEntry{
			ips:     []netip.Addr{netip.MustParseAddr("1.1.1.1")},
			expires: time.Now().Add(5 * time.Minute), // valid
		})
	}

	// Verify total count is bounded and <= 256
	count := 0
	dohCache.Range(func(key, val any) bool {
		count++
		return true
	})

	if count > 256 {
		t.Fatalf("dohCache exceeded bound: got %d, max allowed 256", count)
	}
	t.Logf("dohCache bounded count after 1,100 inserts: %d entries (bound=256)", count)

	// Clean up cache after test
	dohCache.Range(func(key, _ any) bool {
		dohCache.Delete(key)
		return true
	})
}

// TestMemoryLeak_H2Clients_PoolBound verifies that H2 client map never exceeds 8
// hosts and cleans up idle connections.
func TestMemoryLeak_H2Clients_PoolBound(t *testing.T) {
	h2ClientsMu.Lock()
	origClients := h2Clients
	h2Clients = make(map[string]*http.Client)
	h2ClientsMu.Unlock()
	origAtomic := map[string]int64{}
	h2LastUsedAtomic.Range(func(k, v any) bool {
		if ks, ok := k.(string); ok {
			origAtomic[ks] = v.(*atomic.Int64).Load()
		}
		h2LastUsedAtomic.Delete(k)
		return true
	})
	defer func() {
		h2ClientsMu.Lock()
		for _, c := range h2Clients {
			if tr, ok := c.Transport.(*http.Transport); ok {
				tr.CloseIdleConnections()
			}
		}
		h2Clients = origClients
		h2ClientsMu.Unlock()
		h2LastUsedAtomic.Range(func(k, _ any) bool {
			h2LastUsedAtomic.Delete(k)
			return true
		})
		for k, v := range origAtomic {
			touchH2LastUsedAtomic(k, v)
		}
	}()

	// Request 50 different hosts
	for i := 0; i < 50; i++ {
		host := fmt.Sprintf("cf-host-%d.cloudflare.com", i)
		clt := getH2Client(host)
		if clt == nil {
			t.Fatalf("getH2Client returned nil for %s", host)
		}
	}

	h2ClientsMu.RLock()
	count := len(h2Clients)
	h2ClientsMu.RUnlock()

	if count > 8 {
		t.Fatalf("h2Clients map exceeded bound: got %d, max allowed 8", count)
	}
	t.Logf("h2Clients pool count after 50 distinct requests: %d (bound=8)", count)
}

// TestMemoryLeak_H2Clients_LRUEviction verifies that the least recently used host
// is evicted when the pool reaches its capacity of 8.
func TestMemoryLeak_H2Clients_LRUEviction(t *testing.T) {
	h2ClientsMu.Lock()
	origClients := h2Clients
	h2Clients = make(map[string]*http.Client)
	h2ClientsMu.Unlock()
	origAtomic := map[string]int64{}
	h2LastUsedAtomic.Range(func(k, v any) bool {
		if ks, ok := k.(string); ok {
			origAtomic[ks] = v.(*atomic.Int64).Load()
		}
		h2LastUsedAtomic.Delete(k)
		return true
	})
	defer func() {
		h2ClientsMu.Lock()
		for _, c := range h2Clients {
			if tr, ok := c.Transport.(*http.Transport); ok {
				tr.CloseIdleConnections()
			}
		}
		h2Clients = origClients
		h2ClientsMu.Unlock()
		h2LastUsedAtomic.Range(func(k, _ any) bool {
			h2LastUsedAtomic.Delete(k)
			return true
		})
		for k, v := range origAtomic {
			touchH2LastUsedAtomic(k, v)
		}
	}()

	// Insert 8 hosts with deterministic monotonic timestamps (host-0 oldest, host-7 newest)
	base := time.Now().Add(-10 * time.Second).UnixNano()
	for i := 0; i < 8; i++ {
		host := fmt.Sprintf("lru-host-%d.cf.com", i)
		_ = getH2Client(host)
		touchH2LastUsedAtomic(host, base+int64(i)*int64(time.Millisecond))
	}

	// Refresh host-0 so host-1 becomes the least recently used entry
	touchH2LastUsedAtomic("lru-host-0.cf.com", base+100*int64(time.Millisecond))

	// Insert a 9th host
	_ = getH2Client("lru-host-new.cf.com")

	h2ClientsMu.RLock()
	defer h2ClientsMu.RUnlock()

	// host-0 should still be present because it was refreshed
	if _, ok := h2Clients["lru-host-0.cf.com"]; !ok {
		t.Errorf("expected lru-host-0.cf.com to be retained after refresh, but it was evicted")
	}

	// host-1 should have been evicted because it was the oldest untouched host
	if _, ok := h2Clients["lru-host-1.cf.com"]; ok {
		t.Errorf("expected lru-host-1.cf.com to be evicted by LRU policy, but it is still present")
	}

	// New host must be present
	if _, ok := h2Clients["lru-host-new.cf.com"]; !ok {
		t.Errorf("expected lru-host-new.cf.com to be present in pool")
	}
}

// TestMemoryLeak_BoundedMaps_ProtectAndLearnedDCs ensures warnProtect and learnedDCs
// maintain hard upper bounds on mobile devices.
func TestMemoryLeak_BoundedMaps_ProtectAndLearnedDCs(t *testing.T) {
	origProtect := make(map[any]any)
	protectWarnings.Range(func(k, v any) bool {
		origProtect[k] = v
		protectWarnings.Delete(k)
		return true
	})
	defer func() {
		protectWarnings.Range(func(k, _ any) bool {
			protectWarnings.Delete(k)
			return true
		})
		for k, v := range origProtect {
			protectWarnings.Store(k, v)
		}
	}()

	origLearned := make(map[any]any)
	learnedDCs.Range(func(k, v any) bool {
		origLearned[k] = v
		learnedDCs.Delete(k)
		return true
	})
	defer func() {
		learnedDCs.Range(func(k, _ any) bool {
			learnedDCs.Delete(k)
			return true
		})
		for k, v := range origLearned {
			learnedDCs.Store(k, v)
		}
	}()

	// 1. warnProtect churn with 1,000 PIDs
	for pid := 20000; pid < 21000; pid++ {
		warnProtect(pid, "protect test warning")
	}

	warnCount := 0
	protectWarnings.Range(func(_, _ any) bool {
		warnCount++
		return true
	})
	if warnCount > 128 {
		t.Fatalf("protectWarnings exceeded hard cap: got %d, max allowed 128", warnCount)
	}
	t.Logf("protectWarnings count after 1,000 calls: %d (bound=128)", warnCount)

	// 2. learnedDCs churn with 500 distinct valid Telegram subnet IPs (149.154.160.0/20)
	for i := 0; i < 500; i++ {
		ip := fmt.Sprintf("149.154.%d.%d", 162+(i/250), (i%250)+1)
		learnDC(ip, (i%5)+1, i%2 == 0)
	}

	dcCount := 0
	learnedDCs.Range(func(_, _ any) bool {
		dcCount++
		return true
	})
	if dcCount == 0 {
		t.Fatal("learnedDCs accepted zero Telegram subnet IPs; cap/eviction was not exercised")
	}
	if dcCount > learnedDCCap {
		t.Fatalf("learnedDCs exceeded hard cap: got %d, max allowed %d", dcCount, learnedDCCap)
	}
	persistLearnedDCWG.Wait()
	t.Logf("learnedDCs count after 500 valid Telegram IPs: %d (bound=%d)", dcCount, learnedDCCap)
}

// TestMemoryLeak_RaceCandidates_GoroutineCleanup ensures all losing/slow candidates
// promptly terminate when one candidate wins, preventing goroutine leaks.
func TestMemoryLeak_RaceCandidates_GoroutineCleanup(t *testing.T) {
	runtime.GC()
	initialGoroutines := runtime.NumGoroutine()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var slowGoroutinesTerminated atomic.Int32

	candidates := []dialCandidate{
		{
			name: "slow-loser-1",
			dial: func(c context.Context) (*wsConn, error) {
				defer slowGoroutinesTerminated.Add(1)
				<-c.Done()
				return nil, c.Err()
			},
		},
		{
			name: "slow-loser-2",
			dial: func(c context.Context) (*wsConn, error) {
				defer slowGoroutinesTerminated.Add(1)
				<-c.Done()
				return nil, c.Err()
			},
		},
		{
			name: "fast-winner",
			dial: func(c context.Context) (*wsConn, error) {
				time.Sleep(15 * time.Millisecond)
				return &wsConn{host: "fast.winner"}, nil
			},
		},
	}

	wonWS, _, err := raceCandidates(ctx, candidates, 2*time.Millisecond, 4)
	if err != nil || wonWS == nil {
		t.Fatalf("expected winner, got err=%v", err)
	}

	// Wait 50ms for context cancellation to propagate to slow candidates
	time.Sleep(50 * time.Millisecond)

	if slowGoroutinesTerminated.Load() < 2 {
		t.Errorf("not all slow candidates terminated: got %d, want 2", slowGoroutinesTerminated.Load())
	}

	runtime.GC()
	finalGoroutines := runtime.NumGoroutine()
	t.Logf("raceCandidates goroutine cleanup: initial=%d, final=%d, terminated=%d",
		initialGoroutines, finalGoroutines, slowGoroutinesTerminated.Load())

	if finalGoroutines > initialGoroutines+3 {
		t.Errorf("goroutine leak in raceCandidates: initial=%d, final=%d", initialGoroutines, finalGoroutines)
	}
}

// Benchmarks for hot-path allocations and memory overhead
func BenchmarkMTProtoFramer_Feed(b *testing.B) {
	f, clientStream := createFramerForTest(b)

	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	go func() {
		buf := make([]byte, 64*1024)
		for {
			_, err := c2.Read(buf)
			if err != nil {
				return
			}
		}
	}()

	ws := &wsConn{conn: c1, r: bufio.NewReader(c1)}

	payload := make([]byte, 256)
	enc := make([]byte, 1+len(payload))
	enc[0] = byte(len(payload) / 4)
	copy(enc[1:], payload)
	clientStream.XORKeyStream(enc, enc)

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_ = f.feed(enc, ws)
	}
}

// TestMemoryLeak_WsPool_DisabledDrain ensures that disabling the pool at
// runtime (poolSize=0) releases every queued socket instead of leaking FDs.
func TestMemoryLeak_WsPool_DisabledDrain(t *testing.T) {
	origBase := getBaseDir()
	setBaseDir(t.TempDir())
	invalidateCfgFileCache("pool_size")
	t.Cleanup(func() {
		invalidateCfgFileCache("pool_size")
		setBaseDir(origBase)
	})
	pool := newWsPool(context.Background(), 2)
	q, _ := pool.getQueue(poolSlot{dc: 1, isMedia: false, isTest: false})

	type pipedEntry struct {
		conn net.Conn // peer end; readable error signals our side closed
	}
	peers := make([]pipedEntry, 0, 3)
	for i := 0; i < 3; i++ {
		c1, c2 := net.Pipe()
		entry := &poolEntry{ws: &wsConn{conn: c1, host: "drain-test"}, createdAt: time.Now()}
		select {
		case q <- entry:
		default:
			_ = c1.Close()
			_ = c2.Close()
			continue
		}
		peers = append(peers, pipedEntry{conn: c2})
	}
	if len(peers) == 0 {
		t.Fatal("queue empty before drain; test setup broken")
	}

	// Disabling the pool must close every queued connection.
	globalWsPool = pool
	t.Cleanup(func() { globalWsPool = nil })
	if err := writePoolSize(0); err != nil {
		t.Fatalf("writePoolSize(0): %v", err)
	}
	if pool.IdleCount() != 0 {
		t.Fatalf("expected empty queues after drain, got %d idle", pool.IdleCount())
	}
	for i, p := range peers {
		_ = p.conn.SetReadDeadline(time.Now().Add(time.Second))
		buf := make([]byte, 1)
		if _, err := p.conn.Read(buf); err == nil {
			t.Errorf("peer %d: expected read error after drain, got data", i)
		}
		p.conn.Close()
	}
}

// TestPipeWSTunnelRoundTrip drives the production WSS relay loop end to end
// against an in-process fake relay: the 64-byte init must ride the first frame,
// subsequent MTProto packets must be framed one per message, the downlink must
// be relayed verbatim, server pings must be answered, and a server close must
// tear both directions down without leaking goroutines.
func TestPipeWSTunnelRoundTrip(t *testing.T) {
	oldDir := getBaseDir()
	setBaseDir(t.TempDir())
	t.Cleanup(func() { closeTestLogAndRestoreDir(oldDir) })

	runtime.GC()
	initialGoroutines := runtime.NumGoroutine()

	init := make([]byte, 64)
	for i := 0; i < 56; i++ {
		init[i] = byte(i + 1)
	}
	block, err := aes.NewCipher(init[8:40])
	if err != nil {
		t.Fatal(err)
	}
	ctr := cipher.NewCTR(block, init[40:56])
	ctr.XORKeyStream(make([]byte, 56), make([]byte, 56))
	plainTail := make([]byte, 8)
	binary.LittleEndian.PutUint32(plainTail[:4], 0xEFEFEFEF)
	plainTail[4], plainTail[5] = 0x01, 0x00
	ctr.XORKeyStream(init[56:], plainTail)

	clientConn, clientPeer := net.Pipe()
	defer clientPeer.Close()
	serverConn, serverPeer := net.Pipe()

	serverErr := make(chan error, 1)
	go func() {
		defer close(serverErr)
		defer serverPeer.Close()
		sr := bufio.NewReader(serverPeer)
		req, err := http.ReadRequest(sr)
		if err != nil {
			serverErr <- err
			return
		}
		if req.URL.Path != "/apiws" || req.Header.Get("Sec-WebSocket-Protocol") != "binary" {
			serverErr <- fmt.Errorf("bad upgrade request: path=%q", req.URL.Path)
			return
		}
		accept := base64.StdEncoding.EncodeToString(sha1Sum([]byte(req.Header.Get("Sec-WebSocket-Key") + wsGUID)))
		resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\nSec-WebSocket-Protocol: binary\r\n\r\n"
		if _, err := serverPeer.Write([]byte(resp)); err != nil {
			serverErr <- err
			return
		}

		serverWS := &wsConn{conn: serverPeer, r: sr}
		op, payload, bufPtr, err := serverWS.readFrame()
		defer releaseFrame(bufPtr)
		if err != nil {
			serverErr <- err
			return
		}
		if op != 2 || len(payload) != 69 || string(payload[:64]) != string(init) {
			serverErr <- fmt.Errorf("first frame: op=%d len=%d (want 2/69 with init prefix)", op, len(payload))
			return
		}
		op, payload, bufPtr, err = serverWS.readFrame()
		defer releaseFrame(bufPtr)
		if err != nil {
			serverErr <- err
			return
		}
		if op != 2 || len(payload) != 9 {
			serverErr <- fmt.Errorf("second frame: op=%d len=%d (want 2/9)", op, len(payload))
			return
		}

		reply := []byte("relay-downlink-bytes!!")
		if err := serverWS.writeFrame(2, reply); err != nil {
			serverErr <- err
			return
		}
		if err := serverWS.writeFrame(9, []byte("ping")); err != nil {
			serverErr <- err
			return
		}
		op, payload, bufPtr, err = serverWS.readFrame()
		defer releaseFrame(bufPtr)
		if err != nil {
			serverErr <- err
			return
		}
		if op != 10 || string(payload) != "ping" {
			serverErr <- fmt.Errorf("expected pong 'ping', got op=%d payload=%q", op, payload)
			return
		}
		_ = serverWS.writeFrame(8, nil)
	}()

	ws, _, err := websocketUpgradePathWithReader(serverConn, bufio.NewReader(serverConn), "fake-relay.test", "/apiws", false)
	if err != nil {
		t.Fatalf("upgrade failed: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		pipeWSTunnel(clientConn, ws, init, 1, 1, false, "", false)
	}()

	// Emulate the Telegram client: two abridged packets back to back. The
	// first rides the init frame, the second arrives as its own message.
	clientCTR := cipher.NewCTR(block, init[40:56])
	skip := make([]byte, 64)
	clientCTR.XORKeyStream(skip, skip)
	encrypt := func(words int) []byte {
		pkt := make([]byte, 1+words*4)
		pkt[0] = byte(words)
		out := make([]byte, len(pkt))
		clientCTR.XORKeyStream(out, pkt)
		return out
	}
	uplink := append(encrypt(1), encrypt(2)...)
	if _, err := clientPeer.Write(uplink); err != nil {
		t.Fatalf("client uplink write: %v", err)
	}

	down := make([]byte, len("relay-downlink-bytes!!"))
	if _, err := io.ReadFull(clientPeer, down); err != nil {
		t.Fatalf("client downlink read: %v", err)
	}
	if string(down) != "relay-downlink-bytes!!" {
		t.Fatalf("downlink payload %q", down)
	}

	select {
	case err := <-serverErr:
		if err != nil {
			t.Fatalf("fake relay: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the fake relay")
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("pipeWSTunnel did not shut down after server close")
	}
	clientPeer.Close()

	time.Sleep(100 * time.Millisecond)
	runtime.GC()
	if final := runtime.NumGoroutine(); final > initialGoroutines+3 {
		t.Errorf("goroutine leak after tunnel teardown: initial=%d final=%d", initialGoroutines, final)
	}
}

func TestMemoryLeak_WsPool_StartRotationClose(t *testing.T) {
	runtime.GC()
	initial := runtime.NumGoroutine()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool := newWsPool(ctx, 1)
	pool.StartRotation()
	pool.Close()

	runtime.GC()
	if final := runtime.NumGoroutine(); final > initial+2 {
		t.Fatalf("StartRotation goroutine leaked after Close(): initial=%d final=%d", initial, final)
	}
}

type benchDiscardConn struct{}

func (benchDiscardConn) Read([]byte) (int, error)         { return 0, io.EOF }
func (benchDiscardConn) Write(p []byte) (int, error)      { return len(p), nil }
func (benchDiscardConn) Close() error                     { return nil }
func (benchDiscardConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (benchDiscardConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (benchDiscardConn) SetDeadline(time.Time) error      { return nil }
func (benchDiscardConn) SetReadDeadline(time.Time) error  { return nil }
func (benchDiscardConn) SetWriteDeadline(time.Time) error { return nil }

func BenchmarkWSWriteFrame(b *testing.B) {
	ws := &wsConn{conn: benchDiscardConn{}}
	payload := make([]byte, 1024)
	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		if err := ws.writeFrame(2, payload); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkEncodeAndEncryptH2Reply(b *testing.B) {
	var key [32]byte
	var iv [16]byte
	block, err := aes.NewCipher(key[:])
	if err != nil {
		b.Fatal(err)
	}
	enc := cipher.NewCTR(block, iv[:])
	body := make([]byte, 1024)
	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, ptr, pool := encodeAndEncryptH2Reply(body, 0xEFEFEFEF, enc)
		if ptr != nil && pool != nil {
			pool.Put(ptr)
		}
	}
}

func TestQueuePersistLearnedDCs_NoGoroutineFanOut(t *testing.T) {
	origBase := getBaseDir()
	setBaseDir(t.TempDir())
	t.Cleanup(func() {
		persistLearnedDCWG.Wait()
		setBaseDir(origBase)
	})
	persistLearnedDCWG.Wait()

	learnedDCMu.Lock()
	origDirty, origGen := learnedDCDirty, learnedDCGen
	learnedDCMu.Unlock()
	defer func() {
		persistLearnedDCWG.Wait()
		learnedDCMu.Lock()
		learnedDCDirty, learnedDCGen = origDirty, origGen
		learnedDCMu.Unlock()
	}()

	baseline := runtime.NumGoroutine()
	peak := baseline
	for i := 0; i < 200; i++ {
		learnedDCMu.Lock()
		learnedDCDirty = true
		learnedDCGen++
		learnedDCMu.Unlock()
		queuePersistLearnedDCs()
		if g := runtime.NumGoroutine(); g > peak {
			peak = g
		}
	}
	persistLearnedDCWG.Wait()
	if peak > baseline+4 {
		t.Fatalf("queuePersistLearnedDCs fanned out goroutines: baseline=%d peak=%d", baseline, peak)
	}
}

func TestClearWorkerCooldownAndMapCaps(t *testing.T) {
	// Save & restore workerCooldowns, workerStrikes, domainLastPoP, h2Success.
	origCD := map[any]any{}
	workerCooldowns.Range(func(k, v any) bool {
		origCD[k] = v
		workerCooldowns.Delete(k)
		return true
	})
	defer func() {
		workerCooldowns.Range(func(k, _ any) bool { workerCooldowns.Delete(k); return true })
		for k, v := range origCD {
			workerCooldowns.Store(k, v)
		}
	}()

	workerStrikesMu.Lock()
	origStrikes := workerStrikes
	workerStrikes = map[string]workerStrikeState{}
	workerStrikesMu.Unlock()
	defer func() {
		workerStrikesMu.Lock()
		workerStrikes = origStrikes
		workerStrikesMu.Unlock()
	}()

	origPoP := map[any]any{}
	origPoPCount := domainLastPoPCount.Load()
	domainLastPoP.Range(func(k, v any) bool {
		origPoP[k] = v
		domainLastPoP.Delete(k)
		return true
	})
	domainLastPoPCount.Store(0)
	defer func() {
		domainLastPoP.Range(func(k, _ any) bool { domainLastPoP.Delete(k); return true })
		for k, v := range origPoP {
			domainLastPoP.Store(k, v)
		}
		domainLastPoPCount.Store(origPoPCount)
	}()

	host := "rotate-leak.workers.dev"
	markWorkerCooldownDC(host, 2, 10*time.Minute)
	recordWorkerStall(host, 4)
	clearWorkerCooldown(host)
	for _, dc := range []int{2, 4} {
		if _, ok := workerCooldowns.Load(workerCooldownKey(host, dc)); ok {
			t.Fatalf("clearWorkerCooldown left workerCooldowns key for dc%d", dc)
		}
		workerStrikesMu.Lock()
		_, ok := workerStrikes[workerCooldownKey(host, dc)]
		workerStrikesMu.Unlock()
		if ok {
			t.Fatalf("clearWorkerCooldown left workerStrikes key for dc%d", dc)
		}
	}

	for i := 0; i < routeHealthCap+100; i++ {
		h := fmt.Sprintf("cap-%d.workers.dev", i)
		markWorkerCooldownDC(h, 2, 5*time.Minute)
		recordWorkerStall(h, 2)
		noteDomainPoP(fmt.Sprintf("kws2.pop-%d.example", i), "HEL")
	}

	cdCount := 0
	workerCooldowns.Range(func(_, _ any) bool { cdCount++; return true })
	if cdCount > routeHealthCap {
		t.Fatalf("workerCooldowns exceeded cap: got %d max %d", cdCount, routeHealthCap)
	}
	workerStrikesMu.Lock()
	stCount := len(workerStrikes)
	workerStrikesMu.Unlock()
	if stCount > routeHealthCap {
		t.Fatalf("workerStrikes exceeded cap: got %d max %d", stCount, routeHealthCap)
	}
	popCount := 0
	domainLastPoP.Range(func(_, _ any) bool { popCount++; return true })
	if popCount > routeHealthCap {
		t.Fatalf("domainLastPoP exceeded cap: got %d max %d", popCount, routeHealthCap)
	}
}

func TestDoHCacheCountExactUnderConcurrency(t *testing.T) {
	saved := map[any]any{}
	savedCount := dohCacheCount.Load()
	dohCache.Range(func(k, v any) bool {
		saved[k] = v
		dohCache.Delete(k)
		return true
	})
	dohCacheCount.Store(0)
	defer func() {
		dohCache.Range(func(k, _ any) bool { dohCache.Delete(k); return true })
		for k, v := range saved {
			dohCache.Store(k, v)
		}
		dohCacheCount.Store(savedCount)
	}()

	var wg sync.WaitGroup
	exp := time.Now().Add(time.Hour)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 80; i++ {
				storeDoHCache(fmt.Sprintf("c-%d-%d.invalid", id, i), dohCacheEntry{expires: exp})
			}
		}(g)
	}
	wg.Wait()

	actual := 0
	dohCache.Range(func(_, _ any) bool { actual++; return true })
	if actual > 256 {
		t.Fatalf("dohCache exceeded 256: actual=%d", actual)
	}
	if int(dohCacheCount.Load()) != actual {
		t.Fatalf("dohCacheCount drifted: counter=%d actual=%d", dohCacheCount.Load(), actual)
	}
}

func TestPopPacketsMode_DoesNotOverwriteBatchBeforeShrink(t *testing.T) {
	f, clientStream := createFramerForTest(t)

	// Build two valid packets (~132 KiB total to exceed 128 KiB shrink threshold)
	// plus 2 trailing partial bytes so shrinkBuffers() compacts into storage.
	makePkt := func(fill byte, payloadLen int) []byte {
		words := payloadLen / 4
		var hdr []byte
		if words < 0x7f {
			hdr = []byte{byte(words)}
		} else {
			hdr = []byte{0x7f, byte(words), byte(words >> 8), byte(words >> 16)}
		}
		plain := make([]byte, len(hdr)+payloadLen)
		copy(plain, hdr)
		for i := len(hdr); i < len(plain); i++ {
			plain[i] = fill
		}
		enc := make([]byte, len(plain))
		clientStream.XORKeyStream(enc, plain)
		return enc
	}
	p1 := makePkt(0xAA, 132*1024)
	p2 := makePkt(0xBB, 16)
	tail := make([]byte, 2)
	clientStream.XORKeyStream(tail, []byte{0x04, 0x00})
	all := append(append(append([]byte(nil), p1...), p2...), tail...)

	f.plain = append(f.plain, all...)
	f.stream.XORKeyStream(f.plain, all)
	f.raw = append(f.raw, all...)

	want0 := append([]byte(nil), f.raw[:len(p1)]...)
	frames, _, err := f.popPacketsMode(true, false)
	if err != nil {
		t.Fatalf("popPacketsMode: %v", err)
	}
	if len(frames) != 2 {
		t.Fatalf("expected 2 frames, got %d", len(frames))
	}
	if !bytes.Equal(frames[0], want0) {
		t.Fatal("popPacketsMode overwrote frames[0] before caller consumed the batch")
	}
	f.shrinkBuffers()
	if len(f.raw) != len(tail) {
		t.Fatalf("expected %d residual raw bytes after shrinkBuffers, got %d", len(tail), len(f.raw))
	}
}
