package rolling

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func standby(t *testing.T) *Runtime {
	t.Helper()
	dir, err := os.MkdirTemp("", "rolling-test-")
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { os.RemoveAll(dir) })
	return New(Config{Enabled:true, Instance:"green", ActivationFile:filepath.Join(dir,"activate.json"),
		ControlSocket:filepath.Join(dir,"status.sock"), OverlapOpen:20, PeerOpen:150, OtherOpen:20})
}

func proof(t *testing.T, r *Runtime, instance string, stopped bool) {
	t.Helper()
	b, _ := json.Marshal(activation{Instance:instance, PreviousInstance:"blue", PreviousInstanceStopped:stopped})
	if err := os.WriteFile(r.cfg.ActivationFile,b,0600); err != nil { t.Fatal(err) }
}

func TestRollingDefaultKeepsOrdinaryBehavior(t *testing.T) {
	r:=New(Config{})
	count:=0
	r.Register("job",func(){count++})
	if count!=1 || !r.CleanupAllowed("job") {t.Fatal("ordinary startup changed")}
	if a,b:=r.PoolLimits(150,30);a!=150||b!=30 {t.Fatal("ordinary pool changed")}
	if err:=r.ValidateBudget(1,0,0);err!=nil {t.Fatal("ordinary mode should not add validation")}
}

func TestRollingBackgroundOnlyAfterMatchingRetirementProof(t *testing.T) {
	r:=standby(t)
	var calls atomic.Int64
	r.Register("monitor",func(){calls.Add(1)})
	if calls.Load()!=0 || r.CleanupAllowed("monitor") {t.Fatal("standby started work")}
	if r.ActivateFromFile()==nil {t.Fatal("missing proof accepted")}
	proof(t,r,"other",true)
	if r.ActivateFromFile()==nil {t.Fatal("different instance proof accepted")}
	proof(t,r,"green",false)
	if r.ActivateFromFile()==nil {t.Fatal("live predecessor accepted")}
	proof(t,r,"green",true)
	var wg sync.WaitGroup
	for i:=0;i<8;i++ {wg.Add(1);go func(){defer wg.Done();if err:=r.ActivateFromFile();err!=nil {t.Error(err)}}()}
	wg.Wait()
	if calls.Load()!=1 || !r.CleanupAllowed("monitor") {t.Fatal("job not started exactly once")}
	r.Register("late",func(){calls.Add(1)})
	if calls.Load()!=2 {t.Fatal("post-activation registration lost")}
}

func TestRollingProofRejectsWritableAndSymlinkFiles(t *testing.T) {
	r:=standby(t)
	proof(t,r,"green",true)
	if err:=os.Chmod(r.cfg.ActivationFile,0666);err!=nil {t.Fatal(err)}
	if r.ActivateFromFile()==nil {t.Fatal("writable proof accepted")}
	if err:=os.Remove(r.cfg.ActivationFile);err!=nil {t.Fatal(err)}
	other:=filepath.Join(filepath.Dir(r.cfg.ActivationFile),"other")
	if err:=os.WriteFile(other,[]byte(`{}`),0600);err!=nil {t.Fatal(err)}
	if err:=os.Symlink(other,r.cfg.ActivationFile);err!=nil {t.Fatal(err)}
	if r.ActivateFromFile()==nil {t.Fatal("symlink proof accepted")}
}

func TestRollingStopPreventsLateActivation(t *testing.T) {
	r:=standby(t)
	called:=false
	r.Register("monitor",func(){called=true})
	r.StopActivation()
	proof(t,r,"green",true)
	if r.ActivateFromFile()==nil || called || r.CleanupAllowed("monitor") {t.Fatal("shutdown started deferred job")}
}

func TestRollingStopWaitsForActivationStart(t *testing.T) {
	r:=standby(t)
	entered,release,stopped:=make(chan struct{}),make(chan struct{}),make(chan struct{})
	r.Register("job",func(){close(entered);<-release})
	proof(t,r,"green",true)
	done:=make(chan error,1)
	go func(){done<-r.ActivateFromFile()}()
	<-entered
	go func(){r.StopActivation();close(stopped)}()
	select {case <-stopped:t.Fatal("cleanup raced with Start");case <-time.After(20*time.Millisecond):}
	close(release)
	if err:=<-done;err!=nil {t.Fatal(err)}
	select {case <-stopped:case <-time.After(time.Second):t.Fatal("stop blocked")}
	if !r.CleanupAllowed("job") {t.Fatal("started job cleanup skipped")}
}

