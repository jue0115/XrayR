package controller

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/api/sspanel"
	"github.com/XrayR-project/XrayR/app/mydispatcher"
	"github.com/XrayR-project/XrayR/common/limiter"
	"github.com/XrayR-project/XrayR/common/rule"
	log "github.com/sirupsen/logrus"
	corestats "github.com/xtls/xray-core/app/stats"
	"github.com/xtls/xray-core/common/task"
)

func newShutdownTestController(t *testing.T, serverURL string) (*Controller, api.UserInfo, *corestats.Manager) {
	t.Helper()
	manager, err := corestats.NewManager(t.Context(), &corestats.Config{})
	if err != nil {
		t.Fatal(err)
	}
	logger := log.New()
	logger.SetOutput(io.Discard)

	client := sspanel.New(&api.Config{
		APIHost:  serverURL,
		Key:      "test-key",
		NodeID:   1,
		NodeType: "Vless",
		Timeout:  10,
	})
	user := api.UserInfo{UID: 1, Email: "test@example.invalid", UUID: "90e4903e-66a4-45f7-abda-fb5433f4820f"}
	users := []api.UserInfo{user}
	l := limiter.New()
	t.Cleanup(func() { l.Close() })
	if err := l.AddInboundLimiter("test", 0, &users, nil); err != nil {
		t.Fatal(err)
	}
	rm := rule.New()
	t.Cleanup(func() { rm.Close() })

	c := &Controller{
		Tag:        "test",
		config:     &Config{UpdatePeriodic: 1, AutoSpeedLimitConfig: &AutoSpeedLimitConfig{}},
		stm:        manager,
		apiClient:  client,
		userList:   &users,
		nodeInfo:   &api.NodeInfo{Port: 12345, NodeType: "Vless"},
		dispatcher: &mydispatcher.DefaultDispatcher{Limiter: l, RuleManager: rm},
		logger:     log.NewEntry(logger),
		startAt:    time.Now().Add(-time.Minute),
	}
	return c, user, manager
}

func TestShutdownFlushesTrafficImmediately(t *testing.T) {
	var trafficCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mod_mu/users/traffic" {
			trafficCalls.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ret":1}`))
	}))
	defer srv.Close()

	c, user, manager := newShutdownTestController(t, srv.URL)
	down, err := manager.GetOrRegisterCounter("user>>>" + c.buildUserTag(&user) + ">>>traffic>>>downlink")
	if err != nil {
		t.Fatal(err)
	}
	down.Add(4096)

	start := time.Now()
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
		t.Fatalf("Close took too long: %v", elapsed)
	}
	if trafficCalls.Load() != 1 {
		t.Fatalf("trafficCalls = %d, want 1", trafficCalls.Load())
	}
	if down.Value() != 0 {
		t.Fatalf("down counter = %d, want 0", down.Value())
	}
}

