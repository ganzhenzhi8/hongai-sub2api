//go:build unit

package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/rolling"
)

// Test a real ChannelMonitorRunner, not just a generic deferred callback.
func TestRollingMonitorStandbyDoesNotDuplicatePredecessorProbe(t *testing.T) {
	activationFile:=filepath.Join(t.TempDir(),"activation.json")
	socketDir,err:=os.MkdirTemp("","rolling-monitor-");if err!=nil {t.Fatal(err)}
	t.Cleanup(func(){os.RemoveAll(socketDir)})
	for k,v:=range map[string]string{
		"HONGAI_ROLLING_MODE":"1", "HONGAI_ROLLING_INSTANCE":"green",
		"HONGAI_ROLLING_ACTIVATION_FILE":activationFile,
		"HONGAI_ROLLING_CONTROL_SOCKET":filepath.Join(socketDir,"status.sock"),
		"HONGAI_ROLLING_MAX_OPEN":"20", "HONGAI_ROLLING_PEER_MAX_OPEN":"150",
		"HONGAI_ROLLING_OTHER_CONNECTIONS":"20",
	} {t.Setenv(k,v)}
	if err:=rolling.Configure();err!=nil {t.Fatal(err)}
	t.Cleanup(func(){t.Setenv("HONGAI_ROLLING_MODE","0");if err:=rolling.Configure();err!=nil {t.Error(err)}})
	svc:=&stubMonitorSvc{enabled:[]*ChannelMonitor{{ID:1,Name:"upstream",Enabled:true,IntervalSeconds:60}},runCalled:make(chan int64,4)}
	r:=newRunnerForTest(svc)
	defer r.Stop()
	rolling.StartBackground("ChannelMonitorRunner",r.Start)
	select {case <-svc.runCalled:t.Fatal("standby issued an upstream probe");case <-time.After(30*time.Millisecond):}
	if rolling.CleanupAllowed("ChannelMonitorRunner") {t.Fatal("unstarted runner cleanup incorrectly marked ready")}
	// The background poller is exercised by the runtime tests. This test's
	// purpose is that the actual runner stays dormant prior to handoff.
	data,_:=json.Marshal(map[string]any{"instance":"green","previous_instance":"blue","previous_instance_stopped":true})
	if err:=os.WriteFile(activationFile,data,0600);err!=nil {t.Fatal(err)}
	ctx,cancel:=context.WithCancel(context.Background());defer cancel()
	// The configured socket is unique per test process; no production socket.
	stop,err:=rolling.StartControl(ctx,nil);if err!=nil {t.Fatal(err)};defer stop()
	select {case <-svc.runCalled:case <-time.After(2*time.Second):t.Fatal("handoff did not start actual monitor")}
	if svc.runCount.Load()!=1 {t.Fatal("duplicate initial probe")}
}