func TestRollingPoolBudgetAndHandoff(t *testing.T) {
	r:=standby(t)
	for _,pair:=range [][2]int{{150,30},{0,50},{10,30}} {
		open,idle:=r.PoolLimits(pair[0],pair[1])
		if open>20||open<1||idle>open {t.Fatalf("unbounded standby pool %d/%d",open,idle)}
	}
	if err:=r.ValidateBudget(200,3,150);err!=nil {t.Fatal(err)}
	if r.ValidateBudget(180,3,150)==nil {t.Fatal("overlap overcommit accepted")}
	if r.ValidateBudget(200,3,0)==nil {t.Fatal("unlimited post-handoff pool accepted")}
	if r.ValidateBudget(200,3,180)==nil {t.Fatal("post-handoff overcommit accepted")}
	proof(t,r,"green",true)
	if err:=r.ActivateFromFile();err!=nil {t.Fatal(err)}
	if a,b:=r.PoolLimits(150,30);a!=150||b!=30 {t.Fatal("active limits did not restore")}
}

func TestRollingTrackPreservesStreamingWriterAndCountsUntilReturn(t *testing.T) {
	r:=standby(t)
	entered,release,done:=make(chan struct{}),make(chan struct{}),make(chan struct{})
	writer:=httptest.NewRecorder()
	h:=r.TrackHTTP(http.HandlerFunc(func(w http.ResponseWriter,req *http.Request){
		if w!=writer {t.Error("response writer wrapped")}
		w.(http.Flusher).Flush();close(entered);<-release
	}))
	go func(){defer close(done);h.ServeHTTP(writer,httptest.NewRequest("GET","/v1/responses",nil))}()
	<-entered
	if r.inflight.Load()!=1 {t.Fatal("active request missing")}
	close(release);<-done
	if r.inflight.Load()!=0 {t.Fatal("active request leaked")}
}

func TestRollingPrivateStatusHasNoActivationEndpoint(t *testing.T) {
	r:=standby(t)
	ctx,cancel:=context.WithCancel(context.Background());defer cancel()
	stop,err:=r.StartControl(ctx,func()any{return map[string]int{"WaitingTasks":2}})
	if err!=nil {t.Fatal(err)}
	defer stop()
	info,err:=os.Stat(r.cfg.ControlSocket)
	if err!=nil||info.Mode().Perm()!=0600 {t.Fatal("status socket permissions")}
	client:=&http.Client{Transport:&http.Transport{DialContext:func(ctx context.Context,_,_ string)(net.Conn,error){
		return (&net.Dialer{}).DialContext(ctx,"unix",r.cfg.ControlSocket)
	}},Timeout:time.Second}
	t.Cleanup(client.CloseIdleConnections)
	resp,err:=client.Get("http://unix/status");if err!=nil {t.Fatal(err)}
	var data map[string]any
	if err:=json.NewDecoder(resp.Body).Decode(&data);err!=nil {t.Fatal(err)};resp.Body.Close()
	if data["instance"]!="green"||data["background_active"]!=false {t.Fatal(data)}
	resp,err=client.Post("http://unix/activate","application/json",nil);if err!=nil {t.Fatal(err)}
	resp.Body.Close();if resp.StatusCode!=404 {t.Fatal("activation exposed over HTTP")}
}

func TestRollingEnvironmentRejectsIncompleteConfiguration(t *testing.T) {
	values:=map[string]string{"HONGAI_ROLLING_MODE":"1"}
	get:=func(k string)string{return values[k]}
	if _,err:=ConfigFromEnv(get);err==nil {t.Fatal("incomplete config accepted")}
	values["HONGAI_ROLLING_INSTANCE"]="green"
	values["HONGAI_ROLLING_ACTIVATION_FILE"]="/private/green/active.json"
	values["HONGAI_ROLLING_CONTROL_SOCKET"]="/private/green/status.sock"
	values["HONGAI_ROLLING_MAX_OPEN"]="20"
	values["HONGAI_ROLLING_PEER_MAX_OPEN"]="150"
	values["HONGAI_ROLLING_OTHER_CONNECTIONS"]="20"
	if _,err:=ConfigFromEnv(get);err!=nil {t.Fatal(err)}
	values["HONGAI_ROLLING_MAX_OPEN"]="0"
	if _,err:=ConfigFromEnv(get);err==nil {t.Fatal("zero pool budget accepted")}
}