func TestShutdownCancelsHungPeriodicAndFlushesTraffic(t *testing.T) {
	inFlight := make(chan struct{})
	release := make(chan struct{})
	var trafficCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mod_mu/nodes/1/info":
			select {
			case <-inFlight:
			default:
				close(inFlight)
			}
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		case "/mod_mu/users/traffic":
			trafficCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ret":1}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ret":1}`))
		}
	}))
	defer srv.Close()
	defer close(release)

	c, user, manager := newShutdownTestController(t, srv.URL)
	down, err := manager.GetOrRegisterCounter("user>>>" + c.buildUserTag(&user) + ">>>traffic>>>downlink")
	if err != nil {
		t.Fatal(err)
	}
	down.Add(8192)

	c.tasks = []periodicTask{{
		tag: "node monitor",
		Periodic: &task.Periodic{
			Interval: time.Hour,
			Execute:  func() error { return c.runPeriodic(c.nodeInfoMonitor) },
		},
	}}
	go func() { _ = c.tasks[0].Start() }()

	select {
	case <-inFlight:
	case <-time.After(2 * time.Second):
		t.Fatal("periodic task did not start hanging request")
	}

	start := time.Now()
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
		t.Fatalf("Close took too long: %v", elapsed)
	}
	if trafficCalls.Load() != 1 {
		t.Fatalf("trafficCalls = %d, want 1", trafficCalls.Load())
	}
	if down.Value() != 0 {
		t.Fatalf("down counter = %d, want 0", down.Value())
	}
}

func TestShutdownCapsUnresponsivePanelAtTimeout(t *testing.T) {
	release := make(chan struct{})
	var trafficCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mod_mu/users/traffic" {
			trafficCalls.Add(1)
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ret":1}`))
	}))
	defer srv.Close()
	defer close(release)

	c, user, manager := newShutdownTestController(t, srv.URL)
	c.shutdownTimeout = 200 * time.Millisecond
	down, err := manager.GetOrRegisterCounter("user>>>" + c.buildUserTag(&user) + ">>>traffic>>>downlink")
	if err != nil {
		t.Fatal(err)
	}
	down.Add(2048)

	start := time.Now()
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed >= 700*time.Millisecond {
		t.Fatalf("Close exceeded shutdownTimeout cap: %v", elapsed)
	}
	if trafficCalls.Load() != 1 {
		t.Fatalf("trafficCalls = %d, want 1 (single-shot without retries)", trafficCalls.Load())
	}
	if down.Value() != 2048 {
		t.Fatalf("down counter = %d, want 2048 preserved on failed flush", down.Value())
	}
}

func TestShutdownWaitsForInFlightTrafficWithoutDoubleReport(t *testing.T) {
	trafficStarted := make(chan struct{})
	releaseTraffic := make(chan struct{})
	var trafficCalls atomic.Int32
	var onlineCalls atomic.Int32
	var reportedDown atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mod_mu/users/traffic":
			trafficCalls.Add(1)
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				Data []struct {
					Download int64 `json:"d"`
				} `json:"data"`
			}
			if err := json.Unmarshal(body, &payload); err == nil && len(payload.Data) > 0 {
				reportedDown.Add(payload.Data[0].Download)
			}
			close(trafficStarted)
			<-releaseTraffic
		case "/mod_mu/users/aliveip":
			onlineCalls.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ret":1}`))
	}))
	defer srv.Close()

	c, user, manager := newShutdownTestController(t, srv.URL)
	down, err := manager.GetOrRegisterCounter("user>>>" + c.buildUserTag(&user) + ">>>traffic>>>downlink")
	if err != nil {
		t.Fatal(err)
	}
	down.Add(16384)
	_, _, _, release := c.dispatcher.Limiter.GetUserBucket(c.Tag, c.buildUserTag(&user), "127.0.0.1")
	defer release()

	c.tasks = []periodicTask{{
		tag: "user monitor",
		Periodic: &task.Periodic{
			Interval: time.Hour,
			Execute:  func() error { return c.runPeriodic(c.userInfoMonitor) },
		},
	}}
	go func() { _ = c.tasks[0].Start() }()

	select {
	case <-trafficStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("userInfoMonitor did not reach ReportUserTraffic")
	}

	closeDone := make(chan error, 1)
	go func() { closeDone <- c.Close() }()

	// Let Close() enter taskDone wait while ReportUserTraffic is in flight.
	time.Sleep(30 * time.Millisecond)
	close(releaseTraffic)

	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not finish after in-flight traffic report completed")
	}

	if trafficCalls.Load() != 1 {
		t.Fatalf("trafficCalls = %d, want 1", trafficCalls.Load())
	}
	if reportedDown.Load() != 16384 {
		t.Fatalf("reportedDown = %d, want 16384", reportedDown.Load())
	}
	if onlineCalls.Load() != 0 {
		t.Fatalf("onlineCalls = %d, want 0 (skipped during shutdown)", onlineCalls.Load())
	}
	if down.Value() != 0 {
		t.Fatalf("down counter = %d, want 0", down.Value())
	}
}
